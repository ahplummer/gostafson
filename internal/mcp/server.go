package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ahplummer/gostafson/internal/config"
	"github.com/ahplummer/gostafson/internal/tools"
)

// startTimeout limits starting a server and listing its tools.
const startTimeout = 30 * time.Second

// Listed is one tool as the server describes it, with its pin hash.
type Listed struct {
	Name        string
	Description string
	Schema      json.RawMessage
	Hash        string
}

// Hash is what a tool is pinned by: SHA-256 of its name, description and
// input schema as canonical JSON (object keys sorted), so a server can't
// change the text the model reads without the owner pinning it again.
func Hash(name, description string, schema json.RawMessage) string {
	var s any
	d := json.NewDecoder(bytes.NewReader(schema))
	d.UseNumber()
	if len(schema) == 0 || d.Decode(&s) != nil {
		s = nil
	}
	b, _ := json.Marshal(map[string]any{"name": name, "description": description, "inputSchema": s})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Server is one configured MCP server, started on first use.
type Server struct {
	name  string
	cfg   *config.MCPServer
	stale atomic.Bool // the server said its tool list changed

	mu    sync.Mutex
	conn  conn
	tools map[string]Listed
	err   error // why the last start failed
}

// kind describes the server for /mcp and approval questions.
func (s *Server) kind() string {
	if s.cfg.URL != "" {
		u, _ := url.Parse(s.cfg.URL)
		return "HTTP, " + u.Host
	}
	if s.cfg.Network {
		return "stdio, sandboxed, network allowed"
	}
	return "stdio, sandboxed, no network"
}

// ensure starts the server if it isn't running. The caller holds mu.
func (s *Server) ensure(ctx context.Context) error {
	if s.conn != nil && s.conn.alive() {
		return nil
	}
	if s.conn != nil {
		s.conn.close()
		s.conn = nil
	}
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	c, err := s.open()
	if err == nil {
		err = s.initialize(ctx, c)
		if err != nil {
			c.close()
		}
	}
	if err != nil {
		s.err = err
		return fmt.Errorf("start MCP server %s: %w", s.name, err)
	}
	s.conn, s.err = c, nil
	return s.list(ctx)
}

// open starts the process or prepares the HTTP client.
func (s *Server) open() (conn, error) {
	onList := func() { s.stale.Store(true) }
	if s.cfg.URL != "" {
		return &httpConn{url: s.cfg.URL, headers: s.cfg.ResolvedHeaders, client: &http.Client{}, onList: onList}, nil
	}
	if _, err := os.Stat(tools.SandboxExec); err != nil {
		return nil, errors.New("sandbox-exec is not available; stdio MCP servers are disabled")
	}
	if err := os.MkdirAll(s.cfg.Dir, 0o700); err != nil {
		return nil, err
	}
	dir, err := filepath.EvalSymlinks(s.cfg.Dir)
	if err != nil {
		return nil, err
	}
	var reads []string
	for _, r := range s.cfg.Read {
		if real, err := filepath.EvalSymlinks(r); err == nil {
			r = real
		}
		reads = append(reads, r)
	}
	args := append([]string{"-p", tools.SandboxProfile(dir, reads, s.cfg.Network)}, s.cfg.Command...)
	cmd := exec.Command(tools.SandboxExec, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin:/usr/local/bin:/opt/homebrew/bin",
		"HOME=" + dir, "TMPDIR=" + dir, "LANG=en_US.UTF-8"}
	keys := make([]string, 0, len(s.cfg.ResolvedEnv))
	for k := range s.cfg.ResolvedEnv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		cmd.Env = append(cmd.Env, k+"="+s.cfg.ResolvedEnv[k])
	}
	return startStdio(cmd, onList)
}

func (s *Server) initialize(ctx context.Context, c conn) error {
	res, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "gostafson", "version": "1"},
	})
	if err != nil {
		return err
	}
	var r struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	if !supported[r.ProtocolVersion] {
		return fmt.Errorf("the server speaks MCP %q; this client supports 2025-03-26 to %s", r.ProtocolVersion, ProtocolVersion)
	}
	if h, ok := c.(*httpConn); ok {
		h.mu.Lock()
		h.version = r.ProtocolVersion
		h.mu.Unlock()
	}
	return c.notify(ctx, "notifications/initialized", nil)
}

// list fetches the server's tools (all pages). The caller holds mu.
func (s *Server) list(ctx context.Context) error {
	s.stale.Store(false)
	found := map[string]Listed{}
	cursor := ""
	for page := 0; page < 50; page++ {
		var params any
		if cursor != "" {
			params = map[string]any{"cursor": cursor}
		}
		res, err := s.conn.call(ctx, "tools/list", params)
		if err != nil {
			return fmt.Errorf("list tools of %s: %w", s.name, err)
		}
		var r struct {
			Tools []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				InputSchema json.RawMessage `json:"inputSchema"`
			} `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(res, &r); err != nil {
			return fmt.Errorf("list tools of %s: %w", s.name, err)
		}
		for _, t := range r.Tools {
			found[t.Name] = Listed{Name: t.Name, Description: t.Description, Schema: t.InputSchema,
				Hash: Hash(t.Name, t.Description, t.InputSchema)}
		}
		if cursor = r.NextCursor; cursor == "" {
			break
		}
	}
	s.tools = found
	return nil
}

// listing starts the server if needed and returns its current tools.
func (s *Server) listing(ctx context.Context) (map[string]Listed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensure(ctx); err != nil {
		return nil, err
	}
	if s.stale.Load() {
		lctx, cancel := context.WithTimeout(ctx, startTimeout)
		defer cancel()
		if err := s.list(lctx); err != nil {
			return nil, err
		}
	}
	return s.tools, nil
}

// turnState is shared by one turn's tools: each server is restarted at most
// once per turn after it stops (PRD FR-26).
type turnState struct {
	mu        sync.Mutex
	restarted map[string]bool
}

// call runs one tool. The tool must still match its pin; a stopped server is
// started again once per turn; a call that times out stops the server.
func (s *Server) call(ctx context.Context, ts *turnState, tool, pin string, args json.RawMessage) (string, error) {
	s.mu.Lock()
	if s.conn == nil || !s.conn.alive() {
		ts.mu.Lock()
		again := ts.restarted[s.name]
		ts.restarted[s.name] = true
		ts.mu.Unlock()
		if again {
			s.mu.Unlock()
			return "", fmt.Errorf("the %s MCP server stopped again; it won't be restarted until the next message", s.name)
		}
		if err := s.ensure(ctx); err != nil {
			s.mu.Unlock()
			return "", err
		}
	}
	if s.stale.Load() {
		lctx, cancel := context.WithTimeout(ctx, startTimeout)
		err := s.list(lctx)
		cancel()
		if err != nil {
			s.mu.Unlock()
			return "", err
		}
	}
	if l, ok := s.tools[tool]; !ok || l.Hash != pin {
		s.mu.Unlock()
		return "", fmt.Errorf("%s/%s changed since the owner pinned it, so it is disabled; tell the user", s.name, tool)
	}
	c := s.conn
	s.mu.Unlock()

	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage("{}")
	}
	cctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()
	res, err := c.call(cctx, "tools/call", map[string]any{"name": tool, "arguments": args})
	switch {
	case err == nil:
		return result(res)
	case cctx.Err() == context.DeadlineExceeded && ctx.Err() == nil:
		s.drop(c) // it may be stuck; the next call starts it again
		return "", fmt.Errorf("%s/%s didn't answer within %s; the server was stopped", s.name, tool, s.cfg.Timeout)
	case errors.Is(err, errDead):
		s.drop(c)
		return "", fmt.Errorf("%s/%s: %w", s.name, tool, err)
	default:
		return "", fmt.Errorf("%s/%s: %w", s.name, tool, err)
	}
}

// drop closes c if it is still the server's connection.
func (s *Server) drop(c conn) {
	s.mu.Lock()
	if s.conn == c {
		s.conn = nil
	}
	s.mu.Unlock()
	c.close()
}

func (s *Server) close() {
	s.mu.Lock()
	c := s.conn
	s.conn = nil
	s.mu.Unlock()
	if c != nil {
		c.close()
	}
}

// result turns a tools/call result into text for the model: text content
// only, capped; other content types are left out with a note. isError makes
// it an error the model sees as the tool result.
func result(raw json.RawMessage) (string, error) {
	var r struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return "", fmt.Errorf("bad tools/call result: %w", err)
	}
	var parts []string
	for _, c := range r.Content {
		if c.Type == "text" {
			parts = append(parts, c.Text)
		} else {
			parts = append(parts, fmt.Sprintf("[%s content left out: only text is passed on]", c.Type))
		}
	}
	out := strings.Join(parts, "\n")
	if strings.TrimSpace(out) == "" && len(r.Structured) > 0 {
		out = string(r.Structured)
	}
	if len(out) > tools.MaxOutput {
		out = out[:tools.MaxOutput] + "\n[truncated]"
	}
	if r.IsError {
		if out == "" {
			out = "the tool reported an error"
		}
		return "", errors.New(out)
	}
	if out == "" {
		out = "done; no output"
	}
	return out, nil
}

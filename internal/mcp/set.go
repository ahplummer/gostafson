package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ahplummer/gostafson/internal/audit"
	"github.com/ahplummer/gostafson/internal/client"
	"github.com/ahplummer/gostafson/internal/config"
	"github.com/ahplummer/gostafson/internal/tools"
)

// maxDescription caps a tool description shown to the model.
const maxDescription = 1024

// Set holds the configured servers.
type Set struct {
	servers map[string]*Server
	audit   *audit.Log
	log     *slog.Logger

	mu       sync.Mutex
	reported map[string]bool // disabled tools already logged, by server/tool/hash
}

// New prepares the servers; nothing starts until a turn needs one.
func New(servers map[string]*config.MCPServer, auditLog *audit.Log, logger *slog.Logger) *Set {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	s := &Set{servers: map[string]*Server{}, audit: auditLog, log: logger, reported: map[string]bool{}}
	for name, c := range servers {
		if c != nil {
			s.servers[name] = &Server{name: name, cfg: c}
		}
	}
	return s
}

// Close stops every running server.
func (s *Set) Close() {
	for _, srv := range s.servers {
		srv.close()
	}
}

// ToolName is the name the model sees for a server's tool.
func ToolName(server, tool string) string { return server + "__" + tool }

// Tools returns one turn's MCP tools for a profile: those it lists by name
// whose server is running, offers the tool, and matches the pin. Servers are
// started here on first use. A remote profile gets nothing from a server
// without cloud = true (config refuses that too). Tools that don't qualify
// are left out and logged; the rest of the turn goes on without them.
func (s *Set) Tools(ctx context.Context, p *config.Profile) map[string]tools.Tool {
	out := map[string]tools.Tool{}
	ts := &turnState{restarted: map[string]bool{}}
	for _, entry := range p.Tools {
		server, tool, ok := config.MCPRef(entry)
		if !ok {
			continue
		}
		srv := s.servers[server]
		if srv == nil || (p.Remote() && !srv.cfg.Cloud) {
			continue
		}
		listed, err := srv.listing(ctx)
		if err != nil {
			s.log.Warn("mcp server unavailable", "server", server, "err", err)
			continue
		}
		l, ok := listed[tool]
		if !ok {
			s.log.Warn("mcp tool not offered by its server", "server", server, "tool", tool)
			continue
		}
		pin := srv.cfg.Tools[tool]
		if reason := pinProblem(pin, l); reason != "" {
			s.disabled(p.Name, server, l, pin, reason)
			continue
		}
		out[ToolName(server, tool)] = s.tool(srv, l, pin, ts)
	}
	return out
}

// pinProblem says why a tool can't be used, or "" when it matches its pin.
func pinProblem(pin *config.MCPTool, l Listed) string {
	switch {
	case pin == nil || pin.SHA256 == "":
		return "mcp tool not pinned"
	case pin.SHA256 != l.Hash:
		return "mcp tool changed since it was pinned"
	}
	return ""
}

// disabled logs a tool left out because of its pin, once per tool and hash,
// in the service log and the audit log.
func (s *Set) disabled(profile, server string, l Listed, pin *config.MCPTool, reason string) {
	key := server + "/" + l.Name + "/" + l.Hash
	s.mu.Lock()
	seen := s.reported[key]
	s.reported[key] = true
	s.mu.Unlock()
	if seen {
		return
	}
	s.log.Warn(reason, "server", server, "tool", l.Name, "sha256", l.Hash)
	if s.audit == nil {
		return
	}
	notes := map[string]string{"sha256": l.Hash}
	if pin != nil && pin.SHA256 != "" {
		notes["pinned"] = pin.SHA256
	}
	s.audit.Write(audit.ToolCall{Time: time.Now().UTC(), Kind: "mcp", Profile: profile,
		Tool: "mcp:" + server + "/" + l.Name, Args: json.RawMessage("{}"), Guard: "deny", Reason: reason, Notes: notes})
}

func (s *Set) tool(srv *Server, l Listed, pin *config.MCPTool, ts *turnState) tools.Tool {
	schema := l.Schema
	var probe map[string]any
	if json.Unmarshal(schema, &probe) != nil || probe["type"] != "object" {
		schema = json.RawMessage(`{"type":"object"}`)
	}
	desc := l.Description
	if len(desc) > maxDescription {
		desc = desc[:maxDescription] + "..."
	}
	t := tools.Tool{
		Def: client.Tool{Type: "function", Function: client.ToolFunction{
			Name: ToolName(srv.name, l.Name), Description: desc, Parameters: schema}},
		Run: func(ctx context.Context, _ *os.Root, args json.RawMessage) (string, error) {
			tools.Note(ctx, "mcp", srv.name+"/"+l.Name)
			return srv.call(ctx, ts, l.Name, pin.SHA256, args)
		},
		NotLocal: true,
	}
	if pin.Asks() {
		t.Confirm = func(_ *os.Root, args json.RawMessage) string {
			return question(srv, l.Name, args)
		}
	}
	return t
}

// question is the approval prompt: server, tool and arguments, and where they
// go for an HTTP server.
func question(srv *Server, tool string, args json.RawMessage) string {
	a := strings.Join(strings.Fields(string(args)), " ")
	if r := []rune(a); len(r) > 300 {
		a = string(r[:300]) + "..."
	}
	where := ""
	if srv.cfg.URL != "" {
		where = " (sent to " + strings.TrimPrefix(srv.kind(), "HTTP, ") + ")"
	}
	return fmt.Sprintf("MCP %s/%s %s%s?", srv.name, tool, a, where)
}

// Report lists each server, its state and its tools for /mcp, starting
// servers that aren't running. For each tool: which profiles list it,
// whether it matches its pin, and the hash to pin.
func (s *Set) Report(ctx context.Context, profiles map[string]*config.Profile) string {
	if len(s.servers) == 0 {
		return "no MCP servers configured ([mcp.<name>] in the host config)"
	}
	names := make([]string, 0, len(s.servers))
	for n := range s.servers {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for i, name := range names {
		if i > 0 {
			b.WriteString("\n")
		}
		srv := s.servers[name]
		users := map[string][]string{} // tool -> profiles listing it
		for pn, p := range profiles {
			for _, e := range p.Tools {
				if sv, t, ok := config.MCPRef(e); ok && sv == name {
					users[t] = append(users[t], pn)
				}
			}
		}
		listed, err := srv.listing(ctx)
		if err != nil {
			fmt.Fprintf(&b, "%s (%s): not running: %v\n", name, srv.kind(), err)
			continue
		}
		fmt.Fprintf(&b, "%s (%s): running, %d tools\n", name, srv.kind(), len(listed))
		tnames := make([]string, 0, len(listed))
		for t := range listed {
			tnames = append(tnames, t)
		}
		sort.Strings(tnames)
		for _, t := range tnames {
			l := listed[t]
			pin := srv.cfg.Tools[t]
			state := "pinned"
			switch problem := pinProblem(pin, l); {
			case problem == "mcp tool not pinned":
				state = "not pinned"
			case problem != "":
				state = "CHANGED since it was pinned"
			}
			use := "listed by no profile"
			if ps := users[t]; len(ps) > 0 {
				sort.Strings(ps)
				use = "listed by " + strings.Join(ps, ", ")
			}
			asks := ""
			if !pin.Asks() {
				asks = ", runs without asking"
			}
			fmt.Fprintf(&b, "  %s: %s, %s%s\n", t, state, use, asks)
			if d := strings.Join(strings.Fields(l.Description), " "); d != "" {
				if r := []rune(d); len(r) > 160 {
					d = string(r[:160]) + "..."
				}
				fmt.Fprintf(&b, "    %s\n", d)
			}
			if state != "pinned" {
				fmt.Fprintf(&b, "    to use it: [mcp.%s.tools.%s] sha256 = %q\n", name, t, l.Hash)
			}
			delete(users, t)
		}
		for t, ps := range users {
			fmt.Fprintf(&b, "  %s: listed by %s, but the server doesn't offer it\n", t, strings.Join(ps, ", "))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// Package mcp is a tools-only MCP client (PRD FR-26, D48): JSON-RPC 2.0 over
// a stdio child process or a Streamable HTTP URL, on the standard library.
// It sends initialize, tools/list and tools/call, declares no client
// capabilities, and answers anything a server asks of it with an error
// (except ping).
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// ProtocolVersion is the MCP revision this client speaks first.
const ProtocolVersion = "2025-11-25"

// supported are the revisions it accepts from a server; tools work the same
// way in each.
var supported = map[string]bool{"2025-11-25": true, "2025-06-18": true, "2025-03-26": true}

const maxMessage = 4 << 20 // bytes in one JSON-RPC message

// errDead means the connection is gone (the process exited or was stopped);
// the server can be started again.
var errDead = errors.New("the MCP server is not running")

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("MCP error %d: %s", e.Code, e.Message) }

// message is any JSON-RPC message: a request, a response or a notification.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func (m *message) isResponse() bool { return m.Method == "" && len(m.ID) > 0 }

// conn is one transport.
type conn interface {
	call(ctx context.Context, method string, params any) (json.RawMessage, error)
	notify(ctx context.Context, method string, params any) error
	alive() bool
	close()
}

func request(id int64, method string, params any) ([]byte, error) {
	m := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != 0 {
		m["id"] = id
	}
	if params != nil {
		m["params"] = params
	}
	return json.Marshal(m)
}

// --- stdio ---

// stdioConn talks to a child process: one JSON message per line each way.
type stdioConn struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	writeMu sync.Mutex
	nextID  atomic.Int64
	onList  func() // tools/list_changed

	mu      sync.Mutex
	pending map[string]chan *message
	dead    bool
	stderr  tail
	done    chan struct{}
}

// startStdio starts cmd (already set up: path, args, dir, env) and reads its
// output until it exits.
func startStdio(cmd *exec.Cmd, onList func()) (*stdioConn, error) {
	c := &stdioConn{cmd: cmd, onList: onList, pending: map[string]chan *message{}, done: make(chan struct{})}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = &c.stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c.stdin = in
	go c.read(out)
	return c, nil
}

func (c *stdioConn) read(out io.Reader) {
	r := bufio.NewReaderSize(out, 64<<10)
	for {
		line, err := readLine(r)
		if err != nil {
			break
		}
		var m message
		if json.Unmarshal(line, &m) != nil {
			continue // not JSON-RPC (a stray log line); ignore it
		}
		switch {
		case m.isResponse():
			c.mu.Lock()
			ch := c.pending[string(m.ID)]
			delete(c.pending, string(m.ID))
			c.mu.Unlock()
			if ch != nil {
				ch <- &m
			}
		case m.Method != "" && len(m.ID) > 0: // a request from the server
			c.answer(m)
		case m.Method == "notifications/tools/list_changed" && c.onList != nil:
			c.onList()
		}
	}
	c.cmd.Wait()
	c.mu.Lock()
	c.dead = true
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	close(c.done)
}

// readLine reads one line of at most maxMessage bytes; a longer line is
// skipped.
func readLine(r *bufio.Reader) ([]byte, error) {
	buf := []byte{}
	over := false
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		if !over && len(buf)+len(chunk) > maxMessage {
			over, buf = true, []byte{}
		}
		if !over {
			buf = append(buf, chunk...)
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

// answer replies to a request from the server: ping gets an empty result,
// anything else (sampling, roots, elicitation) an error, since the client
// declared none of those capabilities.
func (c *stdioConn) answer(m message) {
	reply := map[string]any{"jsonrpc": "2.0", "id": m.ID}
	if m.Method == "ping" {
		reply["result"] = map[string]any{}
	} else {
		reply["error"] = rpcError{Code: -32601, Message: "not supported by this client"}
	}
	b, _ := json.Marshal(reply)
	c.write(b)
}

func (c *stdioConn) write(b []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.stdin.Write(append(b, '\n'))
	return err
}

func (c *stdioConn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	b, err := request(id, method, params)
	if err != nil {
		return nil, err
	}
	ch := make(chan *message, 1)
	key := fmt.Sprint(id)
	c.mu.Lock()
	if c.dead {
		c.mu.Unlock()
		return nil, c.deadErr()
	}
	c.pending[key] = ch
	c.mu.Unlock()
	if err := c.write(b); err != nil {
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
		return nil, c.deadErr()
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return nil, c.deadErr()
		}
		if m.Error != nil {
			return nil, m.Error
		}
		return m.Result, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

// deadErr is errDead with the end of the server's stderr, which usually says
// why it stopped.
func (c *stdioConn) deadErr() error {
	if s := strings.TrimSpace(c.stderr.String()); s != "" {
		return fmt.Errorf("%w; its last output: %s", errDead, s)
	}
	return errDead
}

func (c *stdioConn) notify(_ context.Context, method string, params any) error {
	b, err := request(0, method, params)
	if err != nil {
		return err
	}
	return c.write(b)
}

// close stops the process group: stdin closed first, then a kill if it
// hasn't exited after a second.
func (c *stdioConn) close() {
	c.stdin.Close()
	select {
	case <-c.done:
		return
	case <-time.After(time.Second):
	}
	if c.cmd.Process != nil {
		syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
	}
	<-c.done
}

func (c *stdioConn) alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.dead
}

// tail keeps the last 2 KiB written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2048 {
		t.buf = t.buf[len(t.buf)-2048:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// --- Streamable HTTP ---

// httpConn posts each message to one URL; a response comes back as JSON or
// as an event stream that carries it.
type httpConn struct {
	url     string
	headers map[string]string
	client  *http.Client
	nextID  atomic.Int64
	onList  func()

	mu      sync.Mutex
	session string // Mcp-Session-Id from initialize
	version string // negotiated protocol version, sent after initialize
}

func (c *httpConn) post(ctx context.Context, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	c.mu.Lock()
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	if c.version != "" {
		req.Header.Set("MCP-Protocol-Version", c.version)
	}
	c.mu.Unlock()
	return c.client.Do(req)
}

func (c *httpConn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	b, err := request(id, method, params)
	if err != nil {
		return nil, err
	}
	resp, err := c.post(ctx, b)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && c.hasSession() {
		return nil, errDead // the session expired; start a new one
	}
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return nil, fmt.Errorf("%s: %s %s", method, resp.Status, strings.TrimSpace(string(msg)))
	}
	if s := resp.Header.Get("Mcp-Session-Id"); s != "" && method == "initialize" {
		c.mu.Lock()
		c.session = s
		c.mu.Unlock()
	}
	want := fmt.Sprint(id)
	var m *message
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if ct == "text/event-stream" {
		m, err = c.fromStream(resp.Body, want)
	} else {
		m = &message{}
		err = json.NewDecoder(io.LimitReader(resp.Body, maxMessage)).Decode(m)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	if m.Error != nil {
		return nil, m.Error
	}
	return m.Result, nil
}

// fromStream reads server-sent events until the response with id want.
// Notifications on the way are handled; requests from the server are
// ignored (there is no reply channel in this stream).
func (c *httpConn) fromStream(body io.Reader, want string) (*message, error) {
	r := bufio.NewReaderSize(body, 64<<10)
	var data []byte
	for {
		line, err := readLine(r)
		if err != nil {
			return nil, fmt.Errorf("the event stream ended without a response")
		}
		switch {
		case bytes.HasPrefix(line, []byte("data:")):
			data = append(data, bytes.TrimPrefix(bytes.TrimPrefix(line, []byte("data:")), []byte(" "))...)
			continue
		case len(line) != 0:
			continue // event:, id:, retry: or a comment
		}
		if len(data) == 0 {
			continue
		}
		var m message
		err = json.Unmarshal(data, &m)
		data = data[:0]
		if err != nil {
			continue
		}
		if m.isResponse() && string(m.ID) == want {
			return &m, nil
		}
		if m.Method == "notifications/tools/list_changed" && c.onList != nil {
			c.onList()
		}
	}
}

func (c *httpConn) alive() bool { return true }

func (c *httpConn) hasSession() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session != ""
}

func (c *httpConn) notify(ctx context.Context, method string, params any) error {
	b, err := request(0, method, params)
	if err != nil {
		return err
	}
	resp, err := c.post(ctx, b)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s: %s", method, resp.Status)
	}
	return nil
}

// close ends the session, if the server gave one.
func (c *httpConn) close() {
	c.mu.Lock()
	s := c.session
	c.mu.Unlock()
	if s == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.url, nil)
	if err != nil {
		return
	}
	req.Header.Set("Mcp-Session-Id", s)
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	if resp, err := c.client.Do(req); err == nil {
		resp.Body.Close()
	}
}

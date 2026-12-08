package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ahplummer/gostafson/internal/client"
	"github.com/ahplummer/gostafson/internal/sessions"
	"github.com/ahplummer/gostafson/internal/transport"
)

// A turn that used tools: the title must come from the question and the
// final reply, not from the tool messages at the end.
func TestFirstExchange(t *testing.T) {
	msgs := []client.Message{
		{Role: "user", Content: "what are the winterizing settings?"},
		{Role: "assistant", Content: "Searching.", ToolCalls: []client.ToolCall{{ID: "1"}}},
		{Role: "tool", Content: "manual text", ToolCallID: "1"},
		{Role: "assistant", ToolCalls: []client.ToolCall{{ID: "2"}}},
		{Role: "tool", Content: "more text", ToolCallID: "2"},
		{Role: "assistant", Content: "Turn the valve to Winterize."},
		{Role: "user", Content: "and after?"},
		{Role: "assistant", Content: "Drain it."},
	}
	user, reply := firstExchange(msgs)
	if user != "what are the winterizing settings?" || reply != "Turn the valve to Winterize." {
		t.Errorf("got %q / %q", user, reply)
	}
	if u, _ := firstExchange(msgs[1:6]); u != "" {
		t.Errorf("no user message, got %q", u)
	}
}

// Moving a conversation that searched its project's sources asks first;
// its tool calls are counted from the stored history.
func TestProjectToolResults(t *testing.T) {
	store, err := sessions.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	c, _ := store.New(ctx, "web")
	call := func(name string) client.ToolCall {
		return client.ToolCall{ID: name, Type: "function", Function: client.FunctionCall{Name: name, Arguments: "{}"}}
	}
	store.Append(ctx, c.ID,
		client.Message{Role: "user", Content: "oil?"},
		client.Message{Role: "assistant", ToolCalls: []client.ToolCall{call("project_search"), call("list_dir")}},
		client.Message{Role: "tool", ToolCallID: "project_search", Content: "manual p. 84"},
		client.Message{Role: "tool", ToolCallID: "list_dir", Content: "a.txt"},
		client.Message{Role: "assistant", ToolCalls: []client.ToolCall{call("project_read")}},
		client.Message{Role: "tool", ToolCallID: "project_read", Content: "page text"},
		client.Message{Role: "assistant", Content: "5W-30"})
	a := &app{store: store}
	if n := a.projectToolResults(ctx, c.ID); n != 2 {
		t.Errorf("project tool results = %d, want 2", n)
	}
}

func TestHistoryKeepsSavedFiles(t *testing.T) {
	call := func(id, name, args string) client.ToolCall {
		return client.ToolCall{ID: id, Type: "function", Function: client.FunctionCall{Name: name, Arguments: args}}
	}
	msgs := []client.Message{
		{Role: "user", Content: "make a diagram"},
		{Role: "assistant", Profile: "sonnet", ToolCalls: []client.ToolCall{
			call("1", "skill_read", `{"name":"infographic","file":"template.html"}`),
			call("2", "write_file", `{"path":"graphics/a.html","content":"x"}`),
			call("3", "write_file", `{"path":"graphics/b.html","content":"x"}`)}},
		{Role: "tool", ToolCallID: "1", Content: "<html>"},
		{Role: "tool", ToolCallID: "2", Content: "wrote 1 bytes"},
		{Role: "tool", ToolCallID: "3", Content: "error: The user said no to this."},
		{Role: "assistant", Profile: "sonnet", Content: "saved graphics/a.html"},
		{Role: "user", Content: "and in chat?"},
		{Role: "assistant", Profile: "default", ToolCalls: []client.ToolCall{call("4", "write_file", `{"path":"c.html"}`)}},
		{Role: "tool", ToolCallID: "4", Content: "wrote"},
		{Role: "assistant", Profile: "default", Content: "done"},
	}
	out := historyMessages(msgs, func(p string) bool { return p == "sonnet" })
	if len(out) != 4 {
		t.Fatalf("got %d messages: %+v", len(out), out)
	}
	want := []transport.SavedFile{{Profile: "sonnet", Path: "graphics/a.html", URL: "/files/sonnet/graphics/a.html"}}
	if len(out[1].Files) != 1 || out[1].Files[0] != want[0] {
		t.Errorf("files = %+v, want %+v (refused write and other files left out)", out[1].Files, want)
	}
	if len(out[3].Files) != 0 {
		t.Errorf("a profile without a root got links: %+v", out[3].Files)
	}
}

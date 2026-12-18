package main

import (
	"errors"
	"testing"

	"github.com/ahplummer/gostafson/internal/loop"
)

func TestProgressLine(t *testing.T) {
	for _, c := range []struct {
		step loop.Step
		want string
	}{
		{loop.Step{Call: 1}, ""},
		{loop.Step{Call: 3}, "model call 3…"},
		{loop.Step{Call: 1, Tool: "skill_load", Args: `{"name":"infographic"}`}, "skill_load infographic"},
		{loop.Step{Call: 2, Tool: "skill_read", Args: `{"name":"infographic","file":"template.html"}`}, "skill_read infographic/template.html"},
		{loop.Step{Call: 3, Tool: "write_file", Args: `{"path":"graphics/a.html","content":"<html>secret</html>"}`}, "write_file graphics/a.html"},
		{loop.Step{Call: 1, Tool: "search_files", Args: `{"query":"TODO","path":"src"}`}, `search_files "TODO" in src`},
		{loop.Step{Call: 1, Tool: "run", Args: `{"command":"git status","args":["-s"]}`}, "run git status -s"},
		{loop.Step{Call: 1, Tool: "list_dir", Args: `not json`}, "list_dir"},
		{loop.Step{Call: 1, Tool: "list_dir", Args: `{"path":"."}`, Done: true}, ""},
	} {
		if got := progressLine(c.step); got != c.want {
			t.Errorf("progressLine(%+v) = %q, want %q", c.step, got, c.want)
		}
	}
}

func TestSavedFile(t *testing.T) {
	ok := loop.Step{Tool: "write_file", Args: `{"path":"./graphics/a.html","content":"x"}`, Done: true}
	if got := savedFile(ok); got != "graphics/a.html" {
		t.Errorf("savedFile = %q", got)
	}
	edit := loop.Step{Tool: "edit_file", Args: `{"path":"index.html","old":"a","new":"b"}`, Done: true}
	if got := savedFile(edit); got != "index.html" {
		t.Errorf("savedFile(edit_file) = %q", got)
	}
	for _, s := range []loop.Step{
		{Tool: "write_file", Args: `{"path":"a.html"}`},                                   // not run yet
		{Tool: "write_file", Args: `{"path":"a.html"}`, Done: true, Err: errors.New("x")}, // failed or refused
		{Tool: "read_file", Args: `{"path":"a.html"}`, Done: true},
		{Tool: "write_file", Args: `{"path":"../a.html"}`, Done: true},
		{Tool: "write_file", Args: `{"path":"/etc/a"}`, Done: true},
	} {
		if got := savedFile(s); got != "" {
			t.Errorf("savedFile(%+v) = %q, want none", s, got)
		}
	}
}

func TestRunsTurn(t *testing.T) {
	for text, want := range map[string]bool{
		"hello":                         true,
		"@code fix it":                  true,
		"/skill infographic a diagram":  true,
		"/skill infographic":            true, // "Use the infographic skill."
		"/skill":                        false,
		"/new how often to change oil?": true,
		"/new":                          false,
		"/status":                       false,
		"/chats":                        false,
	} {
		if got := runsTurn(text); got != want {
			t.Errorf("runsTurn(%q) = %v, want %v", text, got, want)
		}
	}
}

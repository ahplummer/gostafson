package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/ahplummer/gostafson/internal/audit"
	"github.com/ahplummer/gostafson/internal/guard"
	"github.com/ahplummer/gostafson/internal/loop"
	"github.com/ahplummer/gostafson/internal/tools"
	"github.com/ahplummer/gostafson/internal/transport"
)

// progressLine is what a transport shows for one step of a turn: the tool
// and the one argument that says what it touches, never file contents. The
// first model call and finished tool calls show nothing; the spinner already
// says a turn is running.
func progressLine(s loop.Step) string {
	if s.Done {
		return ""
	}
	if s.Tool == "" {
		if s.Call <= 1 {
			return ""
		}
		return fmt.Sprintf("model call %d…", s.Call)
	}
	var args map[string]any
	json.Unmarshal([]byte(s.Args), &args)
	str := func(k string) string {
		v, _ := args[k].(string)
		return v
	}
	var what string
	switch {
	case str("file") != "" && str("name") != "": // skill_read
		what = str("name") + "/" + str("file")
	case str("command") != "": // run
		what = str("command")
		if a, ok := args["args"].([]any); ok {
			for _, x := range a {
				what += " " + fmt.Sprint(x)
			}
		}
	case str("path") != "":
		what = str("path")
		if q := str("query"); q != "" {
			what = fmt.Sprintf("%q in %s", q, what)
		}
	case str("query") != "":
		what = fmt.Sprintf("%q", str("query"))
	case str("name") != "":
		what = str("name")
	}
	what = strings.Join(strings.Fields(what), " ")
	if r := []rune(what); len(r) > 80 {
		what = string(r[:79]) + "…"
	}
	return strings.TrimSpace(s.Tool + " " + what)
}

// savedFile is the path a successful write_file or edit_file call saved, or "".
func savedFile(s loop.Step) string {
	if !s.Done || s.Err != nil || (s.Tool != "write_file" && s.Tool != "edit_file") {
		return ""
	}
	var a struct{ Path string }
	if json.Unmarshal([]byte(s.Args), &a) != nil {
		return ""
	}
	rel, err := tools.Rel(a.Path)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

// maxDownload is the largest file a web download link serves.
const maxDownload = 32 << 20

// readFile serves a download link (PRD D46): a file under a profile's root,
// read through that profile's guard, with an audit record.
func (a *app) readFile(profile, path string) ([]byte, error) {
	g, ok := a.guards[profile]
	if !ok {
		return nil, guard.ErrNotFound
	}
	start := time.Now()
	data, err := g.ReadFile(path, maxDownload)
	args, _ := json.Marshal(map[string]string{"path": path})
	rec := audit.ToolCall{Time: start.UTC(), Kind: "download", TraceID: audit.NewTraceID(), SpanID: audit.NewSpanID(),
		Chat: transport.WebChat, Profile: profile, Tool: "download", Args: args, Guard: "allow",
		ResultBytes: len(data), DurationMS: time.Since(start).Milliseconds()}
	if err != nil {
		rec.Guard, rec.Error = "deny", err.Error()
	}
	if werr := a.audit.Write(rec); werr != nil && err == nil {
		return nil, werr
	}
	return data, err
}

package tools

// edit_file (PRD FR-25, D47): find and replace in an existing file, so a
// small model changes a line without writing the whole file out again.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	editContext   = 3  // lines shown around a change in the result
	maxDiffLines  = 20 // lines of diff in the approval question
	maxNearbyHint = 5  // lines shown when old isn't found
)

const editSchema = `{"type":"object","properties":{
		"path":{"type":"string","description":"Path relative to the working directory."},
		"old":{"type":"string","description":"Exact text to replace, copied from the file, with enough lines around it to occur only once."},
		"new":{"type":"string","description":"Text to put in its place."},
		"replace_all":{"type":"boolean","description":"Replace every occurrence of old. Default false."}},"required":["path","old","new"]}`

// EditTool returns edit_file.
func EditTool() Tool {
	desc := "Replace text in an existing file. old must match the file exactly and occur once. " +
		`Example: {"path":"index.html","old":"<h1>Hi</h1>","new":"<h1>Hello</h1>"}`
	return Tool{Def: def("edit_file", desc, editSchema), Run: editFile, Confirm: confirmEdit}
}

// edit is a planned change: the file's current and new contents.
type edit struct {
	path       string
	perm       os.FileMode
	before     string
	after      string
	matches    int
	whitespace bool // matched by the whitespace-tolerant retry
	start, end int  // first and last changed line of after (1-based), for the result
}

// planEdit reads the file and works out the change without writing anything.
// Confirm and Run both call it, so the question shows what Run will do.
func planEdit(root *os.Root, raw json.RawMessage) (*edit, error) {
	var a struct {
		Path       string `json:"path"`
		Old        string `json:"old"`
		New        string `json:"new"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	p, err := Rel(a.Path)
	if err != nil {
		return nil, err
	}
	if p == "." {
		return nil, errors.New("path is required")
	}
	if InGitDir(p) {
		return nil, fmt.Errorf("%s: files inside .git are off limits", p)
	}
	if a.Old == "" {
		return nil, errors.New("old is empty; to create a file or replace all of it, use write_file")
	}
	if a.Old == a.New {
		return nil, errors.New("old and new are the same; nothing to change")
	}
	info, err := root.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s does not exist; use write_file to create it", p)
		}
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", p)
	}
	if info.Size() > MaxWrite {
		return nil, fmt.Errorf("%s is %d bytes; edit_file works on files up to %d", p, info.Size(), MaxWrite)
	}
	data, err := root.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if !isText(data) {
		return nil, fmt.Errorf("%s is not a text file", p)
	}
	e := &edit{path: p, perm: info.Mode().Perm(), before: string(data)}

	n := strings.Count(e.before, a.Old)
	switch {
	case n == 1 || (n > 1 && a.ReplaceAll):
		e.matches = n
		e.after = strings.ReplaceAll(e.before, a.Old, a.New)
	case n > 1:
		return nil, fmt.Errorf("old occurs %d times in %s; nothing was changed. Include more of the surrounding lines so it occurs once, or set replace_all to change every one", n, p)
	default:
		after, count := looseReplace(e.before, a.Old, a.New)
		switch {
		case count == 1:
			e.matches, e.after, e.whitespace = 1, after, true
		case count > 1:
			return nil, fmt.Errorf("old isn't in %s exactly, and ignoring whitespace it matches %d places; nothing was changed. Read the file and copy old exactly", p, count)
		default:
			return nil, notFound(p, e.before, a.Old)
		}
	}
	e.start, e.end = changedLines(e.before, e.after)
	return e, nil
}

// looseReplace finds old in s comparing whole lines with leading and trailing
// whitespace ignored, and returns s with the match replaced and the number of
// matches. With one match, new is re-indented by the difference between the
// file's indentation and old's on the first line, so a model that dropped or
// changed the indentation of old doesn't shift the code it writes.
func looseReplace(s, old, new string) (string, int) {
	oldLines := strings.Split(strings.Trim(old, "\r\n"), "\n")
	want := make([]string, len(oldLines))
	blank := true
	for i, l := range oldLines {
		want[i] = strings.TrimSpace(l)
		blank = blank && want[i] == ""
	}
	if blank {
		return s, 0
	}
	lines := strings.SplitAfter(s, "\n")
	count, at := 0, -1
	for i := 0; i+len(want) <= len(lines); i++ {
		ok := true
		for j, w := range want {
			if strings.TrimSpace(lines[i+j]) != w {
				ok = false
				break
			}
		}
		if ok {
			count++
			at = i
		}
	}
	if count != 1 {
		return s, count
	}

	fileIndent := indent(lines[at])
	oldIndent := indent(oldLines[0])
	var b strings.Builder
	for i, l := range strings.Split(new, "\n") {
		if i > 0 {
			b.WriteString("\n")
		}
		if l != "" && strings.HasPrefix(l, oldIndent) {
			l = fileIndent + l[len(oldIndent):]
		}
		b.WriteString(l)
	}
	repl := b.String()

	last := lines[at+len(want)-1]
	ending := last[len(strings.TrimRight(last, "\r\n")):] // keep the last matched line's line ending
	crlf := strings.Contains(s, "\r\n")
	if crlf && !strings.Contains(repl, "\r") {
		repl = strings.ReplaceAll(repl, "\n", "\r\n")
	}
	if strings.TrimSpace(repl) == "" {
		repl = "" // a deletion takes the matched lines' endings with them
	} else {
		repl = strings.TrimRight(repl, "\r\n") + ending
	}
	head := strings.Join(lines[:at], "")
	tail := strings.Join(lines[at+len(want):], "")
	return head + repl + tail, 1
}

func indent(l string) string {
	return l[:len(l)-len(strings.TrimLeft(l, " \t"))]
}

// notFound explains a miss and shows the lines that look most like the first
// line of old, so the model can retry without reading the whole file again.
func notFound(p, s, old string) error {
	first := ""
	for _, l := range strings.Split(old, "\n") {
		if strings.TrimSpace(l) != "" {
			first = strings.TrimSpace(l)
			break
		}
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	best, score := -1, 0
	for i, l := range lines {
		if n := similarity(first, l); n > score {
			best, score = i, n
		}
	}
	msg := fmt.Sprintf("old was not found in %s; nothing was changed", p)
	if best < 0 {
		return errors.New(msg + ". Read the file to see its current text, then copy old exactly")
	}
	from := max(0, best-maxNearbyHint/2)
	to := min(len(lines), from+maxNearbyHint)
	return fmt.Errorf("%s. The closest lines in the file:\n%sCopy old exactly from these lines and try again", msg, numbered(lines, from, to))
}

// similarity counts the words of a that also appear in b.
func similarity(a, b string) int {
	words := map[string]bool{}
	for _, w := range strings.Fields(b) {
		words[w] = true
	}
	n := 0
	for _, w := range strings.Fields(a) {
		if words[w] {
			n++
		}
	}
	return n
}

// numbered formats lines[from:to] with 1-based line numbers.
func numbered(lines []string, from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		l := strings.TrimRight(lines[i], "\r")
		if len(l) > maxLine {
			l = l[:maxLine] + "..."
		}
		fmt.Fprintf(&b, "%4d  %s\n", i+1, l)
	}
	return b.String()
}

// splitLines splits text into lines without their endings.
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	ls := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i, l := range ls {
		ls[i] = strings.TrimSuffix(l, "\r")
	}
	return ls
}

// diffRange returns the lines common to the start and end of a and b; the
// lines between are the change (one block, which covers every match of a
// replace_all).
func diffRange(a, b []string) (prefix, suffix int) {
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	return prefix, suffix
}

// changedLines returns the first and last line of after that differ from
// before (1-based); end < start when lines were only removed.
func changedLines(before, after string) (int, int) {
	a, b := splitLines(before), splitLines(after)
	prefix, suffix := diffRange(a, b)
	return prefix + 1, len(b) - suffix
}

func editFile(ctx context.Context, root *os.Root, raw json.RawMessage) (string, error) {
	e, err := planEdit(root, raw)
	if err != nil {
		return "", err
	}
	if err := replaceFile(root, e.path, []byte(e.after), e.perm); err != nil {
		return "", err
	}
	Note(ctx, "matches", fmt.Sprint(e.matches))
	Note(ctx, "sha256_before", sha(e.before))
	Note(ctx, "sha256_after", sha(e.after))
	if e.whitespace {
		Note(ctx, "whitespace", "true")
	}

	var b strings.Builder
	switch {
	case e.matches > 1:
		fmt.Fprintf(&b, "edited %s: replaced %d matches.", e.path, e.matches)
	case e.whitespace:
		fmt.Fprintf(&b, "edited %s: replaced 1 match (found by ignoring whitespace).", e.path)
	default:
		fmt.Fprintf(&b, "edited %s: replaced 1 match.", e.path)
	}
	lines := splitLines(e.after)
	from := max(0, e.start-1-editContext)
	to := min(len(lines), max(e.end, e.start-1)+editContext)
	if from < to {
		fmt.Fprintf(&b, " Lines %d-%d now:\n%s", from+1, to, numbered(lines, from, to))
	}
	out := b.String()
	if len(out) > MaxOutput {
		out = out[:MaxOutput] + "\n[truncated]"
	}
	return out, nil
}

// replaceFile writes data to a new file beside p and renames it over p, so a
// failed write leaves the original as it was. The new file gets perm.
func replaceFile(root *os.Root, p string, data []byte, perm os.FileMode) error {
	var rnd [6]byte
	rand.Read(rnd[:])
	tmp := filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+".edit-"+hex.EncodeToString(rnd[:]))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(perm)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Rename(tmp, p)
	}
	if err != nil {
		root.Remove(tmp)
	}
	return err
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// confirmEdit asks before every edit, showing the change as a short diff.
// A call that would fail asks nothing: Run reports the error.
func confirmEdit(root *os.Root, raw json.RawMessage) string {
	e, err := planEdit(root, raw)
	if err != nil {
		return ""
	}
	a, b := splitLines(e.before), splitLines(e.after)
	prefix, suffix := diffRange(a, b)
	removed, added := a[prefix:len(a)-suffix], b[prefix:len(b)-suffix]

	var q strings.Builder
	fmt.Fprintf(&q, "edit %s: -%d +%d lines", e.path, len(removed), len(added))
	if e.matches > 1 {
		fmt.Fprintf(&q, ", %d matches", e.matches)
	}
	q.WriteString("\n")
	shown := 0
	for _, part := range []struct {
		sign  string
		lines []string
	}{{"- ", removed}, {"+ ", added}} {
		for _, l := range part.lines {
			if shown == maxDiffLines {
				break
			}
			if len(l) > maxLine {
				l = l[:maxLine] + "..."
			}
			q.WriteString(part.sign + l + "\n")
			shown++
		}
	}
	if more := len(removed) + len(added) - shown; more > 0 {
		fmt.Fprintf(&q, "... %d more lines\n", more)
	}
	q.WriteString("apply this edit?")
	return q.String()
}

type notesKey struct{}

// WithNotes returns a context that collects Note calls for a tool call's
// audit record, and the map they go into.
func WithNotes(ctx context.Context) (context.Context, map[string]string) {
	m := map[string]string{}
	return context.WithValue(ctx, notesKey{}, m), m
}

// Note records a detail for the call's audit record; without WithNotes it
// does nothing.
func Note(ctx context.Context, key, value string) {
	if m, ok := ctx.Value(notesKey{}).(map[string]string); ok {
		m[key] = value
	}
}

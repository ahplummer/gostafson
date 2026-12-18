package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func editArgs(t *testing.T, path, old, new string, all bool) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"path": path, "old": old, "new": new, "replace_all": all})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func readRoot(t *testing.T, r *os.Root, p string) string {
	t.Helper()
	b, err := r.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// One line changed in a 300-line file; every other byte stays the same.
func TestEditLongFile(t *testing.T) {
	r := setup(t)
	var b strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "line %d: some text\n", i)
	}
	orig := b.String()
	os.WriteFile(filepath.Join(r.Name(), "long.txt"), []byte(orig), 0o640)

	out, err := call(t, r, "edit_file", editArgs(t, "long.txt", "line 150: some text", "line 150: changed", false))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(orig, "line 150: some text", "line 150: changed", 1)
	if got := readRoot(t, r, "long.txt"); got != want {
		t.Error("file is not the original with one line changed")
	}
	if !strings.Contains(out, "replaced 1 match") || !strings.Contains(out, " 150  line 150: changed") || !strings.Contains(out, " 147  line 147") || strings.Contains(out, "line 146:") {
		t.Errorf("result = %q", out)
	}
	if info, _ := r.Stat("long.txt"); info.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v, want 0640", info.Mode().Perm())
	}
	if entries, _ := os.ReadDir(r.Name()); len(entries) != 5 { // no temp file left
		t.Errorf("entries = %v", entries)
	}
}

func TestEditMatches(t *testing.T) {
	r := setup(t)
	os.WriteFile(filepath.Join(r.Name(), "c.txt"), []byte("a = 1\nb = 1\nc = 2\n"), 0o644)

	if _, err := call(t, r, "edit_file", editArgs(t, "c.txt", "= 1", "= 3", false)); err == nil || !strings.Contains(err.Error(), "occurs 2 times") {
		t.Errorf("two matches: %v", err)
	}
	if got := readRoot(t, r, "c.txt"); got != "a = 1\nb = 1\nc = 2\n" {
		t.Errorf("changed on a refused edit: %q", got)
	}
	out, err := call(t, r, "edit_file", editArgs(t, "c.txt", "= 1", "= 3", true))
	if err != nil || !strings.Contains(out, "replaced 2 matches") {
		t.Errorf("replace_all: %q %v", out, err)
	}
	if got := readRoot(t, r, "c.txt"); got != "a = 3\nb = 3\nc = 2\n" {
		t.Errorf("replace_all: %q", got)
	}
}

func TestEditNotFound(t *testing.T) {
	r := setup(t)
	os.WriteFile(filepath.Join(r.Name(), "c.html"), []byte("<html>\n<body>\n<h1>Relay Viewer</h1>\n<p>hi</p>\n</body>\n</html>\n"), 0o644)
	_, err := call(t, r, "edit_file", editArgs(t, "c.html", "<h1>Relay viewer</h1>", "<h1>X</h1>", false))
	if err == nil || !strings.Contains(err.Error(), "not found") || !strings.Contains(err.Error(), "   3  <h1>Relay Viewer</h1>") {
		t.Errorf("err = %v", err)
	}
}

// A model that drops the indentation of old still matches one place; the
// new text gets the file's indentation.
func TestEditWhitespaceRetry(t *testing.T) {
	r := setup(t)
	src := "func f() {\n\tif x {\n\t\treturn 1\n\t}\n\treturn 2\n}\n"
	os.WriteFile(filepath.Join(r.Name(), "f.go"), []byte(src), 0o644)

	out, err := call(t, r, "edit_file", editArgs(t, "f.go", "if x {\n    return 1\n}", "if x {\n    return 10\n}", false))
	if err != nil || !strings.Contains(out, "ignoring whitespace") {
		t.Fatalf("%q %v", out, err)
	}
	// The file's indentation of the first matched line replaces old's (none
	// here) on every line of new; deeper lines keep the model's own spaces.
	want := "func f() {\n\tif x {\n\t    return 10\n\t}\n\treturn 2\n}\n"
	if got := readRoot(t, r, "f.go"); got != want {
		t.Errorf("got %q", got)
	}

	// Ignoring whitespace must still match only once.
	os.WriteFile(filepath.Join(r.Name(), "g.txt"), []byte("  x = 1\nx = 1\n"), 0o644)
	if _, err := call(t, r, "edit_file", editArgs(t, "g.txt", " x = 1 ", "x = 2", false)); err == nil || !strings.Contains(err.Error(), "matches 2 places") {
		t.Errorf("ambiguous loose match: %v", err)
	}
}

func TestEditWhitespaceIndent(t *testing.T) {
	r := setup(t)
	os.WriteFile(filepath.Join(r.Name(), "i.html"), []byte("<body>\n    <p>one</p>\n    <p>two</p>\n</body>\n"), 0o644)
	if _, err := call(t, r, "edit_file", editArgs(t, "i.html", "<p>two</p>", "<p>two</p>\n<p>three</p>", false)); err != nil {
		t.Fatal(err)
	}
	// "<p>two</p>" matched exactly (it is a substring), so new goes in as written.
	if got := readRoot(t, r, "i.html"); got != "<body>\n    <p>one</p>\n    <p>two</p>\n<p>three</p>\n</body>\n" {
		t.Errorf("got %q", got)
	}
	os.WriteFile(filepath.Join(r.Name(), "j.html"), []byte("<body>\n    <p>one</p>\n    <p>two</p>\n</body>\n"), 0o644)
	if _, err := call(t, r, "edit_file", editArgs(t, "j.html", "<p>one</p>\n<p>two</p>", "<p>one</p>\n<p>2</p>", false)); err != nil {
		t.Fatal(err)
	}
	if got := readRoot(t, r, "j.html"); got != "<body>\n    <p>one</p>\n    <p>2</p>\n</body>\n" {
		t.Errorf("re-indent: got %q", got)
	}
}

func TestEditCRLF(t *testing.T) {
	r := setup(t)
	os.WriteFile(filepath.Join(r.Name(), "w.txt"), []byte("one\r\ntwo\r\nthree\r\n"), 0o644)
	if _, err := call(t, r, "edit_file", editArgs(t, "w.txt", "one\ntwo", "one\n2", false)); err != nil {
		t.Fatal(err)
	}
	if got := readRoot(t, r, "w.txt"); got != "one\r\n2\r\nthree\r\n" {
		t.Errorf("got %q", got)
	}
}

func TestEditDeleteLines(t *testing.T) {
	r := setup(t)
	os.WriteFile(filepath.Join(r.Name(), "d.txt"), []byte("a\n  b\nc\n"), 0o644)
	if _, err := call(t, r, "edit_file", editArgs(t, "d.txt", "b", "", false)); err != nil {
		t.Fatal(err)
	}
	if got := readRoot(t, r, "d.txt"); got != "a\n  \nc\n" {
		t.Errorf("exact delete: %q", got)
	}
	os.WriteFile(filepath.Join(r.Name(), "e.txt"), []byte("a\n  b\nc\n"), 0o644)
	if _, err := call(t, r, "edit_file", editArgs(t, "e.txt", "b \n", "", false)); err != nil {
		t.Fatal(err)
	}
	if got := readRoot(t, r, "e.txt"); got != "a\nc\n" {
		t.Errorf("loose delete: %q", got)
	}
}

func TestEditRefusals(t *testing.T) {
	r := setup(t)
	os.Symlink("a.txt", filepath.Join(r.Name(), "link"))
	cases := []struct{ args, want string }{
		{editArgs(t, "missing.txt", "x", "y", false), "does not exist"},
		{editArgs(t, ".git/config", "hello", "bye", false), ".git"},
		{editArgs(t, "sub", "x", "y", false), "not a regular file"},
		{editArgs(t, "link", "hello", "bye", false), "not a regular file"},
		{editArgs(t, "bin", "ELF", "x", false), "not a text file"},
		{editArgs(t, "a.txt", "", "x", false), "old is empty"},
		{editArgs(t, "a.txt", "hello", "hello", false), "the same"},
		{editArgs(t, "", "hello", "x", false), "path is required"},
		{editArgs(t, "../a.txt", "hello", "x", false), "outside"},
	}
	for _, c := range cases {
		if _, err := call(t, r, "edit_file", c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", c.args, err, c.want)
		}
	}
	if got := readRoot(t, r, "a.txt"); got != "hello\nworld\n" {
		t.Errorf("a.txt changed: %q", got)
	}
	if got := readRoot(t, r, ".git/config"); got != "hello from git\n" {
		t.Errorf(".git/config changed: %q", got)
	}
}

func TestEditConfirm(t *testing.T) {
	r := setup(t)
	confirm := All()["edit_file"].Confirm
	q := confirm(r, json.RawMessage(editArgs(t, "a.txt", "world", "there\nfriend", false)))
	want := "edit a.txt: -1 +2 lines\n- world\n+ there\n+ friend\napply this edit?"
	if q != want {
		t.Errorf("question = %q, want %q", q, want)
	}
	// A call that will fail asks nothing; Run reports the error.
	if q := confirm(r, json.RawMessage(editArgs(t, "a.txt", "nope", "x", false))); q != "" {
		t.Errorf("failing edit asked %q", q)
	}

	var b strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "x%d\n", i)
	}
	os.WriteFile(filepath.Join(r.Name(), "big.txt"), []byte(b.String()), 0o644)
	q = confirm(r, json.RawMessage(editArgs(t, "big.txt", strings.TrimSuffix(b.String(), "\n"), "y", false)))
	if !strings.HasPrefix(q, "edit big.txt: -30 +1 lines\n") || !strings.Contains(q, "... 11 more lines\napply this edit?") || strings.Count(q, "\n- ") != 20 {
		t.Errorf("long diff = %q", q)
	}
}

func TestEditNotes(t *testing.T) {
	r := setup(t)
	ctx, notes := WithNotes(context.Background())
	if _, err := All()["edit_file"].Run(ctx, r, json.RawMessage(editArgs(t, "a.txt", "world", "there", false))); err != nil {
		t.Fatal(err)
	}
	if notes["matches"] != "1" || notes["sha256_before"] != sha("hello\nworld\n") || notes["sha256_after"] != sha("hello\nthere\n") {
		t.Errorf("notes = %v", notes)
	}
}

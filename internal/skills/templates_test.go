package skills

import (
	"bufio"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/ahplummer/gostafson/internal/config"
)

// repo is the repository root, from this package's directory.
const repo = "../.."

// TestTemplatesLoad checks that every template in skills/ parses and fills
// in with its defaults plus placeholder values.
func TestTemplatesLoad(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(repo, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		var m manifest
		toml.DecodeFile(filepath.Join(repo, "skills", name, "skill.toml"), &m)
		vars := map[string]string{}
		for v, decl := range m.Vars {
			if decl.Default == "" {
				vars[v] = "placeholder"
			}
		}
		s, err := Load(filepath.Join(repo, "skills"), t.TempDir(), map[string]*config.Skill{name: {Vars: vars}})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if sk, _ := s.Get(name); sk.Err != nil {
			t.Errorf("%s: %v", name, sk.Err)
		}
		s.Close()
	}
}

// TestTemplatesHaveNoPrivateValues fails when a file in skills/ contains a
// value from the owner's gitignored files: host names and addresses, user
// names from home paths, skill variable values, private rules (PRD D39,
// NFR-8). It checks only what exists on this machine, so it passes on a
// fresh clone.
func TestTemplatesHaveNoPrivateValues(t *testing.T) {
	values, words := privateValues(t)
	if len(values)+len(words) == 0 {
		t.Skip("no gitignored config files here")
	}
	// The owner's machine: their account and full name are private too.
	if u, err := user.Current(); err == nil {
		for _, w := range append([]string{u.Username}, strings.Fields(u.Name)...) {
			if len(w) >= 3 && !slices.Contains(words, w) {
				words = append(words, w)
			}
		}
	}
	var wordRes []*regexp.Regexp
	for _, w := range words {
		wordRes = append(wordRes, regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(w)+`\b`))
	}
	filepath.WalkDir(filepath.Join(repo, "skills"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		text := strings.ToLower(string(b))
		rel, _ := filepath.Rel(repo, p)
		for _, v := range values {
			if strings.Contains(text, strings.ToLower(v)) {
				t.Errorf("%s contains a value from a gitignored file (%d chars, starts %q)", rel, len(v), v[:min(3, len(v))])
			}
		}
		for i, re := range wordRes {
			if re.Match(b) {
				t.Errorf("%s contains the name %q (from a home path or this account)", rel, words[i])
			}
		}
		return nil
	})
}

// privateValues collects the strings to look for: values (substrings) and
// words (whole words, e.g. a user name).
func privateValues(t *testing.T) (values, words []string) {
	seenWord := map[string]bool{}
	addValue := func(v string) {
		if v = strings.TrimSpace(v); len(v) >= 4 {
			values = append(values, v)
		}
	}
	addPath := func(p string) {
		addValue(p)
		parts := strings.Split(filepath.ToSlash(p), "/")
		for i := 0; i+1 < len(parts); i++ {
			if parts[i] == "Users" || parts[i] == "home" {
				if u := parts[i+1]; len(u) >= 3 && u != "Shared" && u != "agent" && !seenWord[u] {
					seenWord[u] = true
					words = append(words, u)
				}
			}
		}
	}
	addHost := func(h string) {
		if u, err := url.Parse(h); err == nil && u.Hostname() != "" {
			h = u.Hostname()
		} else if hh, _, err := net.SplitHostPort(h); err == nil {
			h = hh
		}
		if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() || h == "localhost" {
			return
		}
		addValue(h)
	}

	for _, f := range []string{"config.toml", "config.local.toml", "config.host.toml"} {
		var c map[string]any
		if _, err := toml.DecodeFile(filepath.Join(repo, f), &c); err != nil {
			if !os.IsNotExist(err) {
				t.Logf("%s: %v", f, err)
			}
			continue
		}
		walk(c, "", func(key string, v any) {
			s := fmt.Sprint(v)
			switch {
			case strings.HasPrefix(key, "skills.") && strings.Contains(key, ".vars."):
				addValue(s)
			case strings.HasSuffix(key, ".root") || strings.HasSuffix(key, "_dir") || strings.HasSuffix(key, ".dir") ||
				strings.HasSuffix(key, ".path") || strings.HasSuffix(key, "_file") || strings.HasSuffix(key, ".socket"):
				addPath(s)
			case key == "web.listen" || strings.HasSuffix(key, ".base_url"):
				addHost(s)
			case strings.HasPrefix(key, "telegram.allowed_users") || strings.HasPrefix(key, "whitenoise.allowed_senders") ||
				key == "whitenoise.account_id_hex":
				addValue(s)
			}
		})
	}

	if f, err := os.Open(filepath.Join(repo, "Makefile.local")); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), "=")
			if !ok || strings.HasPrefix(strings.TrimSpace(k), "#") {
				continue
			}
			switch strings.TrimSpace(k) {
			case "DEPLOY_HOST", "REMOTE_URL":
				addHost(strings.TrimSpace(v))
			}
		}
		f.Close()
	}

	locals, _ := filepath.Glob(filepath.Join(repo, "skills.local", "*", "local.md"))
	for _, p := range locals {
		b, _ := os.ReadFile(p)
		for _, line := range strings.Split(string(b), "\n") {
			if line = strings.TrimSpace(strings.TrimLeft(line, "-*# ")); len(line) >= 24 {
				values = append(values, line)
			}
		}
	}
	return values, words
}

// walk calls fn for each leaf of a decoded TOML document with its dotted
// key; array elements share their array's key.
func walk(v any, key string, fn func(string, any)) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			walk(child, strings.TrimPrefix(key+"."+k, "."), fn)
		}
	case []map[string]any:
		for _, child := range x {
			walk(child, key, fn)
		}
	case []any:
		for _, child := range x {
			walk(child, key, fn)
		}
	default:
		fn(key, v)
	}
}

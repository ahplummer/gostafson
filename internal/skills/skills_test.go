package skills

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ahplummer/gostafson/internal/config"
)

func writeSkill(t *testing.T, dir, name, skillMD, skillTOML string, files map[string]string) {
	t.Helper()
	d := filepath.Join(dir, name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "SKILL.md"), []byte(skillMD), 0o644)
	if skillTOML != "" {
		os.WriteFile(filepath.Join(d, "skill.toml"), []byte(skillTOML), 0o644)
	}
	for n, body := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(d, n)), 0o755)
		os.WriteFile(filepath.Join(d, n), []byte(body), 0o644)
	}
}

const sample = `---
name: notes
description: Write notes into {{folder}}.
---

# Notes

Save to {{folder}}/{{ prefix }}-today.md.
`

const sampleTOML = `
[vars.folder]
description = "where notes go"
[vars.prefix]
description = "file name prefix"
default = "note"
`

func TestFillAndDefaults(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "notes", sample, sampleTOML, map[string]string{"tmpl.md": "in {{folder}}"})
	s, err := Load(dir, t.TempDir(), map[string]*config.Skill{"notes": {Vars: map[string]string{"folder": "journal"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sk, _ := s.Get("notes")
	if sk.Err != nil {
		t.Fatal(sk.Err)
	}
	if sk.Description != "Write notes into journal." {
		t.Errorf("description = %q", sk.Description)
	}
	if !strings.Contains(sk.Body, "journal/note-today.md") || strings.Contains(sk.Body, "{{") {
		t.Errorf("body not filled: %q", sk.Body)
	}
	if got, err := sk.ReadFile("tmpl.md"); err != nil || got != "in journal" {
		t.Errorf("ReadFile = %q, %v", got, err)
	}
}

func TestUnsetVariableRefuses(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "notes", sample, sampleTOML, nil)
	s, err := Load(dir, t.TempDir(), map[string]*config.Skill{"notes": {}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sk, _ := s.Get("notes")
	if sk.Err == nil || !strings.Contains(sk.Err.Error(), "folder") || strings.Contains(sk.Err.Error(), "prefix") {
		t.Fatalf("Err = %v, want one naming folder only", sk.Err)
	}
	p := &config.Profile{Name: "default", BaseURL: "http://localhost:11434/v1"}
	if len(s.For(p)) != 0 {
		t.Error("a skill with an unset variable was offered to the model")
	}
}

func TestConfigErrors(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "notes", sample, sampleTOML, nil)
	writeSkill(t, dir, "misnamed", strings.Replace(sample, "name: notes", "name: other", 1), sampleTOML, nil)
	for name, cfg := range map[string]map[string]*config.Skill{
		"undeclared var": {"notes": {Vars: map[string]string{"folder": "x", "colour": "red"}}},
		"no template":    {"missing": {}},
		"name mismatch":  {"misnamed": {Vars: map[string]string{"folder": "x"}}},
	} {
		if _, err := Load(dir, t.TempDir(), cfg); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

func TestUndeclaredReferenceInTemplate(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "notes", strings.Replace(sample, "{{folder}}/", "{{folder}}/{{typo}}/", 1), sampleTOML, nil)
	s, err := Load(dir, t.TempDir(), map[string]*config.Skill{"notes": {Vars: map[string]string{"folder": "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if sk, _ := s.Get("notes"); sk.Err == nil || !strings.Contains(sk.Err.Error(), "typo") {
		t.Errorf("Err = %v, want one naming typo", sk.Err)
	}
}

func TestLocalRulesAppended(t *testing.T) {
	dir, local := t.TempDir(), t.TempDir()
	writeSkill(t, dir, "notes", sample, sampleTOML, nil)
	os.MkdirAll(filepath.Join(local, "notes"), 0o755)
	os.WriteFile(filepath.Join(local, "notes", "local.md"), []byte("never touch archive/\n"), 0o644)
	s, err := Load(dir, local, map[string]*config.Skill{"notes": {Vars: map[string]string{"folder": "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sk, _ := s.Get("notes")
	if !strings.HasSuffix(sk.Body, "## Local rules\n\nnever touch archive/\n") {
		t.Errorf("body = %q", sk.Body)
	}
}

func TestAllowed(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "a", strings.Replace(sample, "name: notes", "name: a", 1), sampleTOML, nil)
	writeSkill(t, dir, "b", strings.Replace(sample, "name: notes", "name: b", 1), sampleTOML, nil)
	writeSkill(t, dir, "c", strings.Replace(sample, "name: notes", "name: c", 1), sampleTOML, nil)
	vars := map[string]string{"folder": "x"}
	s, err := Load(dir, t.TempDir(), map[string]*config.Skill{
		"a": {Vars: vars},                             // every local profile
		"b": {Vars: vars, Profiles: []string{"code"}}, // one profile
		"c": {Vars: vars, Cloud: true},                // cloud too
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	local := &config.Profile{Name: "default", BaseURL: "http://localhost:11434/v1"}
	code := &config.Profile{Name: "code", BaseURL: "http://127.0.0.1:11434/v1"}
	cloud := &config.Profile{Name: "sonnet", BaseURL: "https://openrouter.ai/api/v1"}
	names := func(p *config.Profile) string {
		var n []string
		for _, sk := range s.For(p) {
			n = append(n, sk.Name)
		}
		return strings.Join(n, " ")
	}
	for p, want := range map[*config.Profile]string{local: "a c", code: "a b c", cloud: "c"} {
		if got := names(p); got != want {
			t.Errorf("@%s gets %q, want %q", p.Name, got, want)
		}
	}
	if !strings.Contains(Prompt(s.For(cloud)), "- c: Write notes into x.") || Prompt(nil) != "" {
		t.Errorf("prompt = %q", Prompt(s.For(cloud)))
	}
}

func TestReadFileStaysInSkill(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "notes", sample, sampleTOML, nil)
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("outside"), 0o644)
	os.Symlink(filepath.Join(dir, "secret.txt"), filepath.Join(dir, "notes", "link.txt"))
	s, err := Load(dir, t.TempDir(), map[string]*config.Skill{"notes": {Vars: map[string]string{"folder": "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sk, _ := s.Get("notes")
	for _, name := range []string{"../secret.txt", "link.txt", "/etc/hosts", "../../secret.txt"} {
		if out, err := sk.ReadFile(name); err == nil {
			t.Errorf("ReadFile(%q) = %q, want an error", name, out)
		}
	}
}

func TestTools(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "notes", sample, sampleTOML, map[string]string{"tmpl.md": "in {{folder}}"})
	s, err := Load(dir, t.TempDir(), map[string]*config.Skill{"notes": {Vars: map[string]string{"folder": "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if Tools(nil) != nil {
		t.Error("tools offered with no skills")
	}
	local := &config.Profile{Name: "default", BaseURL: "http://localhost:11434/v1"}
	tl := Tools(s.For(local))
	call := func(name string, args any) (string, error) {
		raw, _ := json.Marshal(args)
		return tl[name].Run(context.Background(), nil, raw)
	}
	if out, err := call("skill_load", map[string]string{"name": "notes"}); err != nil || !strings.Contains(out, "x/note-today.md") || !strings.Contains(out, "tmpl.md") {
		t.Errorf("skill_load = %q, %v", out, err)
	}
	if out, err := call("skill_read", map[string]string{"name": "notes", "file": "tmpl.md"}); err != nil || out != "in x" {
		t.Errorf("skill_read = %q, %v", out, err)
	}
	if _, err := call("skill_load", map[string]string{"name": "other"}); err == nil {
		t.Error("skill_load loaded a skill the profile doesn't have")
	}
}

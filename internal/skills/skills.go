// Package skills loads skill templates in the Agent Skills format (SKILL.md
// plus supporting files), fills in the owner's {{variables}} from config and
// appends their private local.md (PRD D39, FR-21). A skill is text: what a
// turn may do still comes from the profile's tools and the guard.
package skills

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/ahplummer/gostafson/internal/config"
)

// Skill is one enabled skill, filled in.
type Skill struct {
	Name        string
	Description string
	Body        string // SKILL.md after the frontmatter, filled in, with local rules appended
	// Err is set when the skill can't be used, e.g. a variable is unset. The
	// skill is left out of prompts, and /skill reports Err.
	Err error

	cfg  *config.Skill
	vars map[string]string
	root *os.Root // the skill's folder, for supporting files
}

// Var is one variable a template declares in skill.toml.
type Var struct {
	Description string `toml:"description"`
	Default     string `toml:"default"`
}

type manifest struct {
	Vars map[string]Var `toml:"vars"`
}

// Set is the skills enabled in config.
type Set struct {
	byName map[string]*Skill
}

var varRef = regexp.MustCompile(`\{\{\s*([a-z0-9_]+)\s*\}\}`)

// Load reads each skill with a [skills.<name>] section from dir, its local
// rules from localDir, and fills in the variables. A missing template or a
// value for an undeclared variable is a config error; a variable without a
// value is reported on the skill (Err), so the rest still work.
func Load(dir, localDir string, cfg map[string]*config.Skill) (*Set, error) {
	s := &Set{byName: map[string]*Skill{}}
	var errs []error
	for name, sc := range cfg {
		if sc == nil {
			sc = &config.Skill{}
		}
		sk, err := load(filepath.Join(dir, name), filepath.Join(localDir, name, "local.md"), name, sc)
		if err != nil {
			errs = append(errs, fmt.Errorf("skill %s: %w", name, err))
			continue
		}
		s.byName[name] = sk
	}
	if err := errors.Join(errs...); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func load(dir, localFile, name string, sc *config.Skill) (*Skill, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return nil, err
	}
	front, body, err := splitFrontmatter(string(raw))
	if err != nil {
		return nil, err
	}
	if front["name"] != name {
		return nil, fmt.Errorf("SKILL.md name is %q; the folder and config call it %q", front["name"], name)
	}
	if front["description"] == "" {
		return nil, errors.New("SKILL.md has no description")
	}

	var m manifest
	if _, err := toml.DecodeFile(filepath.Join(dir, "skill.toml"), &m); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("skill.toml: %w", err)
	}
	vars := map[string]string{}
	var unset []string
	for v, decl := range m.Vars {
		if val, ok := sc.Vars[v]; ok {
			vars[v] = val
		} else if decl.Default != "" {
			vars[v] = decl.Default
		} else {
			unset = append(unset, fmt.Sprintf("%s (%s)", v, decl.Description))
		}
	}
	for v := range sc.Vars {
		if _, ok := m.Vars[v]; !ok {
			return nil, fmt.Errorf("vars.%s: the template doesn't declare it in skill.toml", v)
		}
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	sk := &Skill{Name: name, cfg: sc, vars: vars, root: root}
	if len(unset) > 0 {
		sort.Strings(unset)
		sk.Err = fmt.Errorf("%s needs a value for: %s; set [skills.%s] vars in config", name, strings.Join(unset, ", "), name)
	}
	if sk.Description, err = fill(front["description"], vars); err == nil {
		sk.Body, err = fill(body, vars)
	}
	if err != nil && sk.Err == nil {
		sk.Err = fmt.Errorf("%s: %w", name, err)
	}

	local, err := os.ReadFile(localFile)
	switch {
	case err == nil && strings.TrimSpace(string(local)) != "":
		sk.Body = strings.TrimRight(sk.Body, "\n") + "\n\n## Local rules\n\n" + strings.TrimSpace(string(local)) + "\n"
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		root.Close()
		return nil, err
	}
	return sk, nil
}

// splitFrontmatter parses the "---" block of name: and description: lines.
func splitFrontmatter(s string) (map[string]string, string, error) {
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		return nil, "", errors.New("SKILL.md must start with --- frontmatter")
	}
	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return nil, "", errors.New("SKILL.md frontmatter has no closing ---")
	}
	front := map[string]string{}
	for _, line := range strings.Split(head, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok {
			front[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return front, strings.TrimLeft(body, "\n"), nil
}

// fill replaces {{var}} with its value; a reference to an undeclared
// variable is an error, so a typo doesn't reach the model.
func fill(s string, vars map[string]string) (string, error) {
	var missing []string
	out := varRef.ReplaceAllStringFunc(s, func(ref string) string {
		name := varRef.FindStringSubmatch(ref)[1]
		v, ok := vars[name]
		if !ok {
			missing = append(missing, name)
			return ref
		}
		return v
	})
	if len(missing) > 0 {
		return out, fmt.Errorf("uses {{%s}}, which skill.toml doesn't declare or has no value", strings.Join(missing, "}}, {{"))
	}
	return out, nil
}

// Close releases the skills' folders.
func (s *Set) Close() {
	for _, sk := range s.byName {
		sk.root.Close()
	}
}

// Get returns a skill by name.
func (s *Set) Get(name string) (*Skill, bool) {
	sk, ok := s.byName[name]
	return sk, ok
}

// Names returns every enabled skill's name, sorted.
func (s *Set) Names() []string {
	names := make([]string, 0, len(s.byName))
	for n := range s.byName {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Allowed reports whether a profile may use the skill: listed in its
// profiles (or none listed), and local unless the skill has cloud = true.
func (sk *Skill) Allowed(p *config.Profile) bool {
	if p.Remote() && !sk.cfg.Cloud {
		return false
	}
	if len(sk.cfg.Profiles) == 0 {
		return true
	}
	for _, name := range sk.cfg.Profiles {
		if name == p.Name {
			return true
		}
	}
	return false
}

// For returns the usable skills a profile may load, sorted by name.
func (s *Set) For(p *config.Profile) []*Skill {
	var out []*Skill
	for _, n := range s.Names() {
		if sk := s.byName[n]; sk.Err == nil && sk.Allowed(p) {
			out = append(out, sk)
		}
	}
	return out
}

// Prompt is the system prompt section that lists the skills: names and
// descriptions only; bodies load on demand to keep the prompt small.
func Prompt(list []*Skill) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Skills\nWhen a request matches a skill below, call skill_load with its name first and follow what it says.\n")
	for _, sk := range list {
		fmt.Fprintf(&b, "- %s: %s\n", sk.Name, sk.Description)
	}
	return strings.TrimRight(b.String(), "\n")
}

// Loaded is the system prompt section for a skill loaded with /skill.
func (sk *Skill) Loaded() string {
	return "## Skill: " + sk.Name + "\nFollow this skill for the request.\n\n" + strings.TrimSpace(sk.Body)
}

// ReadFile reads a supporting file of the skill, filled in. It goes through
// the skill folder's os.Root, so it can't leave the folder.
func (sk *Skill) ReadFile(name string) (string, error) {
	name = filepath.Clean(strings.TrimPrefix(name, "./"))
	if name == "SKILL.md" {
		return sk.Body, nil
	}
	b, err := sk.root.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("%s has no file %q (files: %s)", sk.Name, name, strings.Join(sk.Files(), ", "))
	}
	out, err := fill(string(b), sk.vars)
	if err != nil {
		return "", err
	}
	return out, nil
}

// Files lists the skill's supporting files (not SKILL.md or skill.toml).
func (sk *Skill) Files() []string {
	var files []string
	fs.WalkDir(sk.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != "." && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if p != "SKILL.md" && p != "skill.toml" && !strings.HasPrefix(d.Name(), ".") {
			files = append(files, p)
		}
		return nil
	})
	return files
}

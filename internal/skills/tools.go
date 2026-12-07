package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/ahplummer/gostafson/internal/client"
	"github.com/ahplummer/gostafson/internal/tools"
)

// Tools returns skill_load and skill_read over the given skills (the ones the
// turn's profile may use), or nil when there are none. They only read the
// skills' own text; they go through the guard's checks and audit like any tool.
func Tools(list []*Skill) map[string]tools.Tool {
	if len(list) == 0 {
		return nil
	}
	by := map[string]*Skill{}
	var names []string
	for _, sk := range list {
		by[sk.Name] = sk
		names = append(names, sk.Name)
	}
	enum, _ := json.Marshal(names)
	get := func(name string) (*Skill, error) {
		sk, ok := by[strings.TrimSpace(name)]
		if !ok {
			return nil, fmt.Errorf("no skill %q (available: %s)", name, strings.Join(names, ", "))
		}
		return sk, nil
	}
	return map[string]tools.Tool{
		"skill_load": {Def: def("skill_load",
			"Load a skill's instructions. Call it before doing a task one of the listed skills covers.",
			`{"type":"object","properties":{"name":{"type":"string","enum":`+string(enum)+`}},"required":["name"]}`),
			Run: func(_ context.Context, _ *os.Root, raw json.RawMessage) (string, error) {
				var a struct{ Name string }
				json.Unmarshal(raw, &a)
				sk, err := get(a.Name)
				if err != nil {
					return "", err
				}
				out := strings.TrimSpace(sk.Body)
				if files := sk.Files(); len(files) > 0 {
					out += "\n\n(supporting files, read with skill_read: " + strings.Join(files, ", ") + ")"
				}
				return cut(out), nil
			}},
		"skill_read": {Def: def("skill_read",
			"Read a supporting file of a skill (a template, a style guide) that its instructions mention.",
			`{"type":"object","properties":{"name":{"type":"string","enum":`+string(enum)+`},"file":{"type":"string","description":"File name as the skill gives it, e.g. template.html."}},"required":["name","file"]}`),
			Run: func(_ context.Context, _ *os.Root, raw json.RawMessage) (string, error) {
				var a struct{ Name, File string }
				json.Unmarshal(raw, &a)
				sk, err := get(a.Name)
				if err != nil {
					return "", err
				}
				out, err := sk.ReadFile(a.File)
				if err != nil {
					return "", err
				}
				return cut(out), nil
			}},
	}
}

func def(name, desc, schema string) client.Tool {
	return client.Tool{Type: "function", Function: client.ToolFunction{Name: name, Description: desc, Parameters: json.RawMessage(schema)}}
}

func cut(s string) string {
	if len(s) <= tools.MaxOutput {
		return s
	}
	return s[:tools.MaxOutput] + "\n[cut]"
}

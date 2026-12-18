package uicatalog

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every revenue or todos bundle in the agent docs must fit that template, so following any doc fills the same tab.
func TestDocBundlesFitTemplates(t *testing.T) {
	specs := map[string]json.RawMessage{}
	for _, c := range loadContracts(t) {
		specs[c.Bundle] = c.Spec
	}
	found := 0
	for _, path := range []string{"../../docs/connect-your-agent.md", "../../docs/connect-your-agent.ko.md", "../../integrations/hermes/deck-ui/SKILL.md"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, block := range regexp.MustCompile("(?s)```json\n(.*?)```").FindAllStringSubmatch(string(raw), -1) {
			for _, cand := range append([]string{block[1]}, strings.Split(block[1], "\n")...) {
				var b struct {
					Name string
					Data any
				}
				if json.Unmarshal([]byte(cand), &b) != nil || specs[b.Name] == nil || (b.Name != "revenue" && b.Name != "todos") {
					continue
				}
				found++
				if w := warn(specs[b.Name], b.Name, b.Data); len(w) != 0 {
					t.Errorf("%s: the %s bundle does not fit the template: %v", path, b.Name, w)
				}
			}
		}
	}
	if found < 4 {
		t.Fatalf("found %d revenue/todos bundles in the docs, want at least 4", found)
	}
}

// The screen spec examples in the agent docs must pass validation: any JSON object with "version" and "blocks", alone or as the "screen" of a ui.put.
func TestDocSpecsValidate(t *testing.T) {
	for _, path := range []string{"../../docs/agent-ui.md", "../../docs/agent-ui.ko.md", "../../docs/connect-your-agent.md", "../../docs/connect-your-agent.ko.md", "../../integrations/hermes/deck-ui/SKILL.md"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, block := range regexp.MustCompile("(?s)```json\n(.*?)```").FindAllStringSubmatch(string(raw), -1) {
			for _, cand := range append([]string{block[1]}, strings.Split(block[1], "\n")...) {
				var top map[string]json.RawMessage
				if json.Unmarshal([]byte(cand), &top) != nil {
					continue
				}
				spec := json.RawMessage(cand)
				if s, ok := top["screen"]; ok {
					spec = s
					json.Unmarshal(s, &top)
				}
				if top["version"] == nil || top["blocks"] == nil || top["params"] != nil { // params: a composite part, not a screen
					continue
				}
				n++
				if _, err := Validate(spec); err != nil {
					t.Errorf("%s: spec example rejected: %v", path, err)
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: no spec example found", path)
		}
	}
}

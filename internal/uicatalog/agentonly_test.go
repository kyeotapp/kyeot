package uicatalog

import (
	"encoding/json"
	"testing"
)

// A list slot that only lacks its last key draws as an empty list, so its warning is for the agent only.
func TestMissingListKeyIsAgentOnly(t *testing.T) {
	spec := json.RawMessage(`{"version":1,"id":"reading","title":"R","icon":"newspaper","blocks":[
		{"type":"list","items":{"$data":"reading.picks"}},
		{"type":"list","items":{"$data":"reading.box.items"}},
		{"type":"list","items":{"$data":"reading.saved"}},
		{"type":"stat","label":"n","value":{"$data":"reading.count"}},
		{"type":"keyvalue","hideWhenEmpty":true,"items":{"$data":"reading.rules"}}]}`)
	raw := []byte(`{"today":[],"saved":"not a list"}`)
	got := map[string]bool{}
	for _, w := range DataWarnings([]json.RawMessage{spec}, "reading", raw) {
		got[w.Path] = w.AgentOnly
	}
	want := map[string]bool{
		"reading.picks":     true,  // last key missing on a list slot
		"reading.box.items": false, // a middle key is missing
		"reading.saved":     false, // wrong kind
		"reading.count":     false, // not a list slot
		"reading.rules":     true,  // a block that hides when empty
	}
	for p, ao := range want {
		if g, ok := got[p]; !ok || g != ao {
			t.Errorf("%s: agentOnly=%v present=%v, want %v", p, g, ok, ao)
		}
	}
}

// Many missing list keys must not crowd out a warning the person needs (each kind has its own cap).
func TestAgentOnlyDoesNotCrowdOutShown(t *testing.T) {
	blocks := `{"type":"stat","label":"n","value":{"$data":"r.count"}},{"type":"bars","items":{"$data":"r.daily"}}`
	for _, k := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		blocks = `{"type":"list","items":{"$data":"r.` + k + `"}},` + blocks
	}
	spec := json.RawMessage(`{"version":1,"id":"r","title":"R","icon":"newspaper","blocks":[` + blocks + `]}`)
	shown := map[string]bool{}
	agentOnly := 0
	for _, w := range DataWarnings([]json.RawMessage{spec}, "r", []byte(`{"x":1}`)) {
		if w.AgentOnly {
			agentOnly++
		} else {
			shown[w.Path] = true
		}
	}
	if !shown["r.count"] || !shown["r.daily"] {
		t.Fatalf("stat and bars (not a list) stay shown: %v", shown)
	}
	if agentOnly != maxWarnings {
		t.Fatalf("agent-only capped on its own at %d, got %d", maxWarnings, agentOnly)
	}
}

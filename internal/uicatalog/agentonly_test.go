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
		{"type":"stat","label":"n","value":{"$data":"reading.count"}}]}`)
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
	}
	for p, ao := range want {
		if g, ok := got[p]; !ok || g != ao {
			t.Errorf("%s: agentOnly=%v present=%v, want %v", p, g, ok, ao)
		}
	}
}

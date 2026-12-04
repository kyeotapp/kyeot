package uicatalog

import (
	"encoding/json"
	"regexp"
	"testing"
)

// A sentence ending in 다 runs into the next prop name without a period (「남는다 guides」).
func TestDescriptionsEndSentences(t *testing.T) {
	var c struct {
		Components map[string]struct {
			Description string `json:"description"`
		} `json:"components"`
	}
	if err := json.Unmarshal(Raw, &c); err != nil {
		t.Fatal(err)
	}
	run := regexp.MustCompile(`다 [A-Za-z]`)
	for name, comp := range c.Components {
		if m := run.FindString(comp.Description); m != "" {
			t.Errorf("%s: %q lacks a period", name, m)
		}
	}
}

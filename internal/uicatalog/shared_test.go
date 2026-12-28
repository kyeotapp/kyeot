package uicatalog

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
)

// The cases in testdata/shared are solved by the app's tests too (testdata/shared/README.md).
func sharedCases[T any](t *testing.T, file string) []T {
	t.Helper()
	raw, err := os.ReadFile("testdata/shared/" + file)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var out []T
	if err := d.Decode(&out); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	if len(out) == 0 {
		t.Fatalf("%s has no cases", file)
	}
	return out
}

func TestSharedDataPaths(t *testing.T) {
	for _, c := range sharedCases[struct {
		Name, Path string
		Bundle     any
		Found      bool
		Value      any
	}](t, "data_paths.json") {
		got, msg := resolve(c.Bundle, c.Path)
		if found := msg == ""; found != c.Found || !reflect.DeepEqual(got, c.Value) {
			t.Errorf("%s: %s gives %v, found %v, want %v, found %v", c.Name, c.Path, got, found, c.Value, c.Found)
		}
	}
}

func TestSharedCostsBlocks(t *testing.T) {
	types := func(raw []byte) []string {
		out := []string{}
		for _, b := range blocksOf(raw) {
			out = append(out, headOf(b).Type)
		}
		return out
	}
	for _, c := range sharedCases[struct {
		Name          string
		Blocks        []json.RawMessage
		Drawn, Folded []string
		Shows         []struct {
			Drawn int
			Block json.RawMessage
		}
		Picks []struct {
			Drawn, Stored, Agent int
			Label                string
			AgentFromLabel       *int
		}
	}](t, "costs_blocks.json") {
		spec, _ := json.Marshal(map[string]any{"blocks": c.Blocks})
		opened := ExpandCosts(spec, nil)
		if got := types(opened); !slices.Equal(got, c.Drawn) {
			t.Errorf("%s: opens into %v, want %v", c.Name, got, c.Drawn)
			continue
		}
		if got := types(FoldCosts(opened)); !slices.Equal(got, c.Folded) {
			t.Errorf("%s: folds into %v, want %v", c.Name, got, c.Folded)
		}
		for _, s := range c.Shows {
			if got := blocksOf(opened)[s.Drawn]; !sameJSON(got, s.Block) {
				t.Errorf("%s: block %d is %s, want %s", c.Name, s.Drawn, got, s.Block)
			}
		}
		for _, p := range c.Picks {
			if at, _, _ := AgentBlock(spec, nil, p.Drawn, true, ""); at != p.Agent {
				t.Errorf("%s: drawn block %d is %d for the agent, want %d", c.Name, p.Drawn, at, p.Agent)
			}
			want := p.Agent
			if p.AgentFromLabel != nil {
				want = *p.AgentFromLabel
			}
			if at, _, _ := AgentBlock(spec, nil, p.Stored, false, p.Label); at != want {
				t.Errorf("%s: stored block %d %q is %d for the agent, want %d", c.Name, p.Stored, p.Label, at, want)
			}
		}
	}
}

func TestSharedNumbers(t *testing.T) {
	for _, c := range sharedCases[struct {
		Name, Unit, Text string
		Value, Decimals  any
	}](t, "numbers.json") {
		if got := formatValue(c.Value, c.Unit, c.Decimals); got != c.Text {
			t.Errorf("%s: %v is written %q, want %q", c.Name, c.Value, got, c.Text)
		}
	}
}

func TestSharedHiddenBlocks(t *testing.T) {
	for _, c := range sharedCases[struct {
		Name   string
		Blocks []json.RawMessage
		Data   map[string]json.RawMessage
		Hidden []int
	}](t, "hidden_blocks.json") {
		spec, _ := json.Marshal(map[string]any{"version": 1, "id": "gym", "title": "Gym", "icon": "star", "blocks": c.Blocks})
		if _, err := Validate(spec); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
		got := []int{}
		for i, b := range Look(spec, c.Data, nil).Blocks {
			if b.Hidden != "" {
				got = append(got, i)
			}
		}
		if !slices.Equal(got, c.Hidden) {
			t.Errorf("%s: hides %v, want %v", c.Name, got, c.Hidden)
		}
	}
}

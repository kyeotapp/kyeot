package store_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/store"
)

// Default assignment must stay the old 10 kinds. Existing agents' characters must not change even if the pickable list grows.
func TestDefaultAvatarUnchanged(t *testing.T) {
	want := map[string]string{
		"a": "preset:dog", "b": "preset:dog", "c": "preset:frog", "d": "preset:panda", "e": "preset:fox",
		"f": "preset:rabbit", "g": "preset:penguin", "h": "preset:robot", "agent-1": "preset:cat", "agent-2": "preset:penguin",
		"00000000-0000-0000-0000-000000000000": "preset:bear", "Agent A": "preset:robot",
	}
	for id, w := range want {
		if got := store.DefaultAvatar(id); got != w {
			t.Errorf("DefaultAvatar(%q) = %q, want %q", id, got, w)
		}
	}
}

// Moving character names must not overlap the old 10. scripts/check-contract.mjs checks they match the app's iconDrafts.ts.
func TestMotionPresetsDistinct(t *testing.T) {
	for _, k := range store.Presets {
		if slices.Contains(store.MotionPresets, k) {
			t.Errorf("overlaps an old name: %s", k)
		}
	}
}

func TestPickable(t *testing.T) {
	for _, ok := range []string{"owl", "robot", "maltipooG", "puppyG"} {
		if !store.Pickable(ok) {
			t.Errorf("cannot pick %s", ok)
		}
	}
	for _, bad := range []string{"", "dragon", "pinkear", "cat ", "maltipoog", "maltipooRoundG"} {
		if store.Pickable(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}

// New agents get one of the app's nine slime colours, spread by id. dog (white again in the app) is not among them.
func TestNewAgentAvatarSpread(t *testing.T) {
	if len(store.NewAgentPresets) != 9 || slices.Contains(store.NewAgentPresets, "dog") {
		t.Fatalf("NewAgentPresets = %v", store.NewAgentPresets)
	}
	seen := map[string]int{}
	for i := range 900 {
		id := fmt.Sprintf("agent-%d", i)
		got := store.NewAgentAvatar(id)
		if got != store.NewAgentAvatar(id) {
			t.Fatalf("not stable for %s", id)
		}
		name, ok := strings.CutPrefix(got, "preset:")
		if !ok || !slices.Contains(store.NewAgentPresets, name) || !store.Pickable(name) {
			t.Fatalf("NewAgentAvatar(%q) = %q", id, got)
		}
		seen[name]++
	}
	for _, k := range store.NewAgentPresets {
		if seen[k] < 50 {
			t.Errorf("%s picked %d of 900", k, seen[k])
		}
	}
}

func TestCreateAgentUsesNewAgentAvatar(t *testing.T) {
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, _, err := s.CreateAgent(store.Owner, "a")
	if err != nil {
		t.Fatal(err)
	}
	if a.Avatar != store.NewAgentAvatar(a.ID) {
		t.Fatalf("avatar %q, want %q", a.Avatar, store.NewAgentAvatar(a.ID))
	}
}

package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

type pickState struct {
	Pick map[string][]string `json:"pickHidden"`
}

// Hidden pick choices live on the server per agent: a second device is told and reads the same list.
func TestPickHiddenSyncsAcrossClients(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	base := "/api/agents/" + a.Agent.ID + "/ui"
	get := func() map[string][]string {
		var ui pickState
		if s := h.API("GET", base, nil, &ui); s != http.StatusOK {
			t.Fatalf("ui %d", s)
		}
		return ui.Pick
	}
	if p := get(); p == nil || len(p) != 0 {
		t.Fatalf("a new agent has an empty pickHidden object: %v", p)
	}
	phone, pad := h.ConnectClient(), h.ConnectClient()
	if s := h.API("PUT", base+"/pick-hidden", map[string]any{"slot": "pick:apps.list", "hidden": []string{"곁 시험"}}, nil); s != http.StatusNoContent {
		t.Fatalf("put %d", s)
	}
	isUI := func(m protocol.ClientMessage) bool { return m.Type == "ui" && m.AgentID == a.Agent.ID }
	h.WaitFor(phone, "ui on the phone", isUI)
	h.WaitFor(pad, "ui on the pad", isUI)
	if p := get(); !slices.Equal(p["pick:apps.list"], []string{"곁 시험"}) {
		t.Fatalf("hidden after put: %v", p)
	}

	// another slot does not touch the first; an empty list stays as its own slot ("all shown again", not "never hidden")
	h.API("PUT", base+"/pick-hidden", map[string]any{"slot": "apps/0", "hidden": []string{"x"}}, nil)
	h.API("PUT", base+"/pick-hidden", map[string]any{"slot": "apps/0", "hidden": []string{}}, nil)
	if p := get(); len(p) != 2 || !slices.Equal(p["pick:apps.list"], []string{"곁 시험"}) {
		t.Fatalf("one slot changed another: %v", p)
	} else if v, ok := p["apps/0"]; !ok || v == nil || len(v) != 0 {
		t.Fatalf("an emptied slot should stay as []: %v", p)
	}

	for _, body := range []map[string]any{
		{"slot": "", "hidden": []string{"a"}},
		{"slot": "s"},
		{"slot": "s", "hidden": []string{""}},
		{"slot": "s", "hidden": []string{"a", "a"}},
	} {
		if s := h.API("PUT", base+"/pick-hidden", body, nil); s != http.StatusBadRequest {
			t.Fatalf("%v should be 400, got %d", body, s)
		}
	}
	if p := get(); len(p) != 2 {
		t.Fatalf("a rejected put changed the list: %v", p)
	}
	if s := h.API("PUT", "/api/agents/nope/ui/pick-hidden", map[string]any{"slot": "s", "hidden": []string{"a"}}, nil); s != http.StatusNotFound {
		t.Fatalf("someone else's or a missing agent: %d", s)
	}
}

// A device can read an absent slot just before another device saves it.
func TestPickHiddenImportKeepsExistingSlots(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	base := "/api/agents/" + a.Agent.ID + "/ui"
	write := func(method, slot string, keys []string) {
		t.Helper()
		if status := h.API(method, base+"/pick-hidden", map[string]any{"slot": slot, "hidden": keys}, nil); status != http.StatusNoContent {
			t.Fatalf("%s %s: got %d", method, slot, status)
		}
	}

	write("PUT", "current", []string{"latest"})
	write("PUT", "cleared", []string{})
	write("POST", "current", []string{"legacy"})
	write("POST", "cleared", []string{"legacy"})
	write("POST", "new", []string{"first device"})
	write("POST", "new", []string{"second device"})

	var ui pickState
	h.API("GET", base, nil, &ui)
	if !slices.Equal(ui.Pick["current"], []string{"latest"}) ||
		ui.Pick["cleared"] == nil || len(ui.Pick["cleared"]) != 0 ||
		!slices.Equal(ui.Pick["new"], []string{"first device"}) {
		t.Fatalf("import replaced an existing slot: %v", ui.Pick)
	}

	write("PUT", "new", []string{"manual change"})
	h.API("GET", base, nil, &ui)
	if !slices.Equal(ui.Pick["new"], []string{"manual change"}) {
		t.Fatalf("ordinary writes must replace a slot: %v", ui.Pick)
	}
}

func TestPickHiddenKeepsNewestSlots(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	base := "/api/agents/" + a.Agent.ID + "/ui"
	for i := range store.MaxPickSlots + 2 {
		h.API("PUT", base+"/pick-hidden", map[string]any{"slot": fmt.Sprintf("s%d", i), "hidden": []string{"k"}}, nil)
	}
	var ui pickState
	h.API("GET", base, nil, &ui)
	if len(ui.Pick) != store.MaxPickSlots || ui.Pick["s0"] != nil || ui.Pick["s1"] != nil || ui.Pick[fmt.Sprintf("s%d", store.MaxPickSlots+1)] == nil {
		t.Fatalf("the oldest slots should drop first: %d slots", len(ui.Pick))
	}
}

// The limits are inclusive: 300 keys, 200-byte keys and slots pass, one more is refused.
func TestPickHiddenLimits(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	put := func(slot string, keys []string) int {
		return h.API("PUT", "/api/agents/"+a.Agent.ID+"/ui/pick-hidden", map[string]any{"slot": slot, "hidden": keys}, nil)
	}
	keys := func(n, size int) []string {
		out := make([]string, n)
		for i := range out {
			k := fmt.Sprintf("%03d", i)
			out[i] = k + strings.Repeat("k", size-len(k))
		}
		return out
	}
	for _, c := range []struct {
		name string
		slot string
		keys []string
		want int
	}{
		{"300 keys", "s", keys(300, 3), http.StatusNoContent},
		{"301 keys", "s", keys(301, 3), http.StatusBadRequest},
		{"200-byte key", "s", keys(1, 200), http.StatusNoContent},
		{"201-byte key", "s", keys(1, 201), http.StatusBadRequest},
		{"200-byte slot", strings.Repeat("s", 200), []string{"a"}, http.StatusNoContent},
		{"201-byte slot", strings.Repeat("s", 201), []string{"a"}, http.StatusBadRequest},
		{"300 keys of 200 bytes", "s", keys(300, 200), http.StatusNoContent},
	} {
		if got := put(c.slot, c.keys); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

package server_test

import (
	"fmt"
	"net/http"
	"slices"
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

	// another slot does not touch the first; an empty list removes only its own slot
	h.API("PUT", base+"/pick-hidden", map[string]any{"slot": "apps/0", "hidden": []string{"x"}}, nil)
	h.API("PUT", base+"/pick-hidden", map[string]any{"slot": "apps/0", "hidden": []string{}}, nil)
	if p := get(); len(p) != 1 || !slices.Equal(p["pick:apps.list"], []string{"곁 시험"}) {
		t.Fatalf("one slot changed another: %v", p)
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
	if p := get(); len(p) != 1 {
		t.Fatalf("a rejected put changed the list: %v", p)
	}
	if s := h.API("PUT", "/api/agents/nope/ui/pick-hidden", map[string]any{"slot": "s", "hidden": []string{"a"}}, nil); s != http.StatusNotFound {
		t.Fatalf("someone else's or a missing agent: %d", s)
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

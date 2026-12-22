package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

type toggleUI struct {
	Tabs   []string `json:"tabs"`
	Hidden []string `json:"hidden"`
	Locked []string `json:"locked"`
	Pinned []string `json:"pinned"`
}

// Two devices turn screens on one at a time: B's old copy of the list can't undo what A turned on.
func TestToggleKeepsOtherDevicesChoice(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	base := "/api/agents/" + a.Agent.ID + "/ui"
	for _, id := range []string{"x", "y"} {
		spec := strings.Replace(habitsScreen, `"habits"`, `"`+id+`"`, 1)
		if s := h.API("POST", base+"/screens?place=off", json.RawMessage(spec), nil); s != http.StatusOK {
			t.Fatalf("put %s: %d", id, s)
		}
	}
	get := func() toggleUI {
		var u toggleUI
		if s := h.API("GET", base, nil, &u); s != http.StatusOK {
			t.Fatalf("ui %d", s)
		}
		return u
	}
	toggle := func(list, id string, on bool) int {
		return h.API("POST", base+"/"+list, map[string]any{"id": id, "on": on}, nil)
	}
	phoneB := h.ConnectClient()
	isUI := func(m protocol.ClientMessage) bool { return m.Type == "ui" && m.AgentID == a.Agent.ID }

	for _, list := range []string{"locked", "pinned", "hidden"} {
		field := func(u toggleUI) []string {
			return map[string][]string{"locked": u.Locked, "pinned": u.Pinned, "hidden": u.Hidden}[list]
		}
		if s := toggle(list, "x", true); s != http.StatusNoContent { // device A, list was empty
			t.Fatalf("%s x on: %d", list, s)
		}
		h.WaitFor(phoneB, list+" told", isUI)
		if s := toggle(list, "y", true); s != http.StatusNoContent { // device B still holds [], sends only y
			t.Fatalf("%s y on: %d", list, s)
		}
		if got := field(get()); !slices.Equal(got, []string{"x", "y"}) {
			t.Fatalf("%s after B: %v, want x kept", list, got)
		}
		if s := toggle(list, "y", true); s != http.StatusNoContent { // again: no change
			t.Fatalf("%s y on again: %d", list, s)
		}
		if s := toggle(list, "y", false); s != http.StatusNoContent {
			t.Fatalf("%s y off: %d", list, s)
		}
		if s := toggle(list, "y", false); s != http.StatusNoContent { // off what is off
			t.Fatalf("%s y off again: %d", list, s)
		}
		if got := field(get()); !slices.Equal(got, []string{"x"}) {
			t.Fatalf("%s after y off: %v", list, got)
		}
		if s := toggle(list, "nope", true); s != http.StatusBadRequest {
			t.Fatalf("%s on for a missing screen: %d", list, s)
		}
	}

	// hidden can't take a tab screen; the old whole-list PUT still works for old apps
	if s := h.API("PUT", base+"/tabs", map[string]any{"tabs": []string{"y"}}, nil); s != http.StatusNoContent {
		t.Fatalf("tabs: %d", s)
	}
	if s := toggle("hidden", "y", true); s != http.StatusBadRequest {
		t.Fatalf("hide a tab: %d", s)
	}
	if s := h.API("PUT", base+"/locked", map[string]any{"locked": []string{}}, nil); s != http.StatusNoContent {
		t.Fatalf("old put: %d", s)
	}
	if u := get(); len(u.Locked) != 0 {
		t.Fatalf("old put cleared: %v", u.Locked)
	}

	for _, body := range []map[string]any{{"id": "x"}, {"on": true}, {"id": "", "on": true}} {
		if s := h.API("POST", base+"/locked", body, nil); s != http.StatusBadRequest {
			t.Fatalf("bad body %v: %d", body, s)
		}
	}
	if s := h.APIAs("not-a-token", "POST", base+"/locked", map[string]any{"id": "x", "on": true}, nil); s != http.StatusUnauthorized {
		t.Fatalf("without the owner token: %d", s)
	}
}

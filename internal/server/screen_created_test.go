package server_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

// The app reads createdAt from the ui answer: set when a screen is made, the same after an edit.
func TestScreenCreatedAtInUI(t *testing.T) {
	r := newHomeRig(t)
	type row struct {
		ID        string `json:"id"`
		Version   int    `json:"version"`
		CreatedAt int64  `json:"createdAt"`
		UpdatedAt int64  `json:"updatedAt"`
	}
	read := func() row {
		t.Helper()
		var u struct {
			Screens []row `json:"screens"`
		}
		if s := r.h.API("GET", "/api/agents/"+r.id+"/ui", nil, &u); s != http.StatusOK {
			t.Fatalf("ui = %d", s)
		}
		for _, s := range u.Screens {
			if s.ID == r.a {
				return s
			}
		}
		t.Fatalf("no %s in %+v", r.a, u.Screens)
		return row{}
	}
	made := read()
	if made.CreatedAt == 0 || made.CreatedAt != made.UpdatedAt {
		t.Fatalf("new screen: created %d updated %d", made.CreatedAt, made.UpdatedAt)
	}
	time.Sleep(5 * time.Millisecond) // the edit must land on a later millisecond
	spec := map[string]any{"version": 1, "id": r.a, "title": "Edited", "icon": "star", "blocks": []any{map[string]any{"type": "stat", "label": "Today", "value": 2}}}
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/screens", spec, nil); s >= 300 {
		t.Fatalf("edit = %d", s)
	}
	if got := read(); got.Version != 2 || got.CreatedAt != made.CreatedAt || got.UpdatedAt <= made.UpdatedAt {
		t.Fatalf("after edit %+v, made %+v", got, made)
	}
}

// The agent's list keeps a saved screen's createdAt while a draft covers its design; a screen not saved yet has none.
func TestScreenCreatedAtInAgentListWithDrafts(t *testing.T) {
	r := newChatRig(t)
	saved := createdAtOf(t, uiOf(t, r.h, r.id).Screens, "habits")
	if saved == 0 {
		t.Fatal("saved screen has no createdAt")
	}
	task := r.ask(t, true)
	r.put(t, habitsV2, task, "")
	r.put(t, gymV1, task, "")
	agentSays(t, r.conn, protocol.AgentMessage{Type: "ui.list", Task: task})
	m := readServer(t, r.conn)
	for m.Type != "ui.state" {
		m = readServer(t, r.conn)
	}
	var state draftUI
	if err := json.Unmarshal(m.UI, &state); err != nil {
		t.Fatal(err)
	}
	if specOf(state, "habits") != habitsV2 {
		t.Fatalf("the list does not show the draft: %s", specOf(state, "habits"))
	}
	if got := createdAtOf(t, state.Screens, "habits"); got != saved {
		t.Fatalf("drafted screen created %d, want %d", got, saved)
	}
	if got := createdAtOf(t, state.Screens, "gym"); got != 0 {
		t.Fatalf("unsaved screen created %d, want none", got)
	}
}

func createdAtOf(t *testing.T, screens []store.ScreenRow, id string) int64 {
	t.Helper()
	for _, s := range screens {
		if s.ID == id {
			return s.CreatedAt
		}
	}
	t.Fatalf("no screen %s in %+v", id, screens)
	return 0
}

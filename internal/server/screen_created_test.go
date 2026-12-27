package server_test

import (
	"net/http"
	"testing"
	"time"
)

// The app reads createdAt from the ui answer: set when a screen is made, the same after an edit, on screens only.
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

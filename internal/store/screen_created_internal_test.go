package store

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

type createdRig struct {
	t     *testing.T
	s     *Store
	agent string
}

func newCreatedRig(t *testing.T) createdRig {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "deck.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a, _, err := s.CreateAgent(Owner, "A")
	if err != nil {
		t.Fatal(err)
	}
	return createdRig{t, s, a.ID}
}

// putAt saves the screen's next version as if it were written at the given time.
func (r createdRig) putAt(id string, at int64) {
	r.t.Helper()
	v, err := r.s.PutScreen(r.agent, id, json.RawMessage(`{"title":"T"}`))
	if err == nil {
		_, err = r.s.db.Exec(`UPDATE ui_screens SET created_at = ? WHERE agent_id = ? AND screen_id = ? AND version = ?`, at, r.agent, id, v)
	}
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r createdRig) screen(id string) ScreenRow {
	r.t.Helper()
	list, err := r.s.Screens(r.agent)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	r.t.Fatalf("no screen %s in %+v", id, list)
	return ScreenRow{}
}

func TestScreenCreatedAtStaysThroughEdits(t *testing.T) {
	r := newCreatedRig(t)
	r.putAt("money", 1000)
	r.putAt("sleep", 1500)
	r.putAt("money", 2000)
	r.putAt("money", 3000)
	if s := r.screen("money"); s.CreatedAt != 1000 || s.UpdatedAt != 3000 {
		t.Fatalf("money created %d updated %d, want 1000 and 3000", s.CreatedAt, s.UpdatedAt)
	}
	if s := r.screen("sleep"); s.CreatedAt != 1500 {
		t.Fatalf("sleep created %d, want 1500", s.CreatedAt)
	}
}

func TestScreenPutAgainAfterDeletionIsCreatedThen(t *testing.T) {
	r := newCreatedRig(t)
	r.putAt("money", 1000)
	r.putAt("money", 2000)
	if err := r.s.RemoveScreen(r.agent, "money"); err != nil {
		t.Fatal(err)
	}
	r.putAt("money", 5000)
	r.putAt("money", 6000)
	if s := r.screen("money"); s.CreatedAt != 5000 {
		t.Fatalf("created %d, want 5000", s.CreatedAt)
	}
}

// Without the earliest versions the time is unknown: no createdAt, never a later version's time.
func TestScreenCreatedAtUnknownIsLeftOut(t *testing.T) {
	r := newCreatedRig(t)
	r.putAt("money", 1000)
	r.putAt("money", 2000)
	r.putAt("money", 3000)
	if _, err := r.s.db.Exec(`DELETE FROM ui_screens WHERE version = 1`); err != nil {
		t.Fatal(err)
	}
	s := r.screen("money")
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	json.Unmarshal(raw, &keys)
	if _, has := keys["createdAt"]; has || s.UpdatedAt != 3000 {
		t.Fatalf("unknown creation time sent: %s", raw)
	}
}

func TestScreenCreatedAtSurvivesReopening(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deck.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s.CreateAgent(Owner, "A")
	if err != nil {
		t.Fatal(err)
	}
	createdRig{t, s, a.ID}.putAt("money", 1000)
	createdRig{t, s, a.ID}.putAt("money", 2000)
	for range 2 {
		s.Close()
		if s, err = Open(path); err != nil {
			t.Fatal(err)
		}
		if got := (createdRig{t, s, a.ID}).screen("money"); got.CreatedAt != 1000 || got.Version != 2 {
			t.Fatalf("after reopening %+v", got)
		}
	}
	s.Close()
}

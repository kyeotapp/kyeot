package store

import (
	"encoding/json"
	"testing"
)

// Saving a draft is all or nothing: a failing bundle write leaves the screen, the other bundles and the draft as they were.
func TestApplyDraftIsAllOrNothing(t *testing.T) {
	s, _ := openFile(t)
	a, _, err := s.CreateAgent(s.OwnerID(), "A")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutScreen(a.ID, "habits", json.RawMessage(`{"id":"habits","v":1}`)); err != nil {
		t.Fatal(err)
	}
	s.PutData(a.ID, "keep", json.RawMessage(`{"v":1}`), nil)
	s.StartDraft(s.OwnerID(), a.ID, "habits")
	if _, err := s.db.Exec(`CREATE TRIGGER boom BEFORE INSERT ON ui_data WHEN NEW.name = 'zz' BEGIN SELECT RAISE(ABORT, 'boom'); END`); err != nil {
		t.Fatal(err)
	}
	data := map[string]json.RawMessage{"keep": json.RawMessage(`{"v":2}`), "zz": json.RawMessage(`{}`)}
	if err := s.ApplyDraft(a.ID, "habits", json.RawMessage(`{"id":"habits","v":2}`), data); err == nil {
		t.Fatal("the failing write fails the save")
	}
	screens, _ := s.Screens(a.ID)
	have, _ := s.Data(a.ID)
	_, kept, _ := s.DraftOf(a.ID, "habits")
	if len(screens) != 1 || screens[0].Version != 1 || string(have["keep"].Value) != `{"v":1}` || !kept {
		t.Fatalf("nothing of the save lands: %+v %+v draft %v", screens, have, kept)
	}
	s.db.Exec(`DROP TRIGGER boom`)
	if err := s.ApplyDraft(a.ID, "habits", json.RawMessage(`{"id":"habits","v":2}`), data); err != nil {
		t.Fatal(err)
	}
	screens, _ = s.Screens(a.ID)
	have, _ = s.Data(a.ID)
	_, kept, _ = s.DraftOf(a.ID, "habits")
	if screens[0].Version != 2 || string(have["keep"].Value) != `{"v":2}` || kept {
		t.Fatalf("the save lands whole: %+v %+v draft %v", screens, have, kept)
	}
}

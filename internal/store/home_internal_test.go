package store

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// A layout nobody can read must not keep the agent's screens from opening: it reads as never arranged, and can be put again.
func TestUnreadableHomeIsNoHome(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ag, _, err := s.CreateAgent(Owner, "A")
	if err != nil {
		t.Fatal(err)
	}
	id := ag.ID
	want := HomeLayout{Entries: []HomeEntry{{Section: "rooms"}}, Removed: []string{}}
	if err := s.SetHome(id, &want); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE ui_layouts SET home = '{"entries":'`); err != nil {
		t.Fatal(err)
	}
	if l, err := s.Home(id); err != nil || l != nil {
		t.Fatalf("unreadable = %+v %v, want nil", l, err)
	}
	if err := s.SetHome(id, &want); err != nil {
		t.Fatal(err)
	}
	if l, err := s.Home(id); err != nil || l == nil || len(l.Entries) != 1 {
		t.Fatalf("put again = %+v %v", l, err)
	}
}

// Homes saved before sections had a size are still in people's databases: they read as they are, with no size made up.
func TestHomeSavedBeforeSectionSizes(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ag, _, err := s.CreateAgent(Owner, "A")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetHome(ag.ID, &HomeLayout{}); err != nil {
		t.Fatal(err)
	}
	const old = `{"entries":[{"screen":"money","cards":[{"block":"stat:Today","size":"half"}]},{"section":"rooms"},{"section":"latest"}],"removed":["sleep"]}`
	if _, err := s.db.Exec(`UPDATE ui_layouts SET home = ?`, old); err != nil {
		t.Fatal(err)
	}
	l, err := s.Home(ag.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(l); string(got) != old {
		t.Fatalf("read %s, want %s", got, old)
	}
}

package store

import (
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

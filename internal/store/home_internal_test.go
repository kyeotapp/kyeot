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

// A screen that comes into being starts with no place on the home, whatever a deleted one under its id left there.
// Both writes that can make a screen are covered; a new version of a live screen leaves the home alone.
func TestNewScreenForgetsItsOldHome(t *testing.T) {
	spec := json.RawMessage(`{"title":"T"}`)
	for name, save := range map[string]func(s *Store, agentID, id string) error{
		"put":   func(s *Store, agentID, id string) error { _, err := s.PutScreen(agentID, id, spec); return err },
		"draft": func(s *Store, agentID, id string) error { return s.ApplyDraft(agentID, id, spec, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newCreatedRig(t)
			other, _, err := r.s.CreateAgent(Owner, "B")
			if err != nil {
				t.Fatal(err)
			}
			const placed = `{"entries":[{"section":"rooms"},{"screen":"money","cards":[{"block":"stat:Today","size":"half"}]},{"screen":"walk","cards":[{}]}],"removed":["sleep","read"]}`
			for _, id := range []string{r.agent, other.ID} {
				var l HomeLayout
				if err := json.Unmarshal([]byte(placed), &l); err != nil {
					t.Fatal(err)
				}
				for _, screen := range []string{"money", "walk", "sleep", "read"} {
					if _, err := r.s.PutScreen(id, screen, spec); err != nil {
						t.Fatal(err)
					}
				}
				if err := r.s.SetHome(id, &l); err != nil {
					t.Fatal(err)
				}
			}
			expect := func(agentID, want, why string) {
				t.Helper()
				l, err := r.s.Home(agentID)
				if err != nil {
					t.Fatal(err)
				}
				if got, _ := json.Marshal(l); string(got) != want {
					t.Fatalf("%s: %s, want %s", why, got, want)
				}
			}
			saved := func(id string) {
				t.Helper()
				if err := save(r.s, r.agent, id); err != nil {
					t.Fatal(err)
				}
			}
			saved("money")
			saved("sleep")
			expect(r.agent, placed, "a new version of a live screen")
			for _, id := range []string{"money", "sleep"} {
				if err := r.s.RemoveScreen(r.agent, id); err != nil {
					t.Fatal(err)
				}
				saved(id)
			}
			expect(r.agent, `{"entries":[{"section":"rooms"},{"screen":"walk","cards":[{}]}],"removed":["read"]}`, "made again")
			expect(other.ID, placed, "another agent's home")
		})
	}
}

// A screen made for an agent whose home was never arranged does not arrange it.
func TestNewScreenLeavesAnUnarrangedHome(t *testing.T) {
	r := newCreatedRig(t)
	r.putAt("money", 1000)
	if l, err := r.s.Home(r.agent); err != nil || l != nil {
		t.Fatalf("home = %+v %v, want nil", l, err)
	}
}

package store

import (
	"slices"
	"testing"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// markRow writes a mark without the permission check, so a delete is tested apart from what may be written.
func markRow(t *testing.T, s *Store, owner, kind, id string) {
	t.Helper()
	_, err := s.db.Exec(`INSERT INTO read_marks (owner_id, kind, target_id, seen_at) VALUES (?, ?, ?, ?)`, owner, kind, id, now())
	must(t, err)
}

func markedIDs(t *testing.T, s *Store, owner string) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT kind || ':' || target_id FROM read_marks WHERE owner_id = ? ORDER BY 1`, owner)
	must(t, err)
	ids, err := scanStrings(rows)
	must(t, err)
	return ids
}

func wantMarked(t *testing.T, s *Store, what, owner string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := markedIDs(t, s, owner); !slices.Equal(got, want) {
		t.Errorf("%s: marks %v, want %v", what, got, want)
	}
}

type markRig struct {
	s                 *Store
	agent, bob        string
	shared, kept      string // the host's rooms; Bob is in both
	bobAgent, bobRoom string
}

func newMarkRig(t *testing.T) markRig {
	t.Helper()
	s, agent := inboxStore(t)
	r := markRig{s: s, agent: agent}
	var err error
	r.bob, _, err = s.CreateOwner("Bob")
	must(t, err)
	b, _, err := s.CreateAgent(r.bob, "B")
	must(t, err)
	r.bobAgent = b.ID
	room := func(owner, name, agent string) string {
		v, err := s.CreateRoom(owner, name, agent, nil)
		must(t, err)
		return v.ID
	}
	r.shared, r.kept, r.bobRoom = room(Owner, "Shared", agent), room(Owner, "Kept", agent), room(r.bob, "Bob's", b.ID)
	for _, id := range []string{r.shared, r.kept} {
		must(t, s.AddRoomMember(id, r.bob))
		markRow(t, s, Owner, ReadRoom, id)
		markRow(t, s, r.bob, ReadRoom, id)
	}
	must(t, s.AddRoomMember(r.bobRoom, Owner))
	markRow(t, s, Owner, ReadRoom, r.bobRoom)
	markRow(t, s, r.bob, ReadRoom, r.bobRoom)
	return r
}

func TestReadMarksGoWithTheRoom(t *testing.T) {
	r := newMarkRig(t)
	_, err := r.s.DeleteRoom(r.shared)
	must(t, err)
	wantMarked(t, r.s, "host", Owner, "room:"+r.kept, "room:"+r.bobRoom)
	wantMarked(t, r.s, "guest", r.bob, "room:"+r.kept, "room:"+r.bobRoom)
}

func TestReadMarksGoWhenLeavingTheRoom(t *testing.T) {
	r := newMarkRig(t)
	_, err := r.s.RemoveRoomMember(r.shared, r.bob)
	must(t, err)
	wantMarked(t, r.s, "the one who left", r.bob, "room:"+r.kept, "room:"+r.bobRoom)
	wantMarked(t, r.s, "host", Owner, "room:"+r.shared, "room:"+r.kept, "room:"+r.bobRoom)

	_, err = r.s.RevokeOwner(r.bob)
	must(t, err)
	wantMarked(t, r.s, "revoked", r.bob, "room:"+r.bobRoom) // own records stay
	wantMarked(t, r.s, "host after revoke", Owner, "room:"+r.shared, "room:"+r.kept, "room:"+r.bobRoom)
}

func TestReadMarksGoWithTheConversation(t *testing.T) {
	r := newMarkRig(t)
	for _, id := range []string{"gone", "screen", "stays"} {
		answered(t, r.s, r.agent, id, NewTask{Hidden: id == "screen"})
		markRow(t, r.s, Owner, ReadTask, id)
	}
	must(t, r.s.HideTask("gone"))
	must(t, r.s.TieScreenTask(Owner, r.agent, "home", "screen"))
	_, _, err := r.s.DeleteScreenTask(Owner, r.agent, "home")
	must(t, err)
	wantMarked(t, r.s, "host", Owner, "task:stays", "room:"+r.shared, "room:"+r.kept, "room:"+r.bobRoom)
}

func TestReadMarksGoWithTheAgent(t *testing.T) {
	r := newMarkRig(t)
	other, _, err := r.s.CreateAgent(Owner, "Other")
	must(t, err)
	for id, agent := range map[string]string{"gone": r.agent, "stays": other.ID} {
		answered(t, r.s, agent, id, NewTask{})
		markRow(t, r.s, Owner, ReadTask, id)
	}
	must(t, r.s.UnlinkAgent(r.agent))
	m, err := r.s.ReadMarks(Owner)
	must(t, err)
	if len(m.Rooms) != 1 || len(m.Tasks) != 1 || m.Tasks["stays"] == 0 {
		t.Errorf("an unlinked agent's rooms and conversations are shown: %+v", m)
	}
	wantMarked(t, r.s, "unlinked, can come back", Owner, "task:gone", "task:stays", "room:"+r.shared, "room:"+r.kept, "room:"+r.bobRoom)
	_, err = r.s.PurgeRemovedAgent(Owner, r.agent)
	must(t, err)
	wantMarked(t, r.s, "host", Owner, "task:stays", "room:"+r.bobRoom)
	wantMarked(t, r.s, "guest", r.bob, "room:"+r.bobRoom)
}

func TestReadMarksGoWithThePerson(t *testing.T) {
	r := newMarkRig(t)
	_, err := r.s.CreateTask(r.bob, r.bobAgent, "b", NewTask{ID: "b"})
	must(t, err)
	markRow(t, r.s, r.bob, ReadTask, "b")
	_, err = r.s.DeleteOwner(r.bob)
	must(t, err)
	wantMarked(t, r.s, "deleted account", r.bob)
	wantMarked(t, r.s, "host", Owner, "room:"+r.shared, "room:"+r.kept)
}

func TestReadMarksPurge(t *testing.T) {
	r := newMarkRig(t)
	for _, id := range []string{"old", "new"} {
		answered(t, r.s, r.agent, id, NewTask{})
		markRow(t, r.s, Owner, ReadTask, id)
	}
	cut := now() - ReadMarkKeep.Milliseconds()
	_, err := r.s.db.Exec(`UPDATE read_marks SET seen_at = ? WHERE target_id IN ('old', ?)`, cut-60_000, r.shared)
	must(t, err)
	must(t, r.s.PurgeReadMarks(cut))
	wantMarked(t, r.s, "host", Owner, "task:new", "room:"+r.shared, "room:"+r.kept, "room:"+r.bobRoom)

	moved, err := r.s.MarkRead(Owner, []protocol.ReadMark{{Kind: ReadTask, ID: "old", At: cut - 60_000}})
	must(t, err)
	if len(moved) != 0 {
		t.Errorf("a device put a purged mark back: %+v", moved)
	}
}

func TestReadMarksOfAWaitingConversationStay(t *testing.T) {
	r := newMarkRig(t)
	_, err := r.s.CreateTask(Owner, r.agent, "asks", NewTask{ID: "asks"})
	must(t, err)
	_, err = r.s.SetTaskState("asks", protocol.TaskWaiting)
	must(t, err)
	cut := now() - ReadMarkKeep.Milliseconds()
	old := protocol.ReadMark{Kind: ReadTask, ID: "asks", At: cut - 60_000}
	moved, err := r.s.MarkRead(Owner, []protocol.ReadMark{old})
	must(t, err)
	if len(moved) != 1 {
		t.Errorf("a waiting conversation last changed over 30 days ago cannot be marked")
	}
	must(t, r.s.PurgeReadMarks(cut))
	wantMarked(t, r.s, "waiting", Owner, "task:asks", "room:"+r.shared, "room:"+r.kept, "room:"+r.bobRoom)
	_, err = r.s.SetTaskState("asks", protocol.TaskDone)
	must(t, err)
	must(t, r.s.PurgeReadMarks(cut))
	wantMarked(t, r.s, "answered", Owner, "room:"+r.shared, "room:"+r.kept, "room:"+r.bobRoom)
}

func TestReadMarksOnlyForWhatThePersonSees(t *testing.T) {
	r := newMarkRig(t)
	_, err := r.s.db.Exec(`DELETE FROM read_marks`)
	must(t, err)
	_, err = r.s.db.Exec(`UPDATE rooms SET created_at = 1000`)
	must(t, err)
	_, err = r.s.db.Exec(`UPDATE room_members SET joined_at = 2000`)
	must(t, err)
	stranger, err := r.s.CreateRoom(Owner, "Private", r.agent, nil)
	must(t, err)
	answered(t, r.s, r.agent, "host-task", NewTask{})
	answered(t, r.s, r.agent, "room-task", NewTask{RoomID: r.shared}) // Bob sees it in the room, but it is the host's
	answered(t, r.s, r.agent, "deleted", NewTask{})
	must(t, r.s.HideTask("deleted"))

	mark := func(owner, kind, id string, at int64, want bool) {
		t.Helper()
		moved, err := r.s.MarkRead(owner, []protocol.ReadMark{{Kind: kind, ID: id, At: at}})
		must(t, err)
		if (len(moved) == 1) != want {
			t.Errorf("%s marks %s %s at %d: moved %+v, want %v", owner, kind, id, at, moved, want)
		}
	}
	mark(r.bob, ReadRoom, r.shared, 2000, false) // when they joined: already seen
	mark(r.bob, ReadRoom, r.shared, 2001, true)
	mark(Owner, ReadRoom, r.shared, 1000, false)
	mark(Owner, ReadRoom, r.shared, 1001, true)
	mark(r.bob, ReadRoom, stranger.ID, now(), false)
	mark(r.bob, ReadTask, "host-task", now(), false)
	mark(r.bob, ReadTask, "room-task", now(), false)
	mark(Owner, ReadTask, "room-task", now(), true)
	mark(Owner, ReadTask, "deleted", now(), false)
	mark(Owner, ReadTask, r.shared, now(), false) // a room id as a conversation
	wantMarked(t, r.s, "guest", r.bob, "room:"+r.shared)
	markRow(t, r.s, r.bob, ReadTask, r.kept) // a conversation mark with the same id leaves the room alone

	m, err := r.s.ReadMarks(r.bob)
	must(t, err)
	if len(m.Rooms) != 3 || m.Rooms[r.shared] != 2001 || m.Rooms[r.kept] != 2000 || m.Rooms[r.bobRoom] != 1000 || len(m.Tasks) != 0 {
		t.Errorf("guest marks: %+v", m)
	}
	_, err = r.s.RemoveRoomMember(r.kept, r.bob)
	must(t, err)
	mark(r.bob, ReadRoom, r.kept, now(), false) // left
}

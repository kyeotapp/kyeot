package store

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

func inboxStore(t *testing.T) (*Store, string) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "kyeot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a, _, err := s.CreateAgent(Owner, "A")
	if err != nil {
		t.Fatal(err)
	}
	return s, a.ID
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func answered(t *testing.T, s *Store, agent, id string, o NewTask) {
	t.Helper()
	o.ID = id
	_, err := s.CreateTask(Owner, agent, id, o)
	must(t, err)
	_, err = s.SetTaskState(id, protocol.TaskDone)
	must(t, err)
}

func box(t *testing.T, s *Store) protocol.Inbox {
	t.Helper()
	b, err := s.Inbox(Owner, InboxSeen{}, 30)
	must(t, err)
	return b
}

func TestInboxPurgeCountsFromReading(t *testing.T) {
	s, agent := inboxStore(t)
	for _, id := range []string{"old-read", "just-read", "unread", "removed"} {
		answered(t, s, agent, id, NewTask{})
	}
	day := int64(24 * time.Hour / time.Millisecond)
	_, err := s.db.Exec(`UPDATE inbox SET at = at - ?, seen_at = 0`, 90*day)
	must(t, err)
	_, err = s.ReadInbox(Owner, []InboxSeen{{"old-read", now()}, {"just-read", now()}})
	must(t, err)
	_, err = s.RemoveInbox(Owner, "removed", now())
	must(t, err)
	_, err = s.db.Exec(`UPDATE inbox SET read_at = read_at - ? WHERE task_id IN ('old-read', 'removed')`, 31*day)
	must(t, err)
	must(t, s.PurgeInbox(now()-InboxKeep.Milliseconds()))
	b := box(t, s)
	if len(b.Unread) != 1 || b.Unread[0].ID != "unread" || len(b.Read) != 1 || b.Read[0].ID != "just-read" {
		t.Fatalf("after purge: %+v", b)
	}
	var n int
	must(t, s.db.QueryRow(`SELECT count(*) FROM inbox`).Scan(&n))
	if n != 2 {
		t.Fatalf("rows left: %d, want 2", n)
	}
	if _, err := s.Task("old-read"); err != nil {
		t.Fatalf("the conversation must stay: %v", err)
	}
}

func TestInboxReadTimeIsTheFirst(t *testing.T) {
	s, agent := inboxStore(t)
	answered(t, s, agent, "a", NewTask{})
	_, err := s.ReadInbox(Owner, []InboxSeen{{"a", now()}})
	must(t, err)
	_, err = s.db.Exec(`UPDATE inbox SET read_at = 5`)
	must(t, err)
	time.Sleep(2 * time.Millisecond)
	if changed, err := s.ReadInbox(Owner, []InboxSeen{{"a", now()}}); err != nil || changed {
		t.Fatalf("reading again: changed %v, %v", changed, err)
	}
	var at int64
	must(t, s.db.QueryRow(`SELECT read_at FROM inbox`).Scan(&at))
	if at != 5 {
		t.Fatalf("read_at moved to %d", at)
	}
}

func TestInboxReadInTheFutureIsNow(t *testing.T) {
	s, agent := inboxStore(t)
	answered(t, s, agent, "a", NewTask{})
	_, err := s.ReadInbox(Owner, []InboxSeen{{"a", now() + 1e9}})
	must(t, err)
	time.Sleep(2 * time.Millisecond)
	_, err = s.AddEvent("a", "agent", "message", json.RawMessage(`{"text":"more"}`))
	must(t, err)
	if b := box(t, s); len(b.Unread) != 1 || b.Unread[0].Count != 1 {
		t.Fatalf("an answer after a far-ahead read: %+v", b)
	}
}

func TestInboxBackfill(t *testing.T) {
	s, agent := inboxStore(t)
	answered(t, s, agent, "recent", NewTask{})
	answered(t, s, agent, "old", NewTask{})
	answered(t, s, agent, "routine", NewTask{RoutineID: "r"})
	_, err := s.CreateTask(Owner, agent, "running", NewTask{ID: "running"})
	must(t, err)
	_, err = s.db.Exec(`UPDATE tasks SET updated_at = updated_at - ? WHERE id = 'old'`, 31*24*time.Hour.Milliseconds())
	must(t, err)
	_, err = s.db.Exec(`DELETE FROM inbox`)
	must(t, err)
	_, err = s.db.Exec(`PRAGMA user_version = 26`)
	must(t, err)
	must(t, migrate(s.db))
	if b := box(t, s); len(b.Unread) != 1 || b.Unread[0].ID != "recent" || len(b.Read) != 0 {
		t.Fatalf("backfill: %+v", b)
	}
	_, err = s.RemoveInbox(Owner, "recent", now())
	must(t, err)
	must(t, migrate(s.db))
	if b := box(t, s); len(b.Unread)+len(b.Read) != 0 {
		t.Fatalf("a second upgrade brought a removed one back: %+v", b)
	}
}

// A later schema bump leaves alone a conversation whose read row was purged, even when something touched it since.
func TestInboxBackfillRunsOnce(t *testing.T) {
	s, agent := inboxStore(t)
	answered(t, s, agent, "a", NewTask{})
	_, err := s.db.Exec(`DELETE FROM inbox`) // read and purged after 30 days, then reacted to
	must(t, err)
	must(t, migrate(s.db)) // from the version that already has the table
	if b := box(t, s); len(b.Unread)+len(b.Read) != 0 {
		t.Fatalf("a purged one came back: %+v", b)
	}
}

// The count of a later turn starts at the person's last words, and only their words read what came before.
func TestInboxCountsLaterTurns(t *testing.T) {
	s, agent := inboxStore(t)
	say := func(source, typ string) {
		time.Sleep(2 * time.Millisecond)
		_, err := s.AddEvent("a", source, typ, json.RawMessage(`{"text":"x"}`))
		must(t, err)
	}
	state := func(v string) {
		time.Sleep(2 * time.Millisecond)
		_, err := s.SetTaskState("a", v)
		must(t, err)
	}
	count := func(what string, want int) {
		t.Helper()
		if b := box(t, s); len(b.Unread) != 1 || b.Unread[0].Count != want {
			t.Fatalf("%s: %+v, want %d", what, b, want)
		}
	}
	_, err := s.CreateTask(Owner, agent, "a", NewTask{ID: "a"})
	must(t, err)
	say("agent", "message")
	state(protocol.TaskDone)
	say("user", "user_message")
	state(protocol.TaskRunning)
	say("agent", "message")
	say("agent", "message")
	say("user", "user_message") // while it runs
	say("agent", "message")
	state(protocol.TaskDone)
	count("spoken to while running", 1)

	say("user", "user_message")
	state(protocol.TaskRunning)
	say("agent", "message")
	say("agent", "message")
	state(protocol.TaskWaiting)
	state(protocol.TaskRunning) // the approval expired: nobody answered
	say("agent", "message")
	state(protocol.TaskDone)
	count("an approval expired on the way", 3)
}

// Speaking again reads the answer, whatever app it came from, and a turn's count starts after the person's words.
func TestInboxSpeakingAgainReadsIt(t *testing.T) {
	s, agent := inboxStore(t)
	say := func(source, typ string) {
		time.Sleep(2 * time.Millisecond)
		_, err := s.AddEvent("a", source, typ, json.RawMessage(`{"text":"x"}`))
		must(t, err)
	}
	state := func(v string) {
		time.Sleep(2 * time.Millisecond)
		_, err := s.SetTaskState("a", v)
		must(t, err)
	}
	_, err := s.CreateTask(Owner, agent, "a", NewTask{ID: "a"})
	must(t, err)
	say("agent", "message")
	say("user", "user_message")
	say("agent", "message")
	say("agent", "message")
	state(protocol.TaskDone)
	if b := box(t, s); len(b.Unread) != 1 || b.Unread[0].Count != 2 {
		t.Fatalf("first turn: %+v", b)
	}
	say("user", "user_message")
	state(protocol.TaskRunning)
	if b := box(t, s); len(b.Unread) != 0 || len(b.Read) != 1 {
		t.Fatalf("after speaking again: %+v", b)
	}
	say("agent", "message")
	state(protocol.TaskFailed)
	if b := box(t, s); len(b.Unread) != 1 || b.Unread[0].Count != 1 {
		t.Fatalf("second turn: %+v", b)
	}
	state(protocol.TaskRunning)
	state(protocol.TaskCancelled)
	if b := box(t, s); len(b.Unread) != 0 {
		t.Fatalf("a stopped conversation is no answer: %+v", b)
	}
}

// An agent on the same machine can answer in the millisecond the person wrote in.
func TestInboxCountsAnAnswerInTheSameMillisecond(t *testing.T) {
	s, agent := inboxStore(t)
	_, err := s.CreateTask(Owner, agent, "a", NewTask{ID: "a"})
	must(t, err)
	for _, e := range [][2]string{{"user", "task.start"}, {"agent", "message"}, {"agent", "message"}} {
		_, err := s.AddEvent("a", e[0], e[1], json.RawMessage(`{"text":"x"}`))
		must(t, err)
	}
	_, err = s.db.Exec(`UPDATE events SET created_at = (SELECT min(created_at) FROM events)`)
	must(t, err)
	time.Sleep(2 * time.Millisecond)
	_, err = s.SetTaskState("a", protocol.TaskDone)
	must(t, err)
	if b := box(t, s); len(b.Unread) != 1 || b.Unread[0].Count != 2 {
		t.Fatalf("%+v, want 2", b)
	}
}

func TestInboxSeenWhileRunning(t *testing.T) {
	s, agent := inboxStore(t)
	_, err := s.CreateTask(Owner, agent, "a", NewTask{ID: "a"})
	must(t, err)
	add := func() {
		_, err := s.AddEvent("a", "agent", "message", json.RawMessage(`{"text":"x"}`))
		must(t, err)
		time.Sleep(2 * time.Millisecond)
	}
	add()
	add()
	_, err = s.ReadInbox(Owner, []InboxSeen{{"a", now()}})
	must(t, err)
	if b := box(t, s); len(b.Unread)+len(b.Read) != 0 {
		t.Fatalf("no answer yet: %+v", b)
	}
	time.Sleep(2 * time.Millisecond)
	add()
	_, err = s.SetTaskState("a", protocol.TaskDone)
	must(t, err)
	if b := box(t, s); len(b.Unread) != 1 || b.Unread[0].Count != 1 {
		t.Fatalf("the two already seen were counted: %+v", b)
	}
}

func TestInboxRowGoesWithTheConversation(t *testing.T) {
	s, agent := inboxStore(t)
	answered(t, s, agent, "a", NewTask{})
	must(t, s.HideTask("a"))
	var n int
	must(t, s.db.QueryRow(`SELECT count(*) FROM inbox`).Scan(&n))
	if n != 0 {
		t.Fatalf("rows left: %d", n)
	}
}

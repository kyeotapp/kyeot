package server_test

import (
	"database/sql"
	"maps"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/store"
)

func marksOf(t *testing.T, h *decktest.Harness, token string) store.ReadMarks {
	t.Helper()
	var m store.ReadMarks
	if s := h.APIAs(token, "GET", "/api/read-marks", nil, &m); s != http.StatusOK || m.Rooms == nil || m.Tasks == nil {
		t.Fatalf("read marks: %d %+v", s, m)
	}
	return m
}

func markRead(t *testing.T, h *decktest.Harness, token string, items ...protocol.ReadMark) {
	t.Helper()
	if s := h.APIAs(token, "POST", "/api/read-marks", map[string]any{"items": items}, nil); s != http.StatusNoContent {
		t.Fatalf("mark %+v: %d", items, s)
	}
}

func isReadMarks(m protocol.ClientMessage) bool { return m.Type == "read.marks" }

func exactMarks(items ...protocol.ReadMark) func(protocol.ClientMessage) bool {
	return func(m protocol.ClientMessage) bool {
		return reflect.DeepEqual(m, protocol.ClientMessage{Type: "read.marks", Items: items})
	}
}

// passClock waits until the server's clock is past at, so a mark later than at is not cut.
func passClock(at int64) {
	for time.Now().UnixMilli() <= at {
		time.Sleep(time.Millisecond)
	}
}

func TestReadMarksReachTheOtherDevice(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	one, two := h.ConnectClient(), h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	answer(t, h, one, agent, "t1", "x")
	room := makeRoom(t, h, "Room", a.Agent.ID)

	m := marksOf(t, h, decktest.OwnerToken)
	if !maps.Equal(m.Rooms, map[string]int64{room.ID: room.CreatedAt}) || len(m.Tasks) != 0 {
		t.Fatalf("before any mark: %+v, room made at %d", m, room.CreatedAt)
	}
	passClock(room.CreatedAt + 5)
	roomMark := protocol.ReadMark{Kind: "room", ID: room.ID, At: room.CreatedAt + 5}
	taskMark := protocol.ReadMark{Kind: "task", ID: "t1", At: room.CreatedAt + 4}
	markRead(t, h, decktest.OwnerToken, roomMark, taskMark)
	h.WaitFor(two, "marks from the other device", exactMarks(roomMark, taskMark))
	m = marksOf(t, h, decktest.OwnerToken)
	if m.Rooms[room.ID] != roomMark.At || !maps.Equal(m.Tasks, map[string]int64{"t1": taskMark.At}) {
		t.Fatalf("after: %+v", m)
	}

	older := roomMark
	older.At--
	markRead(t, h, decktest.OwnerToken, roomMark, taskMark) // the same again
	markRead(t, h, decktest.OwnerToken, older)
	h.Quiet(two, "nothing moved", 200*time.Millisecond, isReadMarks)
	if again := marksOf(t, h, decktest.OwnerToken); !reflect.DeepEqual(again, m) {
		t.Fatalf("repeat or older mark changed %+v to %+v", m, again)
	}

	newer := taskMark
	newer.At++
	markRead(t, h, decktest.OwnerToken, older, newer)
	h.WaitFor(two, "only what moved", exactMarks(newer))
}

func TestReadMarkFromAFastClockIsNow(t *testing.T) {
	h := decktest.New(t)
	room := makeRoom(t, h, "Room", h.CreateAgent("A").Agent.ID)
	passClock(room.CreatedAt)
	before := time.Now().UnixMilli()
	markRead(t, h, decktest.OwnerToken, protocol.ReadMark{Kind: "room", ID: room.ID, At: before + 3_600_000})
	if at := marksOf(t, h, decktest.OwnerToken).Rooms[room.ID]; at < before || at > time.Now().UnixMilli() {
		t.Fatalf("seen at %d, sent at %d", at, before)
	}
}

func TestReadMarksStayWithThePerson(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	host := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	answer(t, h, host, agent, "t1", "x")
	shared, private := makeRoom(t, h, "Shared", a.Agent.ID), makeRoom(t, h, "Private", a.Agent.ID)
	passClock(private.CreatedAt + 5) // joins later than the room was made
	tok := invite(t, h, "Bob")
	shareRoom(t, h, shared.ID, tok)
	guest := h.ConnectClientAs(tok)

	joined := marksOf(t, h, tok)
	if len(joined.Rooms) != 1 || joined.Rooms[shared.ID] < private.CreatedAt+5 {
		t.Fatalf("a joined room counts as seen when joined: %+v", joined)
	}
	hostMarks := marksOf(t, h, decktest.OwnerToken)
	at := joined.Rooms[shared.ID] + 5
	passClock(at)

	// not theirs: answered like any other, kept and told nowhere
	markRead(t, h, tok, protocol.ReadMark{Kind: "room", ID: private.ID, At: at}, protocol.ReadMark{Kind: "task", ID: "t1", At: at},
		protocol.ReadMark{Kind: "room", ID: "no-such-room", At: at}, protocol.ReadMark{Kind: "task", ID: shared.ID, At: at})
	h.Quiet(guest, "skipped marks", 200*time.Millisecond, isReadMarks)
	if m := marksOf(t, h, tok); !reflect.DeepEqual(m, joined) {
		t.Fatalf("skipped marks changed %+v to %+v", joined, m)
	}

	mark := protocol.ReadMark{Kind: "room", ID: shared.ID, At: at}
	markRead(t, h, tok, mark)
	h.WaitFor(guest, "own mark", exactMarks(mark))
	h.Quiet(host, "the guest's reading", 200*time.Millisecond, isReadMarks)
	if m := marksOf(t, h, decktest.OwnerToken); !reflect.DeepEqual(m, hostMarks) {
		t.Fatalf("the guest's mark shows to the host: %+v to %+v", hostMarks, m)
	}

	mark.At++
	passClock(mark.At)
	markRead(t, h, decktest.OwnerToken, mark)
	h.WaitFor(host, "own mark", exactMarks(mark))
	h.Quiet(guest, "the host's reading", 200*time.Millisecond, isReadMarks)
	if m := marksOf(t, h, tok); m.Rooms[shared.ID] != at {
		t.Fatalf("the host's mark shows to the guest: %+v", m)
	}
}

func TestReadMarksRejectBadItems(t *testing.T) {
	h := decktest.New(t)
	many := make([]protocol.ReadMark, 1001)
	for i := range many {
		many[i] = protocol.ReadMark{Kind: "room", ID: "x", At: 1}
	}
	for name, items := range map[string]any{
		"none": nil, "empty": []any{}, "too many": many, "no id": []protocol.ReadMark{{Kind: "room", At: 5}},
		"no at": []protocol.ReadMark{{Kind: "room", ID: "x"}}, "kind": []protocol.ReadMark{{Kind: "screen", ID: "x", At: 5}},
	} {
		if s := h.API("POST", "/api/read-marks", map[string]any{"items": items}, nil); s != http.StatusBadRequest {
			t.Errorf("%s: %d", name, s)
		}
	}
}

func TestServerPurgesOldReadMarksOnStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kyeot.db")
	open := func(o *server.Options) { o.DBPath = path }
	decktest.NewWith(t, open).Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := time.Now().Add(-store.ReadMarkKeep - time.Minute).UnixMilli()
	if _, err := db.Exec(`INSERT INTO read_marks (owner_id, kind, target_id, seen_at) VALUES (?, 'task', 'old', ?)`, store.Owner, old); err != nil {
		t.Fatal(err)
	}
	decktest.NewWith(t, open)
	for end := time.Now().Add(decktest.WaitLimit); ; time.Sleep(10 * time.Millisecond) {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM read_marks`).Scan(&n); err == nil && n == 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("an old mark is still there after the server started")
		}
	}
}

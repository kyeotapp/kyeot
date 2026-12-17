package server_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
	_ "modernc.org/sqlite"
)

// fileHarness runs the server on a file DB and opens a second connection to it for fault injection.
func fileHarness(t *testing.T) (*decktest.Harness, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "k.db")
	h := decktest.NewWith(t, func(o *server.Options) { o.DBPath = path })
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return h, db
}

func mustExec(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.Exec(q); err != nil {
		t.Fatal(err)
	}
}

// Keeping the response fails after the task is made: the same key must not start a second task,
// even after the claims left unfinished are dropped (as on a restart).
func TestIdempotencyFinishFailsNoSecondTask(t *testing.T) {
	h, db := fileHarness(t)
	agent := onlineAgent(t, h)
	mustExec(t, db, `CREATE TRIGGER fail_finish BEFORE UPDATE ON idempotency_keys WHEN NEW.body IS NOT NULL BEGIN SELECT RAISE(ABORT, 'injected'); END`)
	body := map[string]any{"agentId": agent, "text": "hello"}
	if first := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body); first.status != http.StatusCreated {
		t.Fatalf("first: %d %s", first.status, first.body)
	}
	mustExec(t, db, `DROP TRIGGER fail_finish`)
	mustExec(t, db, `DELETE FROM idempotency_keys WHERE status IS NULL`) // what the start-up prune does
	again := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body)
	if n := taskCount(t, h); n != 1 {
		t.Fatalf("tasks: %d, want 1 (repeat got %d %s)", n, again.status, again.body)
	}
	if again.status != http.StatusConflict || !again.replayed {
		t.Fatalf("repeat: %d replayed=%v %s, want 409 request already done", again.status, again.replayed, again.body)
	}
}

// Marking the key fails inside the task's transaction: no task is made, and the same key runs once more.
func TestIdempotencyMarkFailsNoTask(t *testing.T) {
	h, db := fileHarness(t)
	agent := onlineAgent(t, h)
	mustExec(t, db, `CREATE TRIGGER fail_mark BEFORE UPDATE ON idempotency_keys WHEN OLD.status IS NULL AND NEW.status = 0 BEGIN SELECT RAISE(ABORT, 'injected'); END`)
	body := map[string]any{"agentId": agent, "text": "hello"}
	if first := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body); first.status != http.StatusInternalServerError {
		t.Fatalf("first: %d %s, want 500", first.status, first.body)
	}
	if n := taskCount(t, h); n != 0 {
		t.Fatalf("tasks after a failed mark: %d, want 0", n)
	}
	mustExec(t, db, `DROP TRIGGER fail_mark`)
	again := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body)
	if again.status != http.StatusCreated || again.replayed {
		t.Fatalf("repeat: %d replayed=%v %s", again.status, again.replayed, again.body)
	}
	if n := taskCount(t, h); n != 1 {
		t.Fatalf("tasks: %d, want 1", n)
	}
}

type startEvent struct {
	Source  string         `json:"source"`
	Type    string         `json:"type"`
	Payload map[string]any `json:"payload"`
}

// Recording task.start fails after the task is committed: the task closes failed with a reason the app shows,
// and the same key gets that failed task back instead of 409 or a second task.
func TestIdempotencyStartRecordFailsClosesTask(t *testing.T) {
	h, db := fileHarness(t)
	agent := onlineAgent(t, h)
	mustExec(t, db, `CREATE TRIGGER fail_start BEFORE INSERT ON events WHEN NEW.type = 'task.start' BEGIN SELECT RAISE(ABORT, 'injected'); END`)
	body := map[string]any{"agentId": agent, "text": "hello", "lang": "en"}
	first := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body)
	var task protocol.Task
	json.Unmarshal(first.body, &task)
	if first.status != http.StatusCreated || task.State != protocol.TaskFailed {
		t.Fatalf("first: %d %s, want 201 with a failed task", first.status, first.body)
	}
	var events []startEvent
	h.API("GET", "/api/tasks/"+task.ID+"/events", nil, &events)
	if len(events) != 1 || events[0].Source != "server" || events[0].Type != "message" || events[0].Payload["text"] == "" {
		t.Fatalf("events: %+v, want one server message with the reason", events)
	}
	mustExec(t, db, `DROP TRIGGER fail_start`)
	again := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body)
	if again.status != http.StatusCreated || !again.replayed || !bytes.Equal(first.body, again.body) {
		t.Fatalf("repeat: %d replayed=%v %s, want the failed task again", again.status, again.replayed, again.body)
	}
	if n := taskCount(t, h); n != 1 {
		t.Fatalf("tasks: %d, want 1", n)
	}
}

// Closing the task fails too: 500, and the marked key answers a repeat with 409 rather than a second task.
func TestIdempotencyServerErrorAfterMarkNoSecondTask(t *testing.T) {
	h, db := fileHarness(t)
	agent := onlineAgent(t, h)
	mustExec(t, db, `CREATE TRIGGER fail_events BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT, 'injected'); END`)
	body := map[string]any{"agentId": agent, "text": "hello"}
	if first := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body); first.status != http.StatusInternalServerError {
		t.Fatalf("first: %d %s, want 500", first.status, first.body)
	}
	mustExec(t, db, `DROP TRIGGER fail_events`)
	again := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body)
	if again.status != http.StatusConflict || !again.replayed {
		t.Fatalf("repeat: %d replayed=%v %s, want 409 request already done", again.status, again.replayed, again.body)
	}
	if n := taskCount(t, h); n != 1 {
		t.Fatalf("tasks: %d, want 1", n)
	}
}

// A room ask settles its key with the task too.
func TestIdempotencyRoomAskFinishFailsNoSecondTask(t *testing.T) {
	h, db := fileHarness(t)
	agent := onlineAgent(t, h)
	var room protocol.Room
	if s := h.API("POST", "/api/rooms", map[string]any{"name": "Idem", "agentId": agent}, &room); s != http.StatusCreated {
		t.Fatalf("room: %d", s)
	}
	mustExec(t, db, `CREATE TRIGGER fail_finish BEFORE UPDATE ON idempotency_keys WHEN NEW.body IS NOT NULL BEGIN SELECT RAISE(ABORT, 'injected'); END`)
	body := map[string]any{"text": "hello", "ask": true}
	if first := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/rooms/"+room.ID+"/messages", "k-1", body); first.status != http.StatusCreated {
		t.Fatalf("first: %d %s", first.status, first.body)
	}
	mustExec(t, db, `DROP TRIGGER fail_finish`)
	mustExec(t, db, `DELETE FROM idempotency_keys WHERE status IS NULL`)
	again := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/rooms/"+room.ID+"/messages", "k-1", body)
	if n := taskCount(t, h); n != 1 {
		t.Fatalf("tasks: %d, want 1 (repeat got %d %s)", n, again.status, again.body)
	}
}

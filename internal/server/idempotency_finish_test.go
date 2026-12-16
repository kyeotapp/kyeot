package server_test

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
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

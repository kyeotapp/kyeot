package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/testlimit"
)

// Two processes can open one DB (a second server that dies on a taken port). A transaction that reads and then writes
// must wait for the other process's write instead of failing with SQLITE_BUSY_SNAPSHOT, which busy_timeout does not retry.
func TestReadThenWriteTxWaitsForAnotherProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k.db")
	a, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ag, _, err := a.CreateAgent(Owner, "A")
	if err != nil {
		t.Fatal(err)
	}

	tx, err := a.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var name string
	if err := tx.QueryRow(`SELECT name FROM agents WHERE id = ?`, ag.ID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	other := make(chan error, 1)
	go func() { _, err := b.SetAgentState(ag.ID, "idle"); other <- err }()
	wrote := false
	select {
	case err := <-other: // the other process wrote first: our snapshot is stale
		if err != nil {
			t.Fatal(err)
		}
		wrote = true
	case <-time.After(200 * time.Millisecond): // quiet: it waits for our transaction
	}
	if _, err := tx.Exec(`UPDATE agents SET name = ? WHERE id = ?`, name+"!", ag.ID); err != nil {
		t.Fatalf("write after read: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if wrote {
		return
	}
	select {
	case err := <-other:
		if err != nil {
			t.Fatalf("the other process's write: %v", err)
		}
	case <-time.After(testlimit.Wait):
		t.Fatal("the other process's write never finished")
	}
}

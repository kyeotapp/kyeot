package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/store"
)

// An in-app update: restarting then done gives one history entry with its start and end.
func TestHistoryFromStateFile(t *testing.T) {
	f := newRecoverFixture(t)
	at := time.Now().Add(-time.Minute).UnixMilli()
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", FromSchema: store.SchemaVersion, PrevSha256: f.prevSha, At: at})
	if h := histOf(f.data); len(h.Entries) != 0 {
		t.Fatalf("restarting is not finished: %+v", h.Entries)
	}
	recoverUpdate(f.data, f.db, f.exe)
	if _, err := markUpdateDone(f.data); err != nil {
		t.Fatal(err)
	}
	markUpdateDone(f.data) // a later start must not add it again
	writeUpdateState(f.data, &updateState{State: "done", From: "0.1.5", To: "0.2.0", At: at})
	u := &selfUpdater{dataDir: f.data}
	h := u.History()
	if len(h) != 1 || h[0].State != "done" || h[0].From != "0.1.5" || h[0].To != "0.2.0" || h[0].At != at || h[0].EndAt < at {
		t.Fatalf("history %+v", h)
	}
	if last := u.Last(); last.At != at || last.EndAt == 0 {
		t.Fatalf("last carries the times: %+v", last)
	}
}

// A download or signature failure never reaches the state file, so it goes to the history directly.
func TestHistoryKeepsStageFailure(t *testing.T) {
	r := newFakeRelease(t, "0.2.0")
	r.badSum = true
	u := selfUpdaterFor(t, r, "0.1.5")
	if err := u.Install(context.Background(), "0.2.0", func(string) {}); err == nil {
		t.Fatal("installed a tampered file")
	}
	h := u.History()
	if len(h) != 1 || h[0].State != "failed" || h[0].To != "0.2.0" || h[0].Error == "" || h[0].At == 0 || h[0].EndAt == 0 {
		t.Fatalf("history %+v", h)
	}
	if _, err := readUpdateState(u.dataDir); err == nil {
		t.Fatal("state written for a refused release")
	}
}

func TestHistoryKeepsTen(t *testing.T) {
	dir := t.TempDir()
	for i := 1; i <= 12; i++ {
		addHistory(dir, server.UpdateRecord{State: "failed", To: fmt.Sprintf("0.1.%d", i), At: int64(i)})
	}
	h := histOf(dir).Entries
	if len(h) != historyKeep || h[0].To != "0.1.12" || h[historyKeep-1].To != "0.1.3" {
		t.Fatalf("history %+v", h)
	}
}

// kyeot update and the install script leave no state file; the first start of the newer version records it.
func TestNoteServing(t *testing.T) {
	dir := t.TempDir()
	noteServing(dir, "0.1.17")
	if h := histOf(dir); h.Seen != "0.1.17" || len(h.Entries) != 0 {
		t.Fatalf("first start records nothing: %+v", h)
	}
	noteServing(dir, "0.1.17")
	noteServing(dir, "0.1.18")
	h := histOf(dir)
	if len(h.Entries) != 1 || h.Entries[0].State != "done" || h.Entries[0].From != "0.1.17" || h.Entries[0].To != "0.1.18" || h.Entries[0].EndAt == 0 {
		t.Fatalf("upgrade: %+v", h.Entries)
	}
	noteServing(dir, "0.1.17") // a rollback is not an update
	noteServing(dir, "dev")
	if h := histOf(dir); len(h.Entries) != 1 || h.Seen != "0.1.17" {
		t.Fatalf("rollback or dev build: %+v", h)
	}
	addHistory(dir, server.UpdateRecord{State: "done", From: "0.1.17", To: "0.1.19", At: 5})
	noteServing(dir, "0.1.19") // the app's update already wrote it
	if h := histOf(dir); len(h.Entries) != 2 {
		t.Fatalf("in-app update counted twice: %+v", h.Entries)
	}
}

func histOf(dir string) updateHistory {
	h, _ := readHistory(dir)
	return h
}

// Failures never push the last done update out.
func TestHistoryKeepsLastDone(t *testing.T) {
	dir := t.TempDir()
	addHistory(dir, server.UpdateRecord{State: "done", From: "0.1.1", To: "0.1.2", At: 1})
	for i := 2; i <= 14; i++ {
		addHistory(dir, server.UpdateRecord{State: "failed", To: "0.1.3", At: int64(i)})
	}
	u := &selfUpdater{dataDir: dir}
	if d := u.LastDone(); d.State != "done" || d.To != "0.1.2" {
		t.Fatalf("last done %+v", d)
	}
}

// A history a newer version wrote is read but never overwritten (a rollback must not erase it).
func TestHistoryFromNewerVersionKept(t *testing.T) {
	dir := t.TempDir()
	newer := []byte(`{"v":2,"seen":"0.9.0","entries":[]}`)
	os.WriteFile(filepath.Join(dir, updateHistoryFile), newer, 0o600)
	addHistory(dir, server.UpdateRecord{State: "failed", To: "0.1.3", At: 1})
	noteServing(dir, "0.1.18")
	if b, _ := os.ReadFile(filepath.Join(dir, updateHistoryFile)); string(b) != string(newer) {
		t.Fatalf("overwritten: %s", b)
	}
}

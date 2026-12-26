package store_test

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/store"
)

// A draft holds a screen spec and bundles until it is dropped; removing the agent drops it too.
func TestDraftKeepsSpecAndBundles(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "kyeot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ag, _, err := s.CreateAgent(store.Owner, "A")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.DraftOf(ag.ID, "habits"); ok {
		t.Fatal("no draft before one starts")
	}
	if err := s.StartDraft(store.Owner, ag.ID, "habits"); err != nil {
		t.Fatal(err)
	}
	s.SetDraftSpec(ag.ID, "habits", json.RawMessage(`{"id":"habits"}`))
	s.SetDraftData(ag.ID, "habits", "habit", json.RawMessage(`{"v":1}`), 0)
	s.SetDraftData(ag.ID, "habits", "gone", nil, 0)
	if err := s.StartDraft(store.Owner, ag.ID, "habits"); err != nil {
		t.Fatal(err)
	}
	d, ok, err := s.DraftOf(ag.ID, "habits")
	if err != nil || !ok || string(d.Spec) != `{"id":"habits"}` || string(d.Data["habit"]) != `{"v":1}` || string(d.Data["gone"]) != "null" {
		t.Fatalf("starting again keeps the draft: %+v %v %v", d, ok, err)
	}
	if all, _ := s.Drafts(ag.ID); len(all) != 1 {
		t.Fatalf("drafts: %+v", all)
	}
	if err := s.DropDraft(ag.ID, "habits"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.DraftOf(ag.ID, "habits"); ok {
		t.Fatal("dropped")
	}
	s.StartDraft(store.Owner, ag.ID, "habits")
	if err := s.UnlinkAgent(ag.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeRemovedAgents(time.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.Drafts(ag.ID); len(all) != 0 {
		t.Fatalf("the agent's drafts go with it: %+v", all)
	}
}

// A schema 11 DB upgrades to one with ui_drafts and keeps a schema 11 backup to go back to.
func TestUpgradeToDraftsKeepsBackup(t *testing.T) {
	path := walDB(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP TABLE ui_drafts`, `INSERT INTO ui_data (agent_id, name, value, updated_at) VALUES ('a', 'kept', '{"v":1}', 1)`, `PRAGMA user_version = 11`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.DraftOf("a", "x"); err != nil {
		t.Fatalf("ui_drafts after the upgrade: %v", err)
	}
	s.Close()
	baks := backups(t, path)
	if len(baks) != 1 || userVersion(t, baks[0]) != 11 {
		t.Fatalf("one schema 11 backup: %v", baks)
	}
	old, err := sql.Open("sqlite", baks[0])
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var n int
	old.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'ui_drafts'`).Scan(&n)
	var v string
	old.QueryRow(`SELECT value FROM ui_data WHERE name = 'kept'`).Scan(&v)
	if n != 0 || v != `{"v":1}` {
		t.Fatalf("the backup is the schema 11 DB with its rows: drafts table %d, bundle %q", n, v)
	}
	refuseNewer(t, path)
}

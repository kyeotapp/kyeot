package store

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The app's e2e/notes-test.mjs reads the same file.
func TestAddresses(t *testing.T) {
	raw, err := os.ReadFile("testdata/addresses.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Text      string
		Addresses []string
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := Addresses(c.Text); !slices.Equal(got, c.Addresses) {
			t.Errorf("%q: %q, want %q", c.Text, got, c.Addresses)
		}
	}
}

// A database from before note_digests keeps its summaries, and a link that was being read is known by the address the agent got.
func TestOldDigestsMove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kyeot.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`PRAGMA foreign_keys = OFF`,
		`DROP TABLE note_digests`,
		`DROP TABLE note_grants`,
		`ALTER TABLE user_rows ADD COLUMN digest TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE user_rows ADD COLUMN digest_task TEXT NOT NULL DEFAULT ''`,
		`INSERT INTO agents (id, owner_id, name, token_hash, created_at) VALUES ('a', 'me', 'A', 'h', 1)`,
		`INSERT INTO tasks (id, owner_id, agent_id, title, state, created_at, updated_at) VALUES ('t', 'me', 'a', '', 'failed', 1, 1)`,
		`INSERT INTO events (task_id, source, type, payload, created_at) VALUES ('t', 'user', 'task.start', '{"text":"Read it.\\nhttps://b.example/y"}', 1)`,
		`INSERT INTO user_rows (owner_id, agent_id, bundle, list, key, row, text, made, edited, digest, digest_task) VALUES
			('me', 'a', 'memo', 'items', 'note:1', '{}', 'https://a.example/x? https://b.example/y', 1, 1, '{"lines":["One."],"tags":["k"],"url":"https://a.example/x?"}', 't')`,
		`PRAGMA user_version = 24`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	for range 2 { // the second start finds nothing to move
		if s, err = Open(path); err != nil {
			t.Fatal(err)
		}
		rows, err := s.UserRows("a")
		if err != nil {
			t.Fatal(err)
		}
		got := rows["memo"][0].Digests
		if len(got) != 2 || got[0].URL != "https://a.example/x" || got[0].Lines[0] != "One." || got[0].State != "" || got[1].URL != "https://b.example/y" || got[1].State != "failed" {
			t.Fatalf("%+v", got)
		}
		s.Close()
	}
}

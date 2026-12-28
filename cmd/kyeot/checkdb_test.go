package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/kyeotapp/kyeot/internal/store"
)

// scripts/serve-head.sh asks the new binary this before it replaces the live one.
func TestCheckDB(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	bin := filepath.Join(t.TempDir(), "kyeot")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "kyeot.db")
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	exec1 := func(q string) {
		t.Helper()
		conn, err := sql.Open("sqlite", db)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// check runs the command and fails if it changed the DB file or left anything next to it.
	check := func(args ...string) (string, int) {
		t.Helper()
		before, _ := os.ReadFile(db)
		cmd := exec.Command(bin, append([]string{"check-db"}, args...)...)
		tmp := t.TempDir()
		cmd.Env = append(os.Environ(), "TMPDIR="+tmp, "TMP="+tmp)
		out, err := cmd.CombinedOutput()
		code := 0
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if after, _ := os.ReadFile(db); !bytes.Equal(before, after) {
			t.Error("check-db changed the DB")
		}
		for _, d := range []string{dir, tmp} {
			want := 0
			if d == dir {
				want = 1
			}
			if left, _ := os.ReadDir(d); len(left) != want {
				t.Errorf("files left in %s: %v", d, left)
			}
		}
		return string(out), code
	}

	if out, code := check(db); code != 0 {
		t.Errorf("same schema: %d %s", code, out)
	}
	exec1(fmt.Sprintf("PRAGMA user_version = %d", store.SchemaVersion-1))
	if out, code := check(db); code != 0 {
		t.Errorf("older schema must migrate: %d %s", code, out)
	}
	exec1(fmt.Sprintf("PRAGMA user_version = %d", store.SchemaVersion+1))
	if out, code := check(db); code != 1 {
		t.Errorf("newer schema: %d %s", code, out)
	}
	if out, code := check(filepath.Join(dir, "none.db")); code != 1 {
		t.Errorf("missing file: %d %s", code, out)
	}
	if out, code := check(); code != 1 {
		t.Errorf("no argument: %d %s", code, out)
	}
	// the version matches but the migration cannot run
	exec1(`PRAGMA user_version = 1`)
	exec1(`DROP TABLE tasks`)
	exec1(`CREATE VIEW tasks AS SELECT 1 AS id`)
	if out, code := check(db); code != 1 {
		t.Errorf("failing migration: %d %s", code, out)
	}
}

package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/kyeotapp/kyeot/internal/store"
)

// runCheckDB reports whether this binary can open the DB file, by opening a throwaway copy the way the server would,
// migration included. The file itself is not changed. It is left out of the help: scripts/serve-head.sh asks a new binary this
// before it replaces the live one.
func runCheckDB(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: kyeot check-db <file>")
	}
	dir, err := os.MkdirTemp("", "kyeot-check-db-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	dst := filepath.Join(dir, "kyeot.db")
	if _, err := store.Snapshot(args[0], dst); err != nil {
		return err
	}
	st, err := store.Open(dst)
	if err != nil {
		return err
	}
	return st.Close()
}

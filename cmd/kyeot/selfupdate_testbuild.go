//go:build updatetest

package main

import (
	"crypto/tls"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/kyeotapp/kyeot/internal/store"
	_ "modernc.org/sqlite"
)

// testRelease lets the updatetest build fetch a local fake release signed with a test key.
// Real builds never compile this file.
func testRelease(p *updatePlan) {
	if b := os.Getenv("KYEOT_UPDATETEST_BASE"); b != "" {
		p.base = b
	}
	if k := os.Getenv("KYEOT_UPDATETEST_PUBKEY"); k != "" {
		p.keys = strings.Split(strings.TrimSpace(k), "\n")
	}
	if c := testLatestClient(); c != nil {
		p.insecure = true
		p.client = c
	}
}

func testLatestURL() string { return os.Getenv("KYEOT_UPDATETEST_LATEST") }

func testNotesURL() string { return os.Getenv("KYEOT_UPDATETEST_NOTES") }

// testLatestClient trusts the fake release server's self-signed certificate.
func testLatestClient() *http.Client {
	if os.Getenv("KYEOT_UPDATETEST_INSECURE") != "1" {
		return nil
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
}

// The test build never shares the real service's name, so a test cannot stop the server on the same computer.
func init() {
	serverSpec.label, serverSpec.unit, serverSpec.logName = "app.kyeot.updatetest", "kyeot-updatetest", "kyeot-updatetest.log"
	serverSpec.env = append(serverSpec.env, "KYEOT_UPDATETEST_BASE", "KYEOT_UPDATETEST_PUBKEY", "KYEOT_UPDATETEST_INSECURE", "KYEOT_UPDATETEST_LATEST", "KYEOT_UPDATETEST_NOTES", "KYEOT_UPDATETEST_DIE_VERSION", "KYEOT_UPDATETEST_HANG_VERSION", "KYEOT_UPDATETEST_WATCH", "KYEOT_SENSORS", "KYEOT_OWNER_TOKEN")
}

// testDieAfterOpen plays a release whose migration ran and which then crashed before serving:
// it bumps the schema after the same backup Store.Open makes, then exits.
func testDieAfterOpen(dbPath string) {
	if os.Getenv("KYEOT_UPDATETEST_DIE_VERSION") != version {
		return
	}
	if _, err := store.Snapshot(dbPath, store.BackupName(dbPath, store.SchemaVersion, time.Now())); err != nil {
		log.Fatalf("updatetest: backup: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", store.SchemaVersion+1)); err != nil {
		log.Fatal(err)
	}
	db.Close()
	log.Fatalf("updatetest: %s dies after its migration", version)
}

// testWatch shortens the new-version watch (KYEOT_UPDATETEST_WATCH, a Go duration).
func testWatch(d time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv("KYEOT_UPDATETEST_WATCH")); err == nil && v > 0 {
		return v
	}
	return d
}

// testHangBeforeOpen plays a release that hangs before it opens the DB (KYEOT_UPDATETEST_HANG_VERSION).
func testHangBeforeOpen() {
	if os.Getenv("KYEOT_UPDATETEST_HANG_VERSION") == version {
		log.Printf("updatetest: %s hangs before opening the DB", version)
		select {}
	}
}

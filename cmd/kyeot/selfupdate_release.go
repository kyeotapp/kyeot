//go:build !updatetest

package main

import (
	"net/http"
	"time"
)

// testRelease does nothing in real builds: the in-server update only takes signed public releases.
func testRelease(*updatePlan) {}

func testLatestURL() string { return "" }

func testNotesURL() string { return "" }

func testLatestClient() *http.Client { return nil }

func testDieAfterOpen(string) {}

func testWatch(d time.Duration) time.Duration { return d }

func testHangBeforeOpen() {}

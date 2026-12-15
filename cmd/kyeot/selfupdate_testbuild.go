//go:build updatetest

package main

import (
	"crypto/tls"
	"net/http"
	"os"
	"strings"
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

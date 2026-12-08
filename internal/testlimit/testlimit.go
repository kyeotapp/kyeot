// Package testlimit holds the one time limit tests use while waiting for something to happen.
//
// A wait ends as soon as its condition holds, so the limit only fires when the code under test is broken.
// It is a safety net, not a speed check: a slow CI machine (-race, one CPU) must never reach it.
// scripts/waits_test.go fails on a test that hard-codes its own shorter limit for a wait.
package testlimit

import "time"

// Wait is the limit for waiting on a message, a state, a file or a process.
const Wait = 15 * time.Second

package hermesbridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const runHead = "# Cron Job: x\n\n**Job ID:** j\n**Run Time:** 2026-12-24 18:38:21\n"

func TestRoutineRunsMarkFailedRuns(t *testing.T) {
	for _, c := range []struct {
		name, md      string
		failed, quiet bool
	}{
		{"script failed", runHead + "**Mode:** no_agent (script)\n**Status:** script failed\n\nScript exited with code 1\nstdout:\nTraceback (most recent call last):\n", true, false},
		{"script failed after printing a silence marker", runHead + "**Mode:** no_agent (script)\n**Status:** script failed\n\nScript exited with code 1\nstdout:\n[SILENT]\n", true, false},
		{"monitor source failed", runHead + "**Mode:** monitor\n**Status:** monitor source failed\n\ntimeout\n", true, false},
		{"blocked configuration", runHead + "**Status:** BLOCKED (configuration)\n\n**Reason:** no key\n", true, false},
		{"blocked prompt", runHead + "**Status:** BLOCKED\n\nThe agent was NOT run.\n", true, false},
		{"unreadable config", "# Cron Job: x\n\nError: config.yaml line 3\n", true, false},
		{"unreadable config, unnamed job with a blank line in its title", "# Cron Job: check the site\n\nthen tell me\n\nError: config.yaml line 3\n", true, false},
		{"CRLF line endings", "# Cron Job: x (FAILED)\r\n\r\n**Job ID:** j\r\n\r\nboom\r\n", true, false},
		{"agent run failed", "# Cron Job: x (FAILED)\n\n**Job ID:** j\n\n## Prompt\n\ndo it\n\n## Error\n\n```\nRuntimeError: HTTP 401\n```\n", true, false},
		{"agent run failed with its error cut off", "# Cron Job: x (FAILED)\n\n**Job ID:** j\n\n## Prompt\n\ndo it", true, false},
		{"job owner died", "# Cron Job: j (FAILED)\n\nworker lost\n", true, false},
		{"unnamed job, title with line breaks", "# Cron Job: check the site\n\nthen tell me (FAILED)\n\n**Job ID:** j\n\n## Prompt\n\ndo it\n\n## Error\n\n```\nRuntimeError: HTTP 401\n```\n", true, false},
		{"unnamed script job, title with a line break", "# Cron Job: check\nthe site\n\n**Job ID:** j\n**Mode:** no_agent (script)\n**Status:** script failed\n\nboom\n", true, false},
		{"job auto-paused", runHead + "**Status:** blocked (unrunnable job) — auto-paused\n\nno script\n", true, false},
		{"agent declares failure", agentRunDoc("do it", "[CRON_FAILURE]\nThe site is down"), true, false},

		{"script output", runHead + "**Mode:** no_agent (script)\n\n---\n\n**Status:** script failed is what the log said\n", false, false},
		{"agent answer", agentRunDoc("**Status:** script failed", "2 routines failed yesterday"), false, false},
		{"answer naming the marker later", agentRunDoc("do it", "All good\n[CRON_FAILURE] was not needed"), false, false},
		{"script output opening with the marker", runHead + "**Mode:** no_agent (script)\n\n---\n\n[CRON_FAILURE]\nlog\n", false, false},
		{"job named (FAILED)", "# Cron Job: Retry (FAILED)\n\n**Job ID:** j\n**Mode:** no_agent (script)\n\n---\n\nall good\n", false, false},
		{"output without a run document", "**Status:** script failed", false, false},
		{"silent", runHead + "**Mode:** no_agent (script)\n**Status:** silent (empty output)\n", false, true},
		{"no change", runHead + "**Mode:** monitor\n**Status:** no_change (agent run suppressed)\n", false, true},
	} {
		home, now, jobName := t.TempDir(), time.Now(), `"Retry (FAILED)"`
		if strings.HasPrefix(c.name, "unreadable config, unnamed") {
			jobName = `"check the site\n\nthen tell me"`
		}
		dir := filepath.Join(home, "cron", "output", "j")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "cron", "jobs.json"), []byte(`{"jobs":[{"id":"j","name":`+jobName+`}]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, now.Add(-time.Minute).Format("2006-01-02_15-04-05")+".md"), []byte(c.md), 0o644); err != nil {
			t.Fatal(err)
		}
		runs := routineRuns(home, now, nil)
		if len(runs) != 1 {
			t.Fatalf("%s: %d runs", c.name, len(runs))
		}
		r := runs[0]
		if failed := r.OK != nil && !*r.OK; failed != c.failed || r.Quiet != c.quiet || (r.Text == "") != c.quiet {
			t.Errorf("%s: failed %v quiet %v text %q", c.name, failed, r.Quiet, r.Text)
		}
	}
}

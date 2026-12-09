package hermesbridge

import (
	"testing"
	"time"
)

// A Hermes write carries the task only when one task can be its: one run going, or one stopped in the last 15 seconds,
// and no routine running.
func TestWriteTaskOnlyWhenOneCandidate(t *testing.T) {
	b := &Bridge{runs: map[string]*run{}, running: map[string]bool{}}
	if got := b.writeTask(); got != "" {
		t.Fatalf("no run: %q", got)
	}
	b.runs["t1"] = &run{}
	if got := b.writeTask(); got != "t1" {
		t.Fatalf("one run: %q", got)
	}
	b.running["morning"] = true
	if got := b.writeTask(); got != "" {
		t.Fatalf("a routine running too: %q", got)
	}
	delete(b.running, "morning")
	delete(b.runs, "t1")
	b.stopped = map[string]time.Time{"t1": time.Now()}
	if got := b.writeTask(); got != "t1" {
		t.Fatalf("just stopped: %q", got)
	}
	b.runs["t2"] = &run{}
	if got := b.writeTask(); got != "" {
		t.Fatalf("two candidates: %q", got)
	}
	delete(b.runs, "t2")
	b.stopped["t1"] = time.Now().Add(-16 * time.Second)
	if got := b.writeTask(); got != "" {
		t.Fatalf("stopped long ago: %q", got)
	}
}

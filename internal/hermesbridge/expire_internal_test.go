package hermesbridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

func offerOne(b *Bridge, r *run, hermesEnd time.Time) string {
	b.runs["t"] = r
	b.offerApproval(context.Background(), "t", r, approval{choices: map[string]string{"한 번 허용": "once"}, hermesEnd: hermesEnd},
		protocol.AgentMessage{Type: "approval", Task: "t", Question: "rm?", Options: []string{"한 번 허용"}})
	b.mu.Lock()
	defer b.mu.Unlock()
	for id := range r.approvals {
		return id
	}
	return ""
}

// soon waits until f holds; a timer goroutine can run late on a loaded machine.
func soon(t *testing.T, what string, f func() bool) {
	t.Helper()
	for deadline := time.Now().Add(testlimit.Wait); !f(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never happened: %s", what)
		}
	}
}

func expired(b *Bridge, r *run, id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := r.expired[id]
	return ok
}

func queued(b *Bridge, typ string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, m := range b.pending {
		if m.Type == typ {
			n++
		}
	}
	return n
}

// An approval that expires while the deck is disconnected must still be closed there after reconnecting.
func TestExpiryWhileDisconnectedIsQueued(t *testing.T) {
	b := New(Config{ApprovalWait: 20 * time.Millisecond})
	offerOne(b, &run{id: "r1", approvals: map[string]approval{}}, time.Time{})
	soon(t, "approval.closed queued", func() bool { return queued(b, "approval.closed") >= 1 })
	if queued(b, "approval.closed") != 1 {
		t.Fatalf("queue: %+v", b.pending)
	}
	q := make([]protocol.AgentMessage, maxPending+5)
	q[0] = protocol.AgentMessage{Type: "approval.closed", ID: "x"}
	if out := trimPending(q); out[0].Type != "approval.closed" {
		t.Fatalf("trim dropped approval.closed")
	}
}

// An answer recorded just before the deck closed the approval still reaches Hermes while Hermes waits; after that, the person is told.
func TestAnswerCrossingTheCloseReachesHermes(t *testing.T) {
	var got atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Add(1)
		w.Write([]byte(`{}`))
	}))
	defer ts.Close()
	b := New(Config{HermesURL: ts.URL, ApprovalWait: 20 * time.Millisecond})
	r := &run{id: "r1", approvals: map[string]approval{}}
	id := offerOne(b, r, time.Time{})
	soon(t, "closed on the deck", func() bool { return expired(b, r, id) }) // Hermes waits 5s more
	b.answer(context.Background(), "t", id, "한 번 허용")
	if got.Load() != 1 {
		t.Fatalf("hermes calls: %d", got.Load())
	}

	id2 := offerOne(b, r, time.Now().Add(-time.Second+5*time.Second+30*time.Millisecond))
	soon(t, "second closed on the deck", func() bool { return expired(b, r, id2) })
	b.mu.Lock()
	ap := r.expired[id2]
	ap.hermesEnd = time.Now().Add(-time.Second) // Hermes already gave up
	r.expired[id2] = ap
	b.mu.Unlock()
	b.answer(context.Background(), "t", id2, "한 번 허용")
	if got.Load() != 1 || b.pending[len(b.pending)-1].Text != expiredAnswer {
		t.Fatalf("hermes calls %d, last queued %+v", got.Load(), b.pending[len(b.pending)-1])
	}
}

// Re-offering after a failed delivery keeps Hermes's deadline from the first offer instead of starting a new wait.
func TestReofferKeepsHermesDeadline(t *testing.T) {
	b := New(Config{ApprovalWait: time.Hour})
	offerOne(b, &run{id: "r1", approvals: map[string]approval{}}, time.Now().Add(expireEarly+30*time.Millisecond))
	soon(t, "closed by the first deadline", func() bool { return queued(b, "approval.closed") >= 1 })
	if queued(b, "approval.closed") != 1 {
		t.Fatalf("re-offered approval was not closed by the first deadline: %+v", b.pending)
	}
}

// A failed delivery close to Hermes's deadline is not offered again: the new card would close right away, or before it shows.
func TestFailedDeliveryNearDeadlineIsNotReoffered(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer ts.Close()
	b := New(Config{HermesURL: ts.URL})
	r := &run{id: "r1", approvals: map[string]approval{"ap-1": {choices: map[string]string{"한 번 허용": "once"}, hermesEnd: time.Now().Add(2 * time.Second)}}}
	b.runs["t"] = r
	b.answer(context.Background(), "t", "ap-1", "한 번 허용")
	if len(r.approvals) != 0 || b.pending[len(b.pending)-1].Text != undeliveredAnswer {
		t.Fatalf("approvals %v, last queued %+v", r.approvals, b.pending[len(b.pending)-1])
	}
}

// A new message or cancel in the seconds between the deck closing an approval and Hermes giving up still denies it to Hermes.
func TestDenyReachesApprovalClosedOnDeckOnly(t *testing.T) {
	var denies atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		denies.Add(1)
		w.Write([]byte(`{}`))
	}))
	defer ts.Close()
	b := New(Config{HermesURL: ts.URL})
	r := &run{id: "r1", approvals: map[string]approval{}, expired: map[string]approval{"ap-1": {hermesEnd: time.Now().Add(3 * time.Second)}}}
	if !b.supersedeIfWaiting(r) {
		t.Fatal("a run Hermes still holds on an approval must be taken over, not steered")
	}
	b.denyPending(context.Background(), "t", r)
	if denies.Load() != 1 || queued(b, "approval.closed") != 0 {
		t.Fatalf("denies %d, closed sent %d", denies.Load(), queued(b, "approval.closed"))
	}
}

// With approvals.timeout 0 Hermes denies at once, so no card is shown; the person is told why.
func TestZeroApprovalWaitOffersNoCard(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "config.yaml"), []byte("approvals:\n  timeout: 0\n"), 0o600)
	b := New(Config{HermesHome: home})
	r := &run{id: "r1", approvals: map[string]approval{}}
	if id := offerOne(b, r, time.Time{}); id != "" || queued(b, "approval") != 0 || b.pending[len(b.pending)-1].Text != zeroWaitApproval {
		t.Fatalf("offered %q, queue %+v", id, b.pending)
	}
}

// A clarify Hermes waits on without limit never closes on the deck.
func TestUnlimitedClarifyHasNoTimer(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "config.yaml"), []byte("clarify:\n  timeout: 0\n"), 0o600)
	b := New(Config{HermesHome: home})
	r := &run{id: "r1", approvals: map[string]approval{}}
	b.runs["t"] = r
	b.offerApproval(context.Background(), "t", r, approval{clarify: true}, protocol.AgentMessage{Type: "approval", Task: "t", Question: "which?", Options: []string{"a"}})
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(r.approvals) != 1 {
		t.Fatalf("approvals %v", r.approvals)
	}
	for _, ap := range r.approvals {
		if ap.timer != nil || !ap.hermesEnd.IsZero() {
			t.Fatalf("timer %v, end %v", ap.timer, ap.hermesEnd)
		}
	}
}

// An approval Hermes has already given up on holds nothing: a new message steers the run instead of replacing it.
func TestExpiredPastHermesDeadlineDoesNotSupersede(t *testing.T) {
	b := New(Config{})
	r := &run{id: "r1", approvals: map[string]approval{}, expired: map[string]approval{"ap-1": {hermesEnd: time.Now().Add(-time.Second)}}}
	if b.supersedeIfWaiting(r) || r.superseded {
		t.Fatal("a run Hermes no longer holds on an approval was taken over")
	}
}

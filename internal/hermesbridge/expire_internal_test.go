package hermesbridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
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
	time.Sleep(150 * time.Millisecond)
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
	time.Sleep(100 * time.Millisecond) // closed on the deck; Hermes waits 5s more
	b.answer(context.Background(), "t", id, "한 번 허용")
	if got.Load() != 1 {
		t.Fatalf("hermes calls: %d", got.Load())
	}

	id2 := offerOne(b, r, time.Now().Add(-time.Second+5*time.Second+30*time.Millisecond))
	time.Sleep(100 * time.Millisecond)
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
	time.Sleep(200 * time.Millisecond)
	if queued(b, "approval.closed") != 1 {
		t.Fatalf("re-offered approval was not closed by the first deadline: %+v", b.pending)
	}
}

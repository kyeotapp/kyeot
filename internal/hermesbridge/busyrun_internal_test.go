package hermesbridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

// The server sends no failure notification for a busy run, so the bridge must tell it apart from a real failure.
func TestBusyRunIsToldApartFromAFailure(t *testing.T) {
	b, got := connectedBridge(t, Config{HermesHome: fakeHome(t, time.Now())})
	b.running["job1"] = true
	b.runRoutine(context.Background(), "job1")
	b.routineFailed("job1", time.Now(), "failed", "boom")
	for _, want := range []string{protocol.RunBusy, ""} {
		select {
		case m := <-got:
			if m.Type != "routine.run" || m.OK == nil || *m.OK || m.Reason != want {
				t.Fatalf("want reason %q: %+v", want, m)
			}
		case <-time.After(testlimit.Wait):
			t.Fatal("nothing sent")
		}
	}
}

// The server ignores the outcome of a run older than one it has, so a failed manual run goes after waiting results and is dated by its end.
func TestManualFailureComesLastAndIsDatedByItsEnd(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "hermes")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 0.3\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	b, got := connectedBridge(t, Config{HermesHome: fakeHome(t, time.Now()), HermesBin: bin})
	start := time.Now()
	b.runRoutine(context.Background(), "job1")
	for _, failed := range []bool{false, true} {
		select {
		case m := <-got:
			if m.Type != "routine.run" || (m.OK != nil) != failed {
				t.Fatalf("want failed=%v: %+v", failed, m)
			}
			if failed && m.At < start.Add(300*time.Millisecond).UnixMilli() {
				t.Fatalf("dated %d, started %d", m.At, start.UnixMilli())
			}
		case <-time.After(testlimit.Wait):
			t.Fatal("nothing sent")
		}
	}
}

// connectedBridge is a bridge whose messages arrive on the channel.
func connectedBridge(t *testing.T, cfg Config) (*Bridge, <-chan protocol.AgentMessage) {
	t.Helper()
	got := make(chan protocol.AgentMessage, 8)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			var m protocol.AgentMessage
			if wsjson.Read(r.Context(), c, &m) != nil {
				return
			}
			got <- m
		}
	}))
	t.Cleanup(ts.Close)
	conn, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	b := New(cfg)
	b.conn = conn
	return b, got
}

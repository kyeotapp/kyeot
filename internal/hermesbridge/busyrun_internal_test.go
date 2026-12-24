package hermesbridge

import (
	"context"
	"net/http"
	"net/http/httptest"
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
	got := make(chan protocol.AgentMessage, 2)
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
	defer ts.Close()
	conn, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	b := New(Config{HermesHome: fakeHome(t, time.Now())})
	b.conn = conn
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

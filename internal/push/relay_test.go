package push

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRelaySender(t *testing.T) {
	grant := "g_" + strings.Repeat("a", 22) + "." + strings.Repeat("b", 43)
	for _, status := range []int{200, 400, 401, 410, 429, 502, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body, _ := io.ReadAll(r.Body)
				if r.Method != http.MethodPost || r.URL.Path != "/v1/send" || r.Header.Get("Authorization") != "Bearer "+grant {
					t.Error("unexpected relay request")
				}
				if string(body) != `{"kind":"task.done","data":{"task":"task1","agent":"agent1","screen":"screen1"}}` {
					t.Errorf("body %s", body)
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte(grant))
			}))
			defer ts.Close()
			relay, err := NewRelay(ts.URL)
			if err != nil {
				t.Fatal(err)
			}
			err = relay.Send(context.Background(), Device{Grant: grant}, Notice{Kind: "task.done", TaskID: "task1", AgentID: "agent1", ScreenID: "screen1", Title: "private title", Body: "private reply", ServerID: "private server"})
			if (err == nil) != (status == 200) || errors.Is(err, ErrBadToken) != (status == 401 || status == 410) {
				t.Fatalf("status %d: %v", status, err)
			}
			if err != nil && strings.Contains(err.Error(), grant) {
				t.Fatal("grant leaked")
			}
			if calls.Load() != 1 {
				t.Errorf("calls %d", calls.Load())
			}
		})
	}
}

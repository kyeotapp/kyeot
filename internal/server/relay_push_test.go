package server_test

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/push"
	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

func TestRelayPushIntegration(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusGone} {
		t.Run(http.StatusText(code), func(t *testing.T) { testRelayPushIntegration(t, code) })
	}
}

func testRelayPushIntegration(t *testing.T, terminalStatus int) {
	grantID := strings.Repeat("a", 22)
	grant := "g_" + grantID + "." + strings.Repeat("b", 43)
	sent := make(chan string, 8)
	revoked := make(chan bool, 8)
	var status atomic.Int32
	status.Store(429)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+grant {
			t.Error("wrong relay authorization")
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/send":
			body, _ := io.ReadAll(r.Body)
			sent <- string(body)
			w.WriteHeader(int(status.Load()))
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/grants/"+grantID:
			revoked <- true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected relay path")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()
	relay, err := push.NewRelay(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "relay.db")
	h := decktest.NewWith(t, func(o *server.Options) { o.Push = relay; o.Version = "0.1.22"; o.DBPath = path })
	var v struct {
		Features  []string
		PushRelay string
	}
	if s := h.API("GET", "/version", nil, &v); s != 200 || v.PushRelay != ts.URL || !slices.Contains(v.Features, "push.relay") {
		t.Fatalf("version status %d, %+v", s, v)
	}
	if s := h.API("POST", "/api/devices", map[string]string{"token": iosToken, "platform": "ios", "env": "sandbox"}, nil); s != 400 {
		t.Fatalf("raw token accepted: %d", s)
	}
	register := func() string {
		var out struct{ DeviceID string }
		if s := h.API("POST", "/api/devices", map[string]string{"relay_grant": grant}, &out); s != 200 || len(out.DeviceID) != 32 {
			t.Fatalf("registration %d", s)
		}
		return out.DeviceID
	}
	id := register()
	if register() != id {
		t.Fatal("registration changed device id")
	}
	member := invite(t, h, "member")
	if s := h.APIAs(member, "POST", "/api/devices", map[string]string{"relay_grant": grant}, nil); s != 409 {
		t.Fatalf("cross-owner registration %d", s)
	}
	if s := h.APIAs(member, "DELETE", "/api/devices/relay/"+grantID, nil, nil); s != 204 {
		t.Fatalf("foreign delete %d", s)
	}
	a := h.CreateAgent("private agent")
	agent := h.StartFakeAgent(a.Token)
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rowCount := func() int {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM devices WHERE relay_grant=?`, grant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i, s := range []int{429, 503, terminalStatus} {
		status.Store(int32(s))
		task := []string{"task-a", "task-b", "task-c"}[i]
		openTask(agent, task, "private reply")
		agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: task, Result: "done"})
		select {
		case body := <-sent:
			if !strings.Contains(body, `"kind":"task.done"`) || strings.Contains(body, "private") || strings.Contains(body, grant) {
				t.Errorf("relay body %s", body)
			}
		case <-time.After(testlimit.Wait):
			t.Fatal("relay send missing")
		}
		if s != terminalStatus && rowCount() != 1 {
			t.Fatal("transient error removed row")
		}
	}
	for deadline := time.Now().Add(testlimit.Wait); rowCount() != 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("invalid grant not removed")
		}
	}
	select {
	case <-revoked:
	case <-time.After(testlimit.Wait):
		t.Fatal("remote revocation not attempted")
	}
	var rejected struct{ Error string }
	if status := h.API("POST", "/api/devices", map[string]string{"relay_grant": grant}, &rejected); status != 409 || rejected.Error != "revoked_grant" {
		t.Fatalf("revoked grant registration status %d error %q", status, rejected.Error)
	}
}

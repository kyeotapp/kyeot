package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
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

// Plan D: a phone that sent relay_key gets the text sealed under it, with a counter that only goes up. The relay sees ciphertext only.
func TestRelayPushSealsWithThePhoneKey(t *testing.T) {
	grantID := strings.Repeat("c", 22)
	grant := "g_" + grantID + "." + strings.Repeat("d", 43)
	key := strings.Repeat("A", 42) + "E" // 32 bytes, base64url
	sent := make(chan string, 8)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/send" {
			body, _ := io.ReadAll(r.Body)
			sent <- string(body)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()
	relay, err := push.NewRelay(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sealed.db")
	h := decktest.NewWith(t, func(o *server.Options) { o.Push = relay; o.Version = "0.1.22"; o.DBPath = path })
	var v struct{ Features []string }
	if s := h.API("GET", "/version", nil, &v); s != 200 || !slices.Contains(v.Features, "push.relay.sealed") {
		t.Fatalf("version %d %v", s, v.Features)
	}
	for _, bad := range []string{"short", key + "A", strings.Repeat("+", 43)} {
		if s := h.API("POST", "/api/devices", map[string]string{"relay_grant": grant, "relay_key": bad}, nil); s != 400 {
			t.Fatalf("bad relay_key %q: %d", bad, s)
		}
	}
	if s := h.API("POST", "/api/devices", map[string]string{"relay_grant": grant, "relay_key": key}, nil); s != 200 {
		t.Fatalf("registration %d", s)
	}
	a := h.CreateAgent("모카")
	agent := h.StartFakeAgent(a.Token)
	next := func(task string) push.Sealed {
		openTask(agent, task, "private reply "+task)
		agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: task, Result: "done"})
		select {
		case body := <-sent:
			var req struct{ Kind, Enc string }
			if err := json.Unmarshal([]byte(body), &req); err != nil || strings.Contains(body, "private") || strings.Contains(body, key) {
				t.Fatalf("relay body %s", body)
			}
			p, err := push.Open(push.ParseRelayKey(key), grantID, req.Kind, req.Enc)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			return p
		case <-time.After(testlimit.Wait):
			t.Fatal("relay send missing")
		}
		return push.Sealed{}
	}
	before := time.Now().UnixMilli()
	p1 := next("task-1")
	if p1.Text != "private reply task-1" || p1.From != "모카" || p1.Ctr < before {
		t.Fatalf("first %+v (counter starts at the clock in ms, %d)", p1, before)
	}
	// re-registering (every foreground) keeps the counter going
	if s := h.API("POST", "/api/devices", map[string]string{"relay_grant": grant, "relay_key": key}, nil); s != 200 {
		t.Fatalf("re-registration %d", s)
	}
	p2 := next("task-2")
	if p2.Ctr <= p1.Ctr {
		t.Fatalf("second %+v after %d", p2, p1.Ctr)
	}
	// a DB restored from an older backup holds a lower counter; the next one still passes what the phone has seen
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE devices SET relay_ctr = 5 WHERE relay_grant = ?`, grant); err != nil {
		t.Fatal(err)
	}
	if p3 := next("task-r"); p3.Ctr <= p2.Ctr {
		t.Fatalf("after restore %d, phone saw %d", p3.Ctr, p2.Ctr)
	}
	// a registration without relay_key (the phone could not read its keychain) keeps the stored key
	if s := h.API("POST", "/api/devices", map[string]string{"relay_grant": grant}, nil); s != 200 {
		t.Fatalf("registration without key %d", s)
	}
	if p := next("task-k"); p.Text != "private reply task-k" {
		t.Fatalf("kept key %+v", p)
	}
	// the sealed text the server words itself follows the phone's language
	if s := h.API("POST", "/api/devices", map[string]string{"relay_grant": grant, "lang": "en"}, nil); s != 200 {
		t.Fatalf("registration with lang %d", s)
	}
	agent.Send(context.Background(), protocol.AgentMessage{Type: "routine.run", Routine: "r1", RoutineName: "Coins", Run: "1", Text: "boom", OK: new(bool)})
	select {
	case body := <-sent:
		var req struct{ Kind, Enc string }
		json.Unmarshal([]byte(body), &req)
		if p, err := push.Open(push.ParseRelayKey(key), grantID, req.Kind, req.Enc); err != nil || p.Text != "Coins failed" || p.From != "모카" {
			t.Fatalf("sealed failure in English: %+v %v", p, err)
		}
	case <-time.After(testlimit.Wait):
		t.Fatal("relay send missing")
	}
	// an explicit empty key clears it: the fixed text again
	if s := h.API("POST", "/api/devices", map[string]string{"relay_grant": grant, "relay_key": ""}, nil); s != 200 {
		t.Fatalf("registration clearing the key %d", s)
	}
	openTask(agent, "task-3", "private reply")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "task-3", Result: "done"})
	select {
	case body := <-sent:
		if strings.Contains(body, "enc") {
			t.Fatalf("sealed without a key: %s", body)
		}
	case <-time.After(testlimit.Wait):
		t.Fatal("relay send missing")
	}
}

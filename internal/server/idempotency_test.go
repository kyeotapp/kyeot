package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
)

type keyed struct {
	status   int
	replayed bool
	body     []byte
}

func sendKeyed(t *testing.T, h *decktest.Harness, token, method, path, key string, body any) keyed {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.URL+path, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return keyed{res.StatusCode, res.Header.Get("Idempotent-Replayed") == "true", out}
}

func taskCount(t *testing.T, h *decktest.Harness) int {
	t.Helper()
	var tasks []protocol.Task
	if s := h.API("GET", "/api/tasks", nil, &tasks); s != http.StatusOK {
		t.Fatalf("tasks: %d", s)
	}
	return len(tasks)
}

func onlineAgent(t *testing.T, h *decktest.Harness) string {
	t.Helper()
	c := h.CreateAgent("idem")
	cl := h.ConnectClient()
	h.StartFakeAgent(c.Token)
	h.WaitFor(cl, "agent online", decktest.AgentState(c.Agent.ID, "idle"))
	return c.Agent.ID
}

func TestIdempotencyKeySameKeyStartsOneTask(t *testing.T) {
	h := decktest.New(t)
	agent := onlineAgent(t, h)
	body := map[string]any{"agentId": agent, "text": "hello"}
	first := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body)
	again := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-1", body)
	if first.status != http.StatusCreated || first.replayed {
		t.Fatalf("first: %d replayed=%v %s", first.status, first.replayed, first.body)
	}
	if again.status != http.StatusCreated || !again.replayed || !bytes.Equal(first.body, again.body) {
		t.Fatalf("repeat must return the first response: %d replayed=%v %s", again.status, again.replayed, again.body)
	}
	if n := taskCount(t, h); n != 1 {
		t.Fatalf("tasks: %d, want 1", n)
	}
}

func TestIdempotencyKeyMissingRunsEveryTime(t *testing.T) {
	h := decktest.New(t)
	agent := onlineAgent(t, h)
	body := map[string]any{"agentId": agent, "text": "hello"}
	for range 2 {
		if r := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "", body); r.status != http.StatusCreated || r.replayed {
			t.Fatalf("no key: %d replayed=%v", r.status, r.replayed)
		}
	}
	if n := taskCount(t, h); n != 2 {
		t.Fatalf("old apps without a key: tasks %d, want 2", n)
	}
}

func TestIdempotencyKeyOtherBodyRefused(t *testing.T) {
	h := decktest.New(t)
	agent := onlineAgent(t, h)
	sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-2", map[string]any{"agentId": agent, "text": "one"})
	if r := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-2", map[string]any{"agentId": agent, "text": "two"}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("other body: %d, want 422", r.status)
	}
	if r := sendKeyed(t, h, decktest.OwnerToken, "PATCH", "/api/me", "k-2", map[string]any{"agentId": agent, "text": "one"}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("other path: %d, want 422", r.status)
	}
	if n := taskCount(t, h); n != 1 {
		t.Fatalf("tasks: %d, want 1", n)
	}
}

func TestIdempotencyKeyScopedToPerson(t *testing.T) {
	h := decktest.New(t)
	other := invite(t, h, "B")
	body := map[string]any{"name": "Same"}
	mine := sendKeyed(t, h, decktest.OwnerToken, "PATCH", "/api/me", "shared", body)
	theirs := sendKeyed(t, h, other, "PATCH", "/api/me", "shared", body)
	if theirs.replayed || theirs.status != http.StatusOK {
		t.Fatalf("another person's key replayed: %d replayed=%v", theirs.status, theirs.replayed)
	}
	var a, b struct{ OwnerID string }
	json.Unmarshal(mine.body, &a)
	json.Unmarshal(theirs.body, &b)
	if a.OwnerID == "" || a.OwnerID == b.OwnerID {
		t.Fatalf("B got A's answer: %s vs %s", mine.body, theirs.body)
	}
}

func TestIdempotencyKeyRejectedForms(t *testing.T) {
	h := decktest.New(t)
	for _, key := range []string{"has space", string(bytes.Repeat([]byte("a"), 256)), "한글"} {
		if r := sendKeyed(t, h, decktest.OwnerToken, "PATCH", "/api/me", key, map[string]any{"name": "X"}); r.status != http.StatusBadRequest {
			t.Fatalf("key %.10q: %d, want 400", key, r.status)
		}
	}
	if r := sendKeyed(t, h, "wrong-token", "PATCH", "/api/me", "k", map[string]any{"name": "X"}); r.status != http.StatusUnauthorized {
		t.Fatalf("no owner: %d", r.status)
	}
}

func TestIdempotencyKeyRejectionKept(t *testing.T) {
	h := decktest.New(t)
	body := map[string]any{"agentId": "nope", "text": "x"}
	first := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-4xx", body)
	again := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/tasks", "k-4xx", body)
	if first.status < 400 || first.status >= 500 || again.status != first.status || !again.replayed {
		t.Fatalf("4xx must be kept: %d then %d replayed=%v", first.status, again.status, again.replayed)
	}
}

func TestIdempotencyFeatureAndCORS(t *testing.T) {
	origin := decktest.AllowedOrigin
	h := decktest.New(t)
	if !slices.Contains(server.Features, "requests.idempotency") {
		t.Fatal("feature name missing")
	}
	req, _ := http.NewRequest("OPTIONS", h.URL+"/api/tasks", nil)
	req.Header.Set("Origin", origin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := res.Header.Get("Access-Control-Allow-Headers"); !bytes.Contains([]byte(got), []byte("Idempotency-Key")) {
		t.Fatalf("web build cannot send the key: %q", got)
	}
}

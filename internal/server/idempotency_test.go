package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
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

// Responses carrying a token or a code are not kept: the table and its backups would hold live credentials.
func TestIdempotencyKeepsNoSecrets(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "k.db")
	h := decktest.NewWith(t, func(o *server.Options) { o.DBPath = dbPath })
	var created struct {
		Agent protocol.Agent `json:"agent"`
		Token string         `json:"token"`
	}
	call := func(method, path, key string, body any, out any) keyed {
		t.Helper()
		r := sendKeyed(t, h, decktest.OwnerToken, method, path, key, body)
		if r.status >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
		if out != nil {
			json.Unmarshal(r.body, out)
		}
		return r
	}
	call("POST", "/api/agents", "s-agent", map[string]string{"name": "secret"}, &created)
	id := created.Agent.ID
	var tok, pair, invite, roomInvite, restore struct{ Token, Code string }
	call("POST", "/api/agents/"+id+"/token", "s-token", nil, &tok)
	call("POST", "/api/agents/"+id+"/pair", "s-pair", nil, &pair)
	call("POST", "/api/owners/invite", "s-invite", nil, &invite)
	var room struct{ ID string }
	call("POST", "/api/rooms", "s-room", map[string]string{"name": "r", "agentId": id}, &room)
	call("POST", "/api/rooms/"+room.ID+"/invite", "s-room-invite", nil, &roomInvite)
	call("DELETE", "/api/agents/"+id, "s-unlink", nil, nil)
	call("POST", "/api/agents/"+id+"/restore", "s-restore", nil, &restore)
	req, _ := http.NewRequest("POST", h.URL+"/api/uploads?name=a.txt", strings.NewReader("hello"))
	req.Header.Set("Authorization", "Bearer "+decktest.OwnerToken)
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Idempotency-Key", "s-upload")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var up struct{ ID, URL string }
	json.NewDecoder(res.Body).Decode(&up)
	res.Body.Close()
	var posted struct {
		Attachments []struct{ URL string } `json:"attachments"`
	}
	call("POST", "/api/rooms/"+room.ID+"/messages", "s-post", map[string]any{"text": "file", "ask": false, "attachments": []string{up.ID}}, &posted)
	sig := func(u string) string {
		if _, v, ok := strings.Cut(u, "sig="); ok {
			return v
		}
		return ""
	}
	var postedURL string
	if len(posted.Attachments) == 1 {
		postedURL = posted.Attachments[0].URL
	}
	secrets := []string{created.Token, tok.Token, pair.Code, invite.Code, roomInvite.Code, restore.Code, sig(up.URL), sig(postedURL)}
	for i, v := range secrets {
		if v == "" {
			t.Fatalf("secret %d missing", i)
		}
	}
	if rows := rowsContaining(t, dbPath, secrets...); len(rows) > 0 {
		t.Fatalf("secrets kept in the DB: %v", rows)
	}
	again := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/agents", "s-agent", map[string]string{"name": "secret"})
	if again.status != http.StatusConflict || !bytes.Contains(again.body, []byte("request already done")) {
		t.Fatalf("repeat of a secret response: %d %s", again.status, again.body)
	}
	var agents []protocol.Agent
	h.API("GET", "/api/agents", nil, &agents)
	if len(agents) != 1 {
		t.Fatalf("agents: %d, want 1", len(agents))
	}
}

func idemRowsOf(t *testing.T, dbPath, owner string) []string {
	t.Helper()
	var out []string
	for _, r := range rowsContaining(t, dbPath, owner) {
		if strings.HasPrefix(r, "idempotency_keys:") {
			out = append(out, r)
		}
	}
	return out
}

func TestIdempotencyKeysLeaveWithAccount(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "k.db")
	h := decktest.NewWith(t, func(o *server.Options) { o.DBPath = dbPath })
	tok := invite(t, h, "leaver")
	var me struct{ OwnerID string }
	h.APIAs(tok, "GET", "/api/me", nil, &me)
	if r := sendKeyed(t, h, tok, "PATCH", "/api/me", "l-1", map[string]string{"name": "leaver two"}); r.status != http.StatusOK {
		t.Fatalf("rename: %d", r.status)
	}
	if rows := idemRowsOf(t, dbPath, me.OwnerID); len(rows) != 1 {
		t.Fatalf("before delete: %v", rows)
	}
	if r := sendKeyed(t, h, tok, "DELETE", "/api/me", "l-2", nil); r.status != http.StatusNoContent {
		t.Fatalf("delete: %d", r.status)
	}
	if rows := idemRowsOf(t, dbPath, me.OwnerID); len(rows) > 0 {
		t.Fatalf("a deleted person's responses are kept: %v", rows)
	}
}

func TestIdempotencyKeysLeaveWithHandover(t *testing.T) {
	h, dbPath, _ := handoverHarness(t)
	var me struct{ OwnerID string }
	h.API("GET", "/api/me", nil, &me)
	sendKeyed(t, h, decktest.OwnerToken, "PATCH", "/api/me", "h-1", map[string]string{"name": "old owner"})
	heirTok := invite(t, h, "heir")
	var heir struct{ OwnerID string }
	h.APIAs(heirTok, "GET", "/api/me", nil, &heir)
	if r := sendKeyed(t, h, decktest.OwnerToken, "POST", "/api/owner/handover", "h-2", map[string]string{"heirId": heir.OwnerID, "confirm": "지우기"}); r.status != http.StatusNoContent {
		t.Fatalf("handover: %d %s", r.status, r.body)
	}
	if rows := idemRowsOf(t, dbPath, me.OwnerID); len(rows) > 0 {
		t.Fatalf("the old owner's responses are kept: %v", rows)
	}
}

func TestIdempotencyKeysLeaveWithRevoke(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "k.db")
	h := decktest.NewWith(t, func(o *server.Options) { o.DBPath = dbPath })
	tok := invite(t, h, "revoked")
	var me struct{ OwnerID string }
	h.APIAs(tok, "GET", "/api/me", nil, &me)
	sendKeyed(t, h, tok, "PATCH", "/api/me", "r-1", map[string]string{"name": "revoked two"})
	if rows := idemRowsOf(t, dbPath, me.OwnerID); len(rows) != 1 {
		t.Fatalf("before revoke: %v", rows)
	}
	if s := h.API("DELETE", "/api/owners/"+me.OwnerID, nil, nil); s >= 300 {
		t.Fatalf("revoke: %d", s)
	}
	if rows := idemRowsOf(t, dbPath, me.OwnerID); len(rows) > 0 {
		t.Fatalf("a removed person's responses are kept: %v", rows)
	}
}

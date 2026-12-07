package hermesbridge_test

import (
	"net/http"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

// Only a provider authentication error marks the model as failed; other run failures leave the last status alone.
func TestBridgeMarksModelAuthOnlyForAuthFailures(t *testing.T) {
	h := decktest.New(t)
	_, hermesURL := newFakeHermes(t)
	c := h.ConnectClient()
	agent := startBridge(t, h, hermesURL, hermesKey)
	h.WaitFor(c, "idle", decktest.AgentState(agent.Agent.ID, "idle"))

	modelAuth := func() string {
		t.Helper()
		var agents []protocol.Agent
		if status := h.API("GET", "/api/agents", nil, &agents); status != http.StatusOK {
			t.Fatalf("GET /api/agents: %d", status)
		}
		for _, a := range agents {
			if a.ID == agent.Agent.ID && a.Info != nil {
				return a.Info.ModelAuth
			}
		}
		return ""
	}
	run := func(text, state string) {
		t.Helper()
		var task protocol.Task
		h.API("POST", "/api/tasks", map[string]string{"agentId": agent.Agent.ID, "text": text}, &task)
		h.WaitFor(c, text, decktest.TaskState(task.ID, state))
	}

	steps := []struct {
		text, state, want string
	}{
		{"fail with: HTTP 500: upstream unavailable", "failed", ""},
		{"any job", "done", "ok"},
		{"fail with: Error code: 429 - rate limit exceeded", "failed", "ok"},
		{"fail with: request timed out after 60s", "failed", "ok"},
		{"fail with: 403 Forbidden: unauthorized region", "failed", "ok"},
		{"fail with: the tool said unauthorized", "failed", "ok"},
		{"fail with: fetch https://api.example.com: 401 Unauthorized", "failed", "ok"},
		{"fail with: Error code: 429 - too many requests for this api key", "failed", "ok"},
		{"fail with: Error code: 401 - {'type': 'authentication_error', 'message': 'invalid bearer token'}", "failed", "failed"},
		{"any job", "done", "ok"},
		{"fail with: Error code: 401 - {'type': 'error', 'error': {'type': 'authentication_error', 'message': 'invalid x-api-key'}}", "failed", "failed"},
		{"fail with: Error code: 429 - rate limit exceeded", "failed", "failed"},
		{"any job", "done", "ok"},
		{"fail with: Error code: 401 - {'error': {'message': 'Incorrect API key provided', 'code': 'invalid_api_key'}}", "failed", "failed"},
	}
	for _, s := range steps {
		run(s.text, s.state)
		if got := modelAuth(); got != s.want {
			t.Fatalf("after %q: modelAuth = %q, want %q", s.text, got, s.want)
		}
	}
}

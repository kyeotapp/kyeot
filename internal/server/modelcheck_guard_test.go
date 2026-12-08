package server_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"
	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/fakeagent"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

// checkAgent connects an agent that declares the given features and waits until the screen sees them.
func checkAgent(t *testing.T, h *decktest.Harness, screen *decktest.Client, name string, features []string) (decktest.Created, *fakeagent.Agent) {
	t.Helper()
	created := h.CreateAgent(name)
	ctx, cancel := context.WithTimeout(context.Background(), decktest.WaitLimit)
	defer cancel()
	a, err := fakeagent.Dial(ctx, h.URL, created.Token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Conn.CloseNow() })
	if err := a.Send(ctx, protocol.AgentMessage{Type: "hello", Kind: "test", Features: features}); err != nil {
		t.Fatal(err)
	}
	h.WaitFor(screen, name+" features", func(m protocol.ClientMessage) bool {
		return m.Agent != nil && m.Agent.ID == created.Agent.ID && slices.Contains(m.Agent.Features, protocol.FeatureDeclared)
	})
	return created, a
}

// nextCheck reads the agent connection until a model.check arrives.
func nextCheck(t *testing.T, a *fakeagent.Agent) <-chan string {
	got := make(chan string, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), decktest.WaitLimit)
		defer cancel()
		for {
			var msg protocol.ServerMessage
			if err := wsjson.Read(ctx, a.Conn, &msg); err != nil {
				close(got)
				return
			}
			if msg.Type == "model.check" {
				got <- msg.Req
				return
			}
		}
	}()
	return got
}

func storedModelAuth(t *testing.T, h *decktest.Harness, id string) string {
	t.Helper()
	var agents []protocol.Agent
	h.API("GET", "/api/agents", nil, &agents)
	for _, a := range agents {
		if a.ID == id && a.Info != nil {
			return a.Info.ModelAuth
		}
	}
	return ""
}

func TestModelCheckOnlyForItsOwnerAndOnlyWithTheFeature(t *testing.T) {
	h := decktest.New(t)
	screen := h.ConnectClient()
	can, _ := checkAgent(t, h, screen, "Can", []string{protocol.FeatureModelCheck})
	cannot, _ := checkAgent(t, h, screen, "Cannot", []string{protocol.FeatureCosts})
	path := func(id string) string { return "/api/agents/" + id + "/model-check" }

	if s := h.APIAs(invite(t, h, "Bob"), "POST", path(can.Agent.ID), nil, nil); s != http.StatusNotFound {
		t.Fatalf("another owner: %d, want 404", s)
	}
	if s := h.APIAs(can.Token, "POST", path(can.Agent.ID), nil, nil); s != http.StatusUnauthorized {
		t.Fatalf("agent token: %d, want 401", s)
	}
	if s := h.APIAs("", "POST", path(can.Agent.ID), nil, nil); s != http.StatusUnauthorized {
		t.Fatalf("no token: %d, want 401", s)
	}
	if s := h.API("POST", path("no-such-agent"), nil, nil); s != http.StatusNotFound {
		t.Fatalf("missing agent: %d, want 404", s)
	}
	if s := h.API("POST", path(cannot.Agent.ID), nil, nil); s != http.StatusConflict {
		t.Fatalf("agent without model.check: %d, want 409", s)
	}
}

func TestModelCheckOneAtATimeAndOnlyItsOwnAnswer(t *testing.T) {
	h := decktest.New(t)
	screen := h.ConnectClient()
	created, a := checkAgent(t, h, screen, "Agent", []string{protocol.FeatureModelCheck})
	ctx, cancel := context.WithTimeout(context.Background(), decktest.WaitLimit)
	defer cancel()
	a.Send(ctx, protocol.AgentMessage{Type: "model.auth", Result: "failed"})
	h.WaitFor(screen, "failed", func(m protocol.ClientMessage) bool {
		return m.Agent != nil && m.Agent.Info != nil && m.Agent.Info.ModelAuth == "failed"
	})
	path := "/api/agents/" + created.Agent.ID + "/model-check"

	reqs := nextCheck(t, a)
	first := make(chan string, 1)
	go func() {
		var out map[string]string
		h.API("POST", path, nil, &out)
		first <- out["result"]
	}()
	req, ok := <-reqs
	if !ok || req == "" {
		t.Fatal("agent got no model.check")
	}
	if s := h.API("POST", path, nil, nil); s != http.StatusConflict {
		t.Fatalf("second check while one runs: %d, want 409", s)
	}
	a.Send(ctx, protocol.AgentMessage{Type: "model.auth", Req: "someone-elses", Result: "ok"})
	select {
	case got := <-first:
		t.Fatalf("an answer to another request ended the check: %q", got)
	case <-time.After(300 * time.Millisecond): // quiet: nothing must arrive
	}
	if got := storedModelAuth(t, h, created.Agent.ID); got != "failed" {
		t.Fatalf("an answer to another request changed the state: %q", got)
	}
	a.Send(ctx, protocol.AgentMessage{Type: "model.auth", Req: req, Result: "unknown"})
	if got := <-first; got != "unknown" {
		t.Fatalf("check result: %q, want unknown", got)
	}
}

func TestModelCheckUnreadableAnswerEndsAtOnce(t *testing.T) {
	h := decktest.New(t)
	screen := h.ConnectClient()
	created, a := checkAgent(t, h, screen, "Agent", []string{protocol.FeatureModelCheck})
	ctx, cancel := context.WithTimeout(context.Background(), decktest.WaitLimit)
	defer cancel()
	reqs := nextCheck(t, a)
	done := make(chan string, 1)
	start := time.Now()
	go func() {
		var out map[string]string
		h.API("POST", "/api/agents/"+created.Agent.ID+"/model-check", nil, &out)
		done <- out["result"]
	}()
	req := <-reqs
	a.Send(ctx, protocol.AgentMessage{Type: "model.auth", Req: req, Result: "maybe"})
	if got := <-done; got != "unknown" {
		t.Fatalf("result: %q, want unknown", got)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("waited %v for an answer it already had", d)
	}
}

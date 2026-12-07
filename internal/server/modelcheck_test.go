package server_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/coder/websocket/wsjson"
	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/fakeagent"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

func TestModelCheckReadsLastFailureAndClearsAfterSuccessfulProbe(t *testing.T) {
	h := decktest.New(t)
	created := h.CreateAgent("Agent")
	screen := h.ConnectClient()
	ctx, cancel := context.WithTimeout(context.Background(), decktest.WaitLimit)
	defer cancel()
	a, err := fakeagent.Dial(ctx, h.URL, created.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Conn.CloseNow()

	send := func(m protocol.AgentMessage) {
		t.Helper()
		if err := a.Send(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	hello := protocol.AgentMessage{Type: "hello", Kind: "Hermes", Features: []string{protocol.FeatureModelCheck}}
	send(hello)
	h.WaitFor(screen, "model check support", func(m protocol.ClientMessage) bool {
		return m.Agent != nil && slices.Contains(m.Agent.Features, protocol.FeatureModelCheck)
	})
	send(protocol.AgentMessage{Type: "model.auth", Result: "failed"})
	h.WaitFor(screen, "auth failure", func(m protocol.ClientMessage) bool {
		return m.Agent != nil && m.Agent.Info != nil && m.Agent.Info.ModelAuth == "failed"
	})
	hello.Version = "test"
	send(hello)
	h.WaitFor(screen, "updated hello", func(m protocol.ClientMessage) bool {
		return m.Agent != nil && m.Agent.Info != nil && m.Agent.Info.Version == "test"
	})
	assertStatus := func(want string) {
		t.Helper()
		var agents []protocol.Agent
		status := h.API("GET", "/api/agents", nil, &agents)
		if status != http.StatusOK || len(agents) != 1 || agents[0].Info == nil || agents[0].Info.ModelAuth != want {
			t.Fatalf("GET /api/agents: %d %+v, want modelAuth %q", status, agents, want)
		}
	}
	assertStatus("failed")

	path := "/api/agents/" + created.Agent.ID + "/model-check"
	for _, want := range []string{"unknown", "ok"} {
		spec := make(chan error, 1)
		go func() {
			var msg protocol.ServerMessage
			for {
				if err := wsjson.Read(ctx, a.Conn, &msg); err != nil {
					spec <- err
					return
				}
				if msg.Type == "model.check" {
					break
				}
			}
			if msg.Req == "" {
				spec <- fmt.Errorf("model.check has no request ID")
				return
			}
			spec <- a.Send(ctx, protocol.AgentMessage{Type: "model.auth", Req: msg.Req, Result: want})
		}()
		var response map[string]string
		if status := h.API("POST", path, nil, &response); status != http.StatusOK || response["result"] != want {
			t.Fatalf("check model: %d %+v, want %q", status, response, want)
		}
		if err := <-spec; err != nil {
			t.Fatal(err)
		}
		if want == "unknown" {
			assertStatus("failed")
		}
	}
	assertStatus("ok")
}

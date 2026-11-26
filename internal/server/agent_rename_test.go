package server_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
)

func TestAgentRename(t *testing.T) {
	h := decktest.New(t)
	if !slices.Contains(server.Features, "agent.rename") {
		t.Fatal("Features lacks agent.rename")
	}
	a := h.CreateAgent("Old name")
	c := h.ConnectClient()
	path := "/api/agents/" + a.Agent.ID + "/name"

	var got protocol.Agent
	if s := h.API("PUT", path, map[string]string{"name": "  New\tname  "}, &got); s != http.StatusOK || got.Name != "New name" {
		t.Fatalf("rename: %d %q", s, got.Name)
	}
	h.WaitFor(c, "renamed", func(m protocol.ClientMessage) bool {
		return m.Type == "agent" && m.Agent.ID == a.Agent.ID && m.Agent.Name == "New name"
	})
	var agents []protocol.Agent
	h.API("GET", "/api/agents", nil, &agents)
	if len(agents) != 1 || agents[0].Name != "New name" {
		t.Fatalf("list after rename: %+v", agents)
	}

	if s := h.API("PUT", path, map[string]string{"name": strings.Repeat("가", 40)}, &got); s != http.StatusOK || len([]rune(got.Name)) != 32 {
		t.Fatalf("long name is clipped like create: %d %d", s, len([]rune(got.Name)))
	}
	for _, body := range []map[string]any{{"name": "   "}, {"name": "\u202e"}, {}, {"name": 3}} {
		if s := h.API("PUT", path, body, nil); s != http.StatusBadRequest {
			t.Fatalf("bad %v: %d", body, s)
		}
	}

	tok2 := invite(t, h, "Bob")
	if s := h.APIAs(tok2, "PUT", path, map[string]string{"name": "Mine now"}, nil); s != http.StatusNotFound {
		t.Fatalf("someone else's agent: %d", s)
	}
	if s := h.API("PUT", "/api/agents/nope/name", map[string]string{"name": "x"}, nil); s != http.StatusNotFound {
		t.Fatalf("unknown agent: %d", s)
	}
	if s := h.API("DELETE", "/api/agents/"+a.Agent.ID, nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete: %d", s)
	}
	if s := h.API("PUT", path, map[string]string{"name": "Ghost"}, nil); s != http.StatusNotFound {
		t.Fatalf("deleted agent: %d", s)
	}
}

func TestAgentRenameSurvivesHello(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Before")
	c := h.ConnectClient()
	if s := h.API("PUT", "/api/agents/"+a.Agent.ID+"/name", map[string]string{"name": "Picked"}, nil); s != http.StatusOK {
		t.Fatalf("rename: %d", s)
	}
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))
	agent.Send(context.Background(), protocol.AgentMessage{Type: "hello", Kind: "Test", Name: "Agent says"})
	h.WaitFor(c, "hello", func(m protocol.ClientMessage) bool {
		return m.Type == "agent" && m.Agent.ID == a.Agent.ID && m.Agent.Info != nil && m.Agent.Info.Kind == "Test"
	})
	var agents []protocol.Agent
	h.API("GET", "/api/agents", nil, &agents)
	if len(agents) != 1 || agents[0].Name != "Picked" {
		t.Fatalf("hello must not overwrite the name: %+v", agents)
	}
}

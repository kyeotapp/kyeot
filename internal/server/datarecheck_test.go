package server_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

// Old-shape bundle: missing list keys reach the agent but not the app, and screen changes recompute the stored warnings.
func TestShapeWarningsFollowScreenChanges(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()

	old := json.RawMessage(`{"version":1,"id":"reading","title":"Reading","icon":"newspaper","blocks":[{"type":"list","items":{"$data":"reading.today"}},{"type":"list","items":{"$data":"reading.saved"}}]}`)
	h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens", old, nil)
	if ack := putData(t, agent, agent.Acks, "reading", map[string]any{"today": []map[string]string{{"title": "A"}}, "saved": []map[string]string{{"title": "B"}}}); !okAck(ack) || ack.Reason != "" {
		t.Fatalf("matching shape is quiet: %+v", ack)
	}

	// The person applies a new version that reads picks, rules and a number.
	next := json.RawMessage(`{"version":1,"id":"reading","title":"Reading","icon":"newspaper","blocks":[{"type":"list","items":{"$data":"reading.picks"}},{"type":"list","items":{"$data":"reading.saved"}},{"type":"stat","label":"n","value":{"$data":"reading.count"}}]}`)
	h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens", next, nil)
	var ui uiState
	h.API("GET", "/api/agents/"+a.Agent.ID+"/ui", nil, &ui)
	if w := ui.Data["reading"].Warnings; len(w) != 1 || w[0].Path != "reading.count" {
		t.Fatalf("after the screen change the app gets only the non-list warning: %+v", w)
	}

	// The agent puts the same screen: its ack names the missing list key too.
	agent.Send(ctx, map[string]any{"type": "ui.put", "screen": next})
	ack := recv(t, agent.Acks)
	if !okAck(ack) || !strings.Contains(ack.Reason, "`reading.picks`") || !strings.Contains(ack.Reason, "`reading.count`") {
		t.Fatalf("ui.put ack carries the bundle warnings of that screen: %+v", ack)
	}
	if ack := putData(t, agent, agent.Acks, "reading", map[string]any{"saved": []map[string]string{{"title": "B"}}}); !okAck(ack) || !strings.Contains(ack.Reason, "`reading.picks`") {
		t.Fatalf("data.put still tells the agent about the missing list key: %+v", ack)
	}

	// Removing the screen clears what no screen reads any more.
	h.API("DELETE", "/api/agents/"+a.Agent.ID+"/ui/screens/reading", nil, nil)
	ui = uiState{}
	h.API("GET", "/api/agents/"+a.Agent.ID+"/ui", nil, &ui)
	if w := ui.Data["reading"].Warnings; len(w) != 0 {
		t.Fatalf("no screen reads the bundle, no warning: %+v", w)
	}
}

// The ui.put ack names only the bundle warnings of the screen being put.
func TestUIPutAckKeepsOnlyItsScreen(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()
	other := json.RawMessage(`{"version":1,"id":"other","title":"Other","icon":"newspaper","blocks":[{"type":"stat","label":"n","value":{"$data":"x.count"}}]}`)
	mine := json.RawMessage(`{"version":1,"id":"mine","title":"Mine","icon":"newspaper","blocks":[{"type":"stat","label":"n","value":{"$data":"y.count"}}]}`)
	h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens", other, nil)
	putData(t, agent, agent.Acks, "x", map[string]any{"total": 1})
	putData(t, agent, agent.Acks, "y", map[string]any{"total": 1})
	agent.Send(ctx, map[string]any{"type": "ui.put", "screen": mine})
	ack := recv(t, agent.Acks)
	if !okAck(ack) || !strings.Contains(ack.Reason, "`y.count`") || strings.Contains(ack.Reason, "`x.count`") {
		t.Fatalf("ack names its own screen's warnings only: %+v", ack)
	}
}

// A new part revision changes what the screen reads, so the stored warnings follow it.
func TestPartPutRechecksWarnings(t *testing.T) {
	r := newPartsRig(t)
	if ack := r.putPart(t, moneyCard); !okAck(ack) {
		t.Fatalf("part: %+v", ack)
	}
	if ack := r.putScreen(t, moneyScreen); !okAck(ack) {
		t.Fatalf("screen: %+v", ack)
	}
	putData(t, r.agent, r.agent.Acks, "revenue", map[string]any{"total": 5})
	warned := func() []string {
		var ui uiState
		r.h.API("GET", "/api/agents/"+r.id+"/ui", nil, &ui)
		var out []string
		for _, w := range ui.Data["revenue"].Warnings {
			out = append(out, w.Path)
		}
		return out
	}
	if w := warned(); len(w) != 1 || w[0] != "revenue.daily" {
		t.Fatalf("bars missing their list is shown: %v", w)
	}
	listCard := strings.Replace(moneyCard, `{"type": "bars", "items": {"$param": "daily"}, "color": "blue"}`, `{"type": "list", "items": {"$param": "daily"}}`, 1)
	if ack := r.putPart(t, listCard); !okAck(ack) {
		t.Fatalf("new part revision: %+v", ack)
	}
	if w := warned(); len(w) != 0 {
		t.Fatalf("the part now draws a list there, which shows its empty text: %v", w)
	}
}

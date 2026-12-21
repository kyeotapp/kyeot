package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

func TestAgentTabPlacementCannotDropUserTabs(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	withStarters(t, h, a.Agent.ID)
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()

	base := "/api/agents/" + a.Agent.ID + "/ui"
	tabs := func() []string {
		var ui uiState
		h.API("GET", base, nil, &ui)
		return ui.Tabs
	}
	send := func(m map[string]any) protocol.ServerMessage {
		t.Helper()
		agent.Send(ctx, m)
		return recv(t, agent.Acks)
	}
	screen := func(id, title string) json.RawMessage {
		return json.RawMessage(`{"version":1,"id":"` + id + `","title":"` + title + `","icon":"chart.bar","blocks":[{"type":"divider"}]}`)
	}

	if ack := send(map[string]any{"type": "ui.put", "screen": screen("revenue", "Revenue")}); !okAck(ack) {
		t.Fatalf("fills the last slot: %+v", ack)
	}
	full := tabs()
	if len(full) != 4 {
		t.Fatalf("four tabs: %v", full)
	}

	ack := send(map[string]any{"type": "ui.put", "screen": screen("tokens", "Tokens"), "place": "tab"})
	if !okAck(ack) || !strings.Contains(ack.Reason, "지금 탭: ") || !strings.Contains(ack.Reason, "revenue(Revenue)") || !strings.Contains(ack.Reason, "replace=") {
		t.Fatalf("a full tab bar names the current tabs and the swap: %+v", ack)
	}
	if !slices.Equal(tabs(), full) {
		t.Fatalf("a full tab bar is left alone: %v", tabs())
	}

	swapped := append(slices.Clone(full[:3]), "tokens")
	if ack := send(map[string]any{"type": "ui.layout", "tabs": swapped}); ack.OK == nil || *ack.OK || !strings.Contains(ack.Reason, "revenue") {
		t.Fatalf("an agent layout that drops a tab is refused and names it: %+v", ack)
	}
	if !slices.Equal(tabs(), full) {
		t.Fatalf("a refused layout changes nothing: %v", tabs())
	}

	reordered := append([]string{full[3]}, full[:3]...)
	if ack := send(map[string]any{"type": "ui.layout", "tabs": reordered}); !okAck(ack) || !slices.Equal(tabs(), reordered) {
		t.Fatalf("an agent may still reorder: %+v %v", ack, tabs())
	}

	if ack := send(map[string]any{"type": "ui.put", "screen": screen("tokens", "Tokens"), "place": "tab", "replace": "nope"}); ack.OK == nil || *ack.OK {
		t.Fatalf("replace must name a current tab: %+v", ack)
	}
	if ack := send(map[string]any{"type": "ui.put", "screen": screen("ghost", "Ghost"), "place": "tab", "replace": "ghost"}); ack.OK == nil || *ack.OK {
		t.Fatalf("a screen cannot replace itself into a full tab bar: %+v", ack)
	}
	var mid uiState
	h.API("GET", base, nil, &mid)
	for _, s := range mid.Screens {
		if s.ID == "ghost" {
			t.Fatal("a refused replace saves nothing")
		}
	}
	if ack := send(map[string]any{"type": "ui.put", "screen": screen("tokens", "Tokens"), "place": "off", "replace": "revenue"}); ack.OK == nil || *ack.OK {
		t.Fatalf("replace goes only with place tab: %+v", ack)
	}

	ack = send(map[string]any{"type": "ui.put", "screen": screen("tokens", "Tokens"), "place": "tab", "replace": "revenue"})
	want := slices.Clone(reordered)
	want[0] = "tokens"
	if !okAck(ack) || !strings.Contains(ack.Reason, "revenue") || !slices.Equal(tabs(), want) {
		t.Fatalf("replace swaps that slot and says so: %+v %v", ack, tabs())
	}
	var ui uiState
	h.API("GET", base, nil, &ui)
	kept := false
	for _, s := range ui.Screens {
		kept = kept || s.ID == "revenue"
	}
	if !kept || slices.Contains(ui.Hidden, "revenue") {
		t.Fatalf("the replaced screen stays, outside the tabs: %+v", ui)
	}

	if st := h.API("PUT", base+"/tabs", map[string]any{"tabs": []string{"tokens"}}, nil); st != http.StatusNoContent || !slices.Equal(tabs(), []string{"tokens"}) {
		t.Fatalf("the owner still replaces the whole list: %d %v", st, tabs())
	}

	if ack := send(map[string]any{"type": "ui.put", "screen": screen("ghost", "Ghost"), "place": "tab", "replace": "nope"}); !okAck(ack) || !slices.Equal(tabs(), []string{"tokens", "ghost"}) {
		t.Fatalf("with a free slot replace is ignored: %+v %v", ack, tabs())
	}
}

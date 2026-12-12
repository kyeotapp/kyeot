package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
)

const coinFromTemplate = `{"version":1,"id":"crypto-bot-2","title":"Coin","icon":"dollarsign.circle","template":"crypto-bot","blocks":[{"type":"divider"}]}`

func templateOf(t *testing.T, spec string) string {
	t.Helper()
	var s struct {
		Template *string `json:"template"`
	}
	if err := json.Unmarshal([]byte(spec), &s); err != nil {
		t.Fatalf("spec %q: %v", spec, err)
	}
	if s.Template == nil {
		return ""
	}
	return *s.Template
}

func putSpec(t *testing.T, h *decktest.Harness, agentID, spec string, want int) {
	t.Helper()
	if s := h.API("POST", "/api/agents/"+agentID+"/ui/screens", json.RawMessage(spec), nil); s != want {
		t.Fatalf("put %s: %d, want %d", spec, s, want)
	}
}

func TestTemplateFeature(t *testing.T) {
	if !slices.Contains(server.Features, "ui.template") {
		t.Fatal("ui.template is announced")
	}
}

// The template a screen came from survives a rename, an agent rewrite without it and a revert to a version before it.
func TestTemplateKeptAcrossVersions(t *testing.T) {
	h := decktest.New(t)
	c := h.ConnectClient()
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	h.WaitFor(c, "online", decktest.AgentState(a.Agent.ID, protocol.AgentIdle))
	id := a.Agent.ID

	putSpec(t, h, id, `{"version":1,"id":"crypto-bot-2","title":"Coin","icon":"dollarsign.circle","blocks":[{"type":"divider"}]}`, http.StatusOK)
	putSpec(t, h, id, coinFromTemplate, http.StatusOK)
	putSpec(t, h, id, `{"version":1,"id":"crypto-bot-2","title":"Coin 222","icon":"dollarsign.circle","blocks":[{"type":"divider"}]}`, http.StatusOK)
	if got := templateOf(t, specOf(uiOf(t, h, id), "crypto-bot-2")); got != "crypto-bot" {
		t.Fatalf("rename keeps template, got %q", got)
	}
	acked(t, agentWrites(t, conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(`{"version":1,"id":"crypto-bot-2","title":"Coin","icon":"dollarsign.circle","template":null,"blocks":[{"type":"text","text":"new"}]}`)}), true)
	if got := templateOf(t, specOf(uiOf(t, h, id), "crypto-bot-2")); got != "crypto-bot" {
		t.Fatalf("agent rewrite keeps template, got %q", got)
	}
	if s := h.API("POST", "/api/agents/"+id+"/ui/screens/crypto-bot-2/revert", map[string]int{"version": 1}, nil); s != http.StatusOK {
		t.Fatalf("revert: %d", s)
	}
	if got := templateOf(t, specOf(uiOf(t, h, id), "crypto-bot-2")); got != "crypto-bot" {
		t.Fatalf("revert to a version without template keeps it, got %q", got)
	}
	putSpec(t, h, id, `{"version":1,"id":"crypto-bot-2","title":"Coin","icon":"dollarsign.circle","template":"stock-bot","blocks":[{"type":"divider"}]}`, http.StatusOK)
	if got := templateOf(t, specOf(uiOf(t, h, id), "crypto-bot-2")); got != "stock-bot" {
		t.Fatalf("a named template replaces the old one, got %q", got)
	}
	for _, bad := range []string{`"Crypto"`, `""`, `1`, `"a b"`} {
		putSpec(t, h, id, `{"version":1,"id":"x","title":"X","icon":"star","template":`+bad+`,"blocks":[{"type":"divider"}]}`, map[bool]int{true: http.StatusOK, false: http.StatusBadRequest}[bad == `""`])
	}
}

// A deleted id can be added again, and it starts without the deleted screen's template.
func TestRemovedIdComesBackWithoutTemplate(t *testing.T) {
	h := decktest.New(t)
	id := h.CreateAgent("A").Agent.ID
	putSpec(t, h, id, coinFromTemplate, http.StatusOK)
	if s := h.API("DELETE", "/api/agents/"+id+"/ui/screens/crypto-bot-2", nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete: %d", s)
	}
	putSpec(t, h, id, `{"version":1,"id":"crypto-bot-2","title":"Coin","icon":"dollarsign.circle","blocks":[{"type":"divider"}]}`, http.StatusOK)
	spec := specOf(uiOf(t, h, id), "crypto-bot-2")
	if spec == "" || templateOf(t, spec) != "" {
		t.Fatalf("the id is back, without the removed template: %q", spec)
	}
}

// A chat edit's draft keeps the template, and so does the screen it saves.
func TestDraftKeepsTemplate(t *testing.T) {
	r := newDraftRig(t)
	putSpec(t, r.h, r.id, `{"version":1,"id":"habits","title":"Habits","icon":"checkmark.seal","template":"habits","blocks":[{"type":"stat","label":"Streak","value":{"$data":"habits.streak"}}]}`, http.StatusOK)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	if got := templateOf(t, string(uiOf(t, r.h, r.id).Drafts["habits"].Spec)); got != "habits" {
		t.Fatalf("draft keeps template, got %q", got)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	if got := templateOf(t, string(uiOf(t, r.h, r.id).Drafts["habits"].Spec)); got != "habits" {
		t.Fatalf("a second draft put keeps template, got %q", got)
	}
	if s := draftAction(r.h, r.id, "save", false); s != http.StatusNoContent {
		t.Fatalf("save: %d", s)
	}
	if got := templateOf(t, specOf(uiOf(t, r.h, r.id), "habits")); got != "habits" {
		t.Fatalf("saved draft keeps template, got %q", got)
	}
}

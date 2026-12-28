package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

const (
	costsStored = `{"version":1,"id":"money","title":"Money","icon":"chart.bar","blocks":[{"type":"divider"},{"type":"costs"},{"type":"stat","label":"Mine","value":1}]}`
	costsOpened = "divider period stat stats bars hbars hbars budget stat"
)

func typesOf(t *testing.T, spec []byte) string {
	t.Helper()
	var s struct{ Blocks []struct{ Type string } }
	if err := json.Unmarshal(spec, &s); err != nil {
		t.Fatalf("%v: %s", err, spec)
	}
	var out []string
	for _, b := range s.Blocks {
		out = append(out, b.Type)
	}
	return strings.Join(out, " ")
}

// listed is the screen as ui.list gives it to the agent.
func (r draftRig) listed(t *testing.T, id string) string {
	t.Helper()
	agentSays(t, r.conn, protocol.AgentMessage{Type: "ui.list"})
	for {
		if m := readServer(t, r.conn); m.Type == "ui.state" {
			var u draftUI
			if err := json.Unmarshal(m.UI, &u); err != nil {
				t.Fatal(err)
			}
			return typesOf(t, []byte(specOf(u, id)))
		}
	}
}

// Older apps know only the costs block, so every spec for the app stays as stored; the agent reads it opened.
func TestCostsStayForTheAppAndOpenForTheAgent(t *testing.T) {
	r := newChatRig(t)
	part := `{"version":1,"id":"card","title":"Card","params":{"label":{"kind":"text","required":true}},"blocks":[{"type":"heading","text":{"$param":"label"}}]}`
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.part.put", Part: json.RawMessage(part)}), true) // with a part, screens for the app are expanded
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/screens", json.RawMessage(costsStored), nil); s != http.StatusOK {
		t.Fatalf("put: %d", s)
	}
	if got := typesOf(t, []byte(specOf(uiOf(t, r.h, r.id), "money"))); got != "divider costs stat" {
		t.Errorf("the app's screen: %s", got)
	}
	var versions []struct{ Spec json.RawMessage }
	r.h.API("GET", "/api/agents/"+r.id+"/ui/screens/money/versions", nil, &versions)
	if got := typesOf(t, versions[0].Spec); got != "divider costs stat" {
		t.Errorf("the app's versions: %s", got)
	}
	if got := r.listed(t, "money"); got != costsOpened {
		t.Errorf("ui.list: %s", got)
	}
	v := r.view(t, "money")
	if len(v.Blocks) != 9 || v.Blocks[4].Type != "bars" || v.Blocks[8].At != "blocks[8]" {
		t.Errorf("ui.view: %+v", v.Blocks)
	}
	if !strings.Contains(string(mustRaw(t, v.Checks)), "blocks[8(stat.value)]") {
		t.Errorf("the refresh note numbers blocks another way: %+v", v.Checks)
	}
	m := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.versions", ID: "money"})
	if acked(t, m, true); !strings.Contains(string(m.UI), "9 blocks: divider, period, stat") {
		t.Errorf("ui.versions: %s", m.UI)
	}
}

// A template the agent places is stored with costs too, or an app older than the blocks shows none of it.
func TestCostsTemplateFromTheAgentIsStoredAsCosts(t *testing.T) {
	for _, lang := range []string{"ko", "en"} {
		r := newChatRig(t)
		acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.template", ID: "costs", Place: "tab", Lang: lang}), true)
		if got := typesOf(t, []byte(specOf(uiOf(t, r.h, r.id), "costs"))); got != "costs" {
			t.Errorf("%s, the app's screen: %s", lang, got)
		}
		if got := r.listed(t, "costs"); got != "period stat stats bars hbars hbars budget" {
			t.Errorf("%s, ui.list: %s", lang, got)
		}
	}
}

// The blocks as a new app or an agent sends them back are stored as costs again, on the screen and in a draft. A changed run stays as sent.
func TestOpenedCostsAreStoredAsCosts(t *testing.T) {
	r := newChatRig(t)
	raw, err := os.ReadFile("../uicatalog/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct{ Expands map[string][]json.RawMessage }
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	table := string(mustRaw(t, catalog.Expands["costs"]))
	opened := strings.Replace(costsStored, `{"type":"costs"}`, table[1:len(table)-1], 1)
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/screens", json.RawMessage(opened), nil); s != http.StatusOK {
		t.Fatalf("put: %d", s)
	}
	if got := typesOf(t, []byte(specOf(uiOf(t, r.h, r.id), "money"))); got != "divider costs stat" {
		t.Errorf("from the app: %s", got)
	}
	r.ask(t, true)
	r.put(t, strings.Replace(opened, `"Money"`, `"Spending"`, 1), "", "")
	if got := typesOf(t, uiOf(t, r.h, r.id).Drafts["money"].Spec); got != "divider costs stat" {
		t.Errorf("in a draft: %s", got)
	}
	r.put(t, strings.Replace(opened, `,{"type":"budget"}`, "", 1), "", "")
	if got := typesOf(t, uiOf(t, r.h, r.id).Drafts["money"].Spec); got != "divider period stat stats bars hbars hbars stat" {
		t.Errorf("without the budget: %s", got)
	}
}

func mustRaw(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCostsInADraftAndARevert(t *testing.T) {
	r := newChatRig(t)
	r.ask(t, true)
	m := r.put(t, strings.Replace(costsStored, `"value":1`, `"value":{"$data":"deck.costs.nope"}`, 1), "", "")
	if !strings.Contains(m.Reason, "blocks[8]: the deck has no value") {
		t.Errorf("the note numbers blocks as ui.list does: %s", m.Reason)
	}
	if got := typesOf(t, uiOf(t, r.h, r.id).Drafts["money"].Spec); got != "divider costs stat" {
		t.Errorf("the app's draft: %s", got)
	}
	if got := r.listed(t, "money"); got != costsOpened {
		t.Errorf("the agent's draft: %s", got)
	}
	if s := r.act("money", "save"); s != http.StatusNoContent {
		t.Fatalf("save: %d", s)
	}
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/screens", json.RawMessage(strings.Replace(costsStored, `{"type":"costs"},`, "", 1)), nil); s != http.StatusOK {
		t.Fatalf("put: %d", s)
	}
	r.ask(t, false)
	m = agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.revert", ID: "money", To: 1})
	if acked(t, m, true); !strings.Contains(m.Reason, "blocks[8]: the deck has no value") {
		t.Errorf("the revert's note: %s", m.Reason)
	}
	if got := typesOf(t, []byte(specOf(uiOf(t, r.h, r.id), "money"))); got != "divider costs stat" {
		t.Errorf("the reverted screen for the app: %s", got)
	}
	if got := r.listed(t, "money"); got != costsOpened {
		t.Errorf("the reverted screen for the agent: %s", got)
	}
}

// What a put says about a block carries the number the agent reads it by, in a draft and on the saved screen.
func TestCostsPutNotesNumberOpenedBlocks(t *testing.T) {
	spec := strings.Replace(costsStored, `{"type":"stat","label":"Mine","value":1}`, `{"type":"countdown","label":"Mine","to":"soon"}`, 1)
	for _, draft := range []bool{true, false} {
		r := newChatRig(t)
		r.ask(t, draft)
		if m := r.put(t, spec, "", ""); !strings.Contains(m.Reason, "blocks[8]: countdown.to") {
			t.Errorf("draft %v: %s", draft, m.Reason)
		}
	}
}

// The person picks a block by the number the app draws; the agent hears the number it reads.
func TestChatBlockOnACostsScreen(t *testing.T) {
	r := newDraftRig(t)
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/screens", json.RawMessage(costsStored), nil); s != http.StatusOK {
		t.Fatalf("put: %d", s)
	}
	var task protocol.Task
	said := func(draft bool, block map[string]any) string {
		t.Helper()
		first := task.ID == ""
		if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/screens/money/chat", map[string]any{"text": "change this", "lang": "en", "draft": draft, "block": block}, &task); s != http.StatusOK {
			t.Fatalf("chat: %d", s)
		}
		if first {
			return readTaskStart(t, r.conn, task.ID).Text
		}
		return readUserMessage(t, r.conn, task.ID).Text
	}
	for _, c := range []struct {
		block map[string]any
		want  string
	}{
		{map[string]any{"index": 2, "type": "stat", "label": "Spent this week", "expanded": true}, `blocks[2] of the screen you saved, type stat, shown as "Spent this week"`},
		{map[string]any{"index": 4, "type": "bars", "label": "Daily", "expanded": true}, `blocks[4] of the screen you saved, type bars, shown as "Daily"`},
		{map[string]any{"index": 8, "type": "stat", "label": "Mine", "expanded": true}, "blocks[8] of the screen you saved, type stat"},
		{map[string]any{"index": 1, "type": "costs", "label": "Over time"}, "blocks[4] of the screen you saved, type bars"},
		{map[string]any{"index": 1, "type": "costs", "label": "한 달 예산"}, "blocks[7] of the screen you saved, type budget"},
		{map[string]any{"index": 1, "type": "costs", "label": "Costs"}, "blocks[2] of the screen you saved, type stat"},
		{map[string]any{"index": 2, "type": "stat", "label": "Mine"}, "blocks[8] of the screen you saved, type stat"},
	} {
		if got := said(false, c.block); !strings.Contains(got, c.want) {
			t.Errorf("%v: want %q in %s", c.block, c.want, got)
		}
	}
	// in an edit the tab shows the draft, which the agent has already written opened up
	said(true, map[string]any{"index": 0, "type": "divider"})
	edited := `{"version":1,"id":"money","title":"Money","icon":"chart.bar","blocks":[{"type":"period"},{"type":"divider"},{"type":"budget"}]}`
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(edited)}), true)
	if got := said(true, map[string]any{"index": 2, "type": "budget"}); !strings.Contains(got, "blocks[2] of the screen you saved, type budget") {
		t.Errorf("a block picked on the draft: %s", got)
	}
}

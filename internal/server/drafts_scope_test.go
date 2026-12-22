package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// While the person edits a tab, another task of the same agent (a routine run) writes a bundle the tab reads:
// it is saved live, not held in the draft, and discarding the draft does not take it away.
func TestDraftOtherTaskWriteGoesLive(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	var other protocol.Task
	if s := r.h.API("POST", "/api/tasks", map[string]any{"agentId": r.id, "text": "daily habits update"}, &other); s/100 != 2 {
		t.Fatalf("start: %d", s)
	}
	readTaskStart(t, r.conn, other.ID)

	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: other.ID, Name: "habits", Data: json.RawMessage(`{"streak":8}`)})
	acked(t, ack, true)
	if !strings.Contains(ack.Reason, "live") || strings.Contains(ack.Reason, "not live") {
		t.Errorf("the reason says it was saved live despite the open draft: %q", ack.Reason)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: task.ID, Name: "habits", Data: json.RawMessage(`{"streak":4}`)}), true)

	u := uiOf(t, r.h, r.id)
	if string(u.Data["habits"].Value) != `{"streak":8}` {
		t.Fatalf("the other task's write is live: %s", u.Data["habits"].Value)
	}
	if d := u.Drafts["habits"].Data["habits"]; d == nil || string(d.Value) != `{"streak":4}` {
		t.Fatalf("the edit's own write is in the draft: %+v", u.Drafts["habits"])
	}
	ack = agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: other.ID, Name: "habits", Data: json.RawMessage(`{"streak":8}`)})
	if !strings.Contains(ack.Reason, "replaces this one if the person saves") {
		t.Errorf("with the draft holding its own habits, the reason says saving the edit replaces it: %q", ack.Reason)
	}
	if s := draftAction(r.h, r.id, "discard", false); s != http.StatusNoContent {
		t.Fatalf("discard: %d", s)
	}
	if u := uiOf(t, r.h, r.id); string(u.Data["habits"].Value) != `{"streak":8}` {
		t.Fatalf("discarding the draft keeps the other task's write: %s", u.Data["habits"].Value)
	}
}

// The same for a screen put from another task: live, and the edit's draft is untouched.
func TestDraftOtherTaskScreenPutGoesLive(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	var other protocol.Task
	if s := r.h.API("POST", "/api/tasks", map[string]any{"agentId": r.id, "text": "refresh"}, &other); s/100 != 2 {
		t.Fatalf("start: %d", s)
	}
	readTaskStart(t, r.conn, other.ID)
	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Task: other.ID, Screen: json.RawMessage(habitsV2)})
	acked(t, ack, true)
	if !strings.Contains(ack.Reason, "saved live") {
		t.Errorf("the reason says the put went live: %q", ack.Reason)
	}
	u := uiOf(t, r.h, r.id)
	if !strings.Contains(specOf(u, "habits"), "Read 20 pages") || u.Drafts["habits"].Spec != nil {
		t.Fatalf("the other task's put is live and the draft has no spec: %s %+v", specOf(u, "habits"), u.Drafts["habits"])
	}
}

// A data.remove from another task removes the saved bundle and leaves the edit's draft alone.
func TestDraftOtherTaskRemoveGoesLive(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Task: task.ID, Screen: json.RawMessage(habitsV2)}), true)
	var other protocol.Task
	if s := r.h.API("POST", "/api/tasks", map[string]any{"agentId": r.id, "text": "clear"}, &other); s/100 != 2 {
		t.Fatalf("start: %d", s)
	}
	readTaskStart(t, r.conn, other.ID)
	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.remove", Task: other.ID, Name: "habits"})
	acked(t, ack, true)
	if !strings.Contains(ack.Reason, "saved live") {
		t.Errorf("the reason says the remove went live: %q", ack.Reason)
	}
	u := uiOf(t, r.h, r.id)
	if _, ok := u.Data["habits"]; ok {
		t.Fatalf("the saved bundle is gone: %+v", u.Data)
	}
	if d := u.Drafts["habits"]; d.Spec == nil || len(d.Data) != 0 {
		t.Fatalf("the draft keeps its spec and records no remove: %+v", d)
	}
}

// Another task's ui.revert goes live as a new version and its ui.list reads the saved tab, not the edit's draft.
func TestDraftOtherTaskRevertAndListAreLive(t *testing.T) {
	r := newDraftRig(t)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	task := draftSend(t, r.h, r.id, "edit", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: task.ID, Name: "habits", Data: json.RawMessage(`{"streak":4}`)}), true)
	var other protocol.Task
	if s := r.h.API("POST", "/api/tasks", map[string]any{"agentId": r.id, "text": "undo"}, &other); s/100 != 2 {
		t.Fatalf("start: %d", s)
	}
	readTaskStart(t, r.conn, other.ID)

	agentSays(t, r.conn, protocol.AgentMessage{Type: "ui.list", Task: other.ID})
	for {
		m := readServer(t, r.conn)
		if m.Type != "ui.state" {
			continue
		}
		var st draftUI
		json.Unmarshal(m.UI, &st)
		if string(st.Data["habits"].Value) != `{"streak":3}` {
			t.Fatalf("another task lists the saved bundle, not the draft's: %s", m.UI)
		}
		break
	}
	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.revert", Task: other.ID, ID: "habits", To: 1})
	acked(t, ack, true)
	if !strings.Contains(ack.Reason, "as version 3") || !strings.Contains(ack.Reason, "saved live") {
		t.Errorf("the revert is a new live version: %q", ack.Reason)
	}
	u := uiOf(t, r.h, r.id)
	if strings.Contains(specOf(u, "habits"), "Read 20 pages") || u.Drafts["habits"].Spec != nil {
		t.Fatalf("the tab is back at version 1 and the draft has no spec: %s %+v", specOf(u, "habits"), u.Drafts["habits"])
	}
}

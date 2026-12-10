package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

const habits2 = `{"version":1,"id":"habits2","title":"Habits 2","icon":"checkmark.seal","blocks":[{"type":"stat","label":"Streak","value":{"$data":"habits.streak"}}]}`

// A write the bridge tagged with the stopped task (Hermes cron or another Hermes session while that was the sole candidate)
// is refused for any bundle, even one no screen of the edit reads.
func TestDraftRvTaggedUnrelatedWriteRefused(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("discard: %d", s)
	}
	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: task.ID, Name: "weather", Data: json.RawMessage(`{"t":1}`)})
	t.Logf("unrelated bundle tagged with stopped task: ok=%v reason=%q", *ack.OK, ack.Reason)
	if !*ack.OK {
		t.Errorf("unrelated write refused")
	}
}

// A new edit of another screen that reads a bundle the stopped draft held: its untagged write is refused for 15s.
func TestDraftRvOtherScreenSharedBundleRefused(t *testing.T) {
	r := newDraftRig(t)
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/screens", json.RawMessage(habits2), nil); s != http.StatusOK {
		t.Fatalf("put habits2: %d", s)
	}
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":9}`)}), true)
	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("discard: %d", s)
	}
	var t2 protocol.Task
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/screens/habits2/chat", map[string]any{"text": "bump", "lang": "en", "draft": true}, &t2); s != http.StatusOK {
		t.Fatalf("chat2: %d", s)
	}
	readTaskStart(t, r.conn, t2.ID)
	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":5}`)})
	t.Logf("new edit on habits2, untagged habits write: ok=%v reason=%q", *ack.OK, ack.Reason)
	if !*ack.OK {
		t.Errorf("new edit's write refused")
	}
}

// After a stop where the draft held only a screen change, a late untagged first write to a bundle the screen reads goes live.
func TestDraftRvLateFirstBundleWriteGoesLive(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("discard: %d", s)
	}
	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":0}`)})
	u := uiOf(t, r.h, r.id)
	t.Logf("late untagged habits after discard: ok=%v live=%s", *ack.OK, u.Data["habits"].Value)
	if string(u.Data["habits"].Value) != `{"streak":3}` {
		t.Errorf("late write landed live")
	}
}

// Stopping an edit whose task already ended fences nothing: a later ui.put of the screen goes through.
func TestDraftRvStopAfterFinishFences(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: task.ID, Result: protocol.TaskDone, Text: "done"})
	r.h.WaitFor(r.c, "edit done", taskEvent(task.ID, "task.end"))
	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("discard: %d", s)
	}
	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)})
	t.Logf("ui.put after stop of a finished edit: ok=%v reason=%q", *ack.OK, ack.Reason)
	if !*ack.OK {
		t.Errorf("nothing was stopped, so nothing is fenced")
	}
}

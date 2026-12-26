package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/store"
)

const habitsV2 = `{"version":1,"id":"habits","title":"Habits","icon":"checkmark.seal","blocks":[{"type":"stat","label":"Streak","value":{"$data":"habits.streak"}},{"type":"text","text":"Read 20 pages"}]}`

type draftUI struct {
	Screens []store.ScreenRow           `json:"screens"`
	Data    map[string]store.DataRow    `json:"data"`
	Drafts  map[string]server.DraftView `json:"drafts"`
}

func uiOf(t *testing.T, h *decktest.Harness, agentID string) draftUI {
	t.Helper()
	var u draftUI
	if s := h.API("GET", "/api/agents/"+agentID+"/ui", nil, &u); s != http.StatusOK {
		t.Fatalf("ui: %d", s)
	}
	return u
}

func specOf(u draftUI, id string) string {
	for _, s := range u.Screens {
		if s.ID == id {
			return string(s.Spec)
		}
	}
	return ""
}

func draftSend(t *testing.T, h *decktest.Harness, agentID, text string, draft bool) protocol.Task {
	t.Helper()
	var task protocol.Task
	if s := h.API("POST", "/api/agents/"+agentID+"/ui/screens/habits/chat", map[string]any{"text": text, "lang": "en", "draft": draft}, &task); s != http.StatusOK {
		t.Fatalf("chat: %d", s)
	}
	return task
}

// agentWrites sends ui.* or data.* and returns its ui.ack.
func agentWrites(t *testing.T, conn *websocket.Conn, m protocol.AgentMessage) protocol.ServerMessage {
	t.Helper()
	m.Req = m.Type + m.Name + m.ID
	agentSays(t, conn, m)
	for {
		if r := readServer(t, conn); r.Type == "ui.ack" && r.Req == m.Req {
			return r
		}
	}
}

// taskEvent waits for the server to have taken in the agent's message of that type for the task.
func taskEvent(id, typ string) func(protocol.ClientMessage) bool {
	return func(m protocol.ClientMessage) bool {
		return m.Type == "event" && m.Event.TaskID == id && m.Event.Type == typ
	}
}

func acked(t *testing.T, r protocol.ServerMessage, want bool) {
	t.Helper()
	if r.OK == nil || *r.OK != want {
		t.Fatalf("ack ok %v, want %v: %+v", r.OK, want, r)
	}
}

func draftAction(h *decktest.Harness, agentID, act string, stop bool) int {
	return h.API("POST", "/api/agents/"+agentID+"/ui/screens/habits/draft/"+act, map[string]bool{"stop": stop}, nil)
}

type draftRig struct {
	h     *decktest.Harness
	c     *decktest.Client
	id    string
	conn  *websocket.Conn
	saved string
}

func newDraftRig(t *testing.T) draftRig { return newDraftRigWith(t, decktest.New(t)) }

func newDraftRigWith(t *testing.T, h *decktest.Harness) draftRig {
	t.Helper()
	c := h.ConnectClient()
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	h.WaitFor(c, "online", decktest.AgentState(a.Agent.ID, protocol.AgentIdle))
	putHabits(t, h, a.Agent.ID)
	acked(t, agentWrites(t, conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":3}`)}), true)
	return draftRig{h, c, a.Agent.ID, conn, specOf(uiOf(t, h, a.Agent.ID), "habits")}
}

// The edit's writes wait in the draft: the tab keeps the saved screen and bundle, the agent and the edit see the draft. Saving applies it.
func TestDraftHoldsEditUntilSave(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":4}`)}), true)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "other", Data: json.RawMessage(`{"v":1}`)}), true)

	u := uiOf(t, r.h, r.id)
	if specOf(u, "habits") != r.saved || string(u.Data["habits"].Value) != `{"streak":3}` {
		t.Fatalf("outside the edit the tab is as saved: %s %s", specOf(u, "habits"), u.Data["habits"].Value)
	}
	if string(u.Data["other"].Value) != `{"v":1}` {
		t.Fatalf("a bundle the screen does not read is saved at once: %+v", u.Data)
	}
	d := u.Drafts["habits"]
	if !strings.Contains(string(d.Spec), "Read 20 pages") || d.Data["habits"] == nil || string(d.Data["habits"].Value) != `{"streak":4}` || d.Data["other"] != nil {
		t.Fatalf("the edit gets the draft: %+v", d)
	}
	agentSays(t, r.conn, protocol.AgentMessage{Type: "ui.list"})
	for {
		m := readServer(t, r.conn)
		if m.Type != "ui.state" {
			continue
		}
		var st draftUI
		json.Unmarshal(m.UI, &st)
		if !strings.Contains(specOf(st, "habits"), "Read 20 pages") || string(st.Data["habits"].Value) != `{"streak":4}` || st.Drafts != nil {
			t.Fatalf("the editing agent lists its draft, without the owner's drafts field: %s", m.UI)
		}
		break
	}
	if s := draftAction(r.h, r.id, "save", false); s != http.StatusNoContent {
		t.Fatalf("save: %d", s)
	}
	u = uiOf(t, r.h, r.id)
	if !strings.Contains(specOf(u, "habits"), "Read 20 pages") || string(u.Data["habits"].Value) != `{"streak":4}` || len(u.Drafts) != 0 {
		t.Fatalf("saved, and the draft is gone: %+v", u)
	}
	if s := draftAction(r.h, r.id, "save", false); s != http.StatusNotFound {
		t.Fatalf("nothing left to save: %d", s)
	}
}

// Discarding drops the draft and leaves the tab as it was.
func TestDraftDiscard(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.remove", Name: "habits"}), true)
	if d := uiOf(t, r.h, r.id).Drafts["habits"]; d.Data["habits"] != nil || len(d.Data) != 1 {
		t.Fatalf("a removal waits in the draft as null: %+v", d)
	}
	if s := draftAction(r.h, r.id, "discard", false); s != http.StatusNoContent {
		t.Fatalf("discard: %d", s)
	}
	u := uiOf(t, r.h, r.id)
	if specOf(u, "habits") != r.saved || string(u.Data["habits"].Value) != `{"streak":3}` || len(u.Drafts) != 0 {
		t.Fatalf("discarded: %+v", u)
	}
	if s := draftAction(r.h, r.id, "discard", false); s != http.StatusNoContent {
		t.Fatalf("discarding again is fine: %d", s)
	}
}

// The draft outlives the app: a new client sees it, and the next message keeps writing into it.
func TestDraftSurvivesAppAndContinues(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: task.ID, Result: protocol.TaskDone})
	r.h.WaitFor(r.c, "chat done", taskEvent(task.ID, "task.end"))
	r.h.ConnectClient()
	if d := uiOf(t, r.h, r.id).Drafts["habits"]; !strings.Contains(string(d.Spec), "Read 20 pages") {
		t.Fatalf("the draft is still there after the app is gone: %+v", d)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":9}`)}), true)
	if u := uiOf(t, r.h, r.id); string(u.Data["habits"].Value) != `{"streak":9}` || u.Drafts["habits"].Data["habits"] != nil {
		t.Fatalf("with the chat finished, a routine's write is saved, not drafted: %+v", u)
	}
	again := draftSend(t, r.h, r.id, "and a streak goal", true)
	if again.ID != task.ID {
		t.Fatal("same chat")
	}
	readUserMessage(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":5}`)}), true)
	d := uiOf(t, r.h, r.id).Drafts["habits"]
	if !strings.Contains(string(d.Spec), "Read 20 pages") || d.Data["habits"] == nil || string(d.Data["habits"].Value) != `{"streak":5}` {
		t.Fatalf("the reopened chat adds to the same draft: %+v", d)
	}
	if s := draftAction(r.h, r.id, "save", false); s != http.StatusNoContent {
		t.Fatalf("save: %d", s)
	}
	if u := uiOf(t, r.h, r.id); string(u.Data["habits"].Value) != `{"streak":5}` {
		t.Fatalf("the draft wins over the routine's value written meanwhile: %s", u.Data["habits"].Value)
	}
}

// Removing the screen removes its draft; the agent cannot remove a screen being edited.
func TestDraftGoesWithScreen(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	if ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.remove", ID: "habits"}); ack.OK == nil || *ack.OK || !strings.Contains(ack.Reason, "editing") {
		t.Fatalf("the agent cannot remove a screen being edited: %+v", ack)
	}
	if s := r.h.API("DELETE", "/api/agents/"+r.id+"/ui/screens/habits", nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete: %d", s)
	}
	if u := uiOf(t, r.h, r.id); len(u.Drafts) != 0 {
		t.Fatalf("the draft goes with the screen: %+v", u.Drafts)
	}
}

// Stop then discard: the chat is cancelled and a late write from it does not land live.
func TestDraftStopFencesLateWrites(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("stop and discard: %d", s)
	}
	for {
		if m := readServer(t, r.conn); m.Type == "cancel" && m.Task == task.ID {
			break
		}
	}
	if ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Task: task.ID, Screen: json.RawMessage(habitsV2)}); ack.OK == nil || *ack.OK {
		t.Fatalf("a late put of the stopped task is refused: %+v", ack)
	}
	if ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: task.ID, Name: "habits", Data: json.RawMessage(`{"streak":0}`)}); ack.OK == nil || *ack.OK {
		t.Fatalf("a late bundle put of the stopped task is refused: %+v", ack)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "other", Data: json.RawMessage(`{"v":1}`)}), true)
	u := uiOf(t, r.h, r.id)
	if specOf(u, "habits") != r.saved || string(u.Data["habits"].Value) != `{"streak":3}` || len(u.Drafts) != 0 {
		t.Fatalf("nothing of the stopped edit is live: %+v", u)
	}
	var got protocol.Task
	r.h.API("GET", "/api/tasks/"+task.ID, nil, &got)
	if got.State != protocol.TaskCancelled {
		t.Fatalf("the chat is cancelled: %s", got.State)
	}
	draftSend(t, r.h, r.id, "add reading again", true)
	readUserMessage(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Task: task.ID, Screen: json.RawMessage(habitsV2)}), true)
	if d := uiOf(t, r.h, r.id).Drafts["habits"]; !strings.Contains(string(d.Spec), "Read 20 pages") {
		t.Fatalf("a new request lifts the fence: %+v", d)
	}
}

// Stop then save keeps what was drafted until the stop.
func TestDraftStopAndSave(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	if s := draftAction(r.h, r.id, "save", true); s != http.StatusNoContent {
		t.Fatalf("stop and save: %d", s)
	}
	if u := uiOf(t, r.h, r.id); !strings.Contains(specOf(u, "habits"), "Read 20 pages") {
		t.Fatal("saved")
	}
	var got protocol.Task
	r.h.API("GET", "/api/tasks/"+task.ID, nil, &got)
	if got.State != protocol.TaskCancelled {
		t.Fatalf("the chat is cancelled: %s", got.State)
	}
}

// A chat without draft (an older app) saves at once, as before.
func TestChatWithoutDraftSavesAtOnce(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", false)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	if u := uiOf(t, r.h, r.id); !strings.Contains(specOf(u, "habits"), "Read 20 pages") || len(u.Drafts) != 0 {
		t.Fatalf("saved at once: %+v", u)
	}
}

// Someone else cannot save or drop the draft, and another agent's writes stay out of it.
func TestDraftIsTheOwnersAndTheAgents(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	tok2 := invite(t, r.h, "Bob")
	for _, act := range []string{"save", "discard"} {
		if s := r.h.APIAs(tok2, "POST", "/api/agents/"+r.id+"/ui/screens/habits/draft/"+act, map[string]bool{"stop": true}, nil); s != http.StatusNotFound {
			t.Fatalf("another owner %s: %d", act, s)
		}
	}
	b := r.h.CreateAgent("B")
	connB, _ := dialAgent(t, r.h, b.Token)
	r.h.WaitFor(r.c, "B online", decktest.AgentState(b.Agent.ID, protocol.AgentIdle))
	acked(t, agentWrites(t, connB, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsScreen)}), true)
	acked(t, agentWrites(t, connB, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":7}`)}), true)
	if u := uiOf(t, r.h, b.Agent.ID); string(u.Data["habits"].Value) != `{"streak":7}` || len(u.Drafts) != 0 {
		t.Fatalf("agent B writes its own screens: %+v", u)
	}
	u := uiOf(t, r.h, r.id)
	if !strings.Contains(string(u.Drafts["habits"].Spec), "Read 20 pages") || u.Drafts["habits"].Data["habits"] != nil || string(u.Data["habits"].Value) != `{"streak":3}` {
		t.Fatalf("A's draft and bundles are untouched: %+v", u)
	}
	var task2 protocol.Task
	if s := r.h.API("GET", "/api/tasks/"+task.ID, nil, &task2); s != http.StatusOK || task2.State != protocol.TaskRunning {
		t.Fatalf("the chat runs on: %d %s", s, task2.State)
	}
}

// The agent's own sensor bundle is never an edit's: it stays live and is not fenced, even when the edited screen reads it.
func TestDraftLeavesOwnSensorLive(t *testing.T) {
	r := newDraftRig(t)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "hello", Kind: "Test", Features: []string{protocol.FeatureSensorNetwork}})
	task := draftSend(t, r.h, r.id, "show the network", true)
	readTaskStart(t, r.conn, task.ID)
	net := strings.Replace(habitsV2, `"habits.streak"`, `"netwatch.state"`, 1)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(net)}), true)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "netwatch", Data: json.RawMessage(`{"state":"ok"}`)}), true)
	u := uiOf(t, r.h, r.id)
	if string(u.Data["netwatch"].Value) != `{"state":"ok"}` || len(u.Drafts["habits"].Data) != 0 {
		t.Fatalf("a sensor write is saved, not drafted: %+v", u)
	}
	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("stop and discard: %d", s)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "netwatch", Data: json.RawMessage(`{"state":"slow"}`)}), true)
}

// A turn from an app without drafts is saved at once, even with an earlier draft left on the screen.
func TestDraftLeftOverDoesNotTakeAnOldAppsTurn(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":4}`)}), true)
	draftSend(t, r.h, r.id, "from the old app", false)
	readUserMessage(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	u := uiOf(t, r.h, r.id)
	if !strings.Contains(specOf(u, "habits"), "Read 20 pages") || u.Drafts["habits"].Spec != nil {
		t.Fatalf("the old app's turn is saved: %+v", u)
	}
	if string(u.Drafts["habits"].Data["habits"].Value) != `{"streak":4}` {
		t.Fatalf("the earlier draft stays as it was: %+v", u.Drafts)
	}
}

// Discarding with ifEmpty keeps a draft that holds a change.
func TestDraftDiscardIfEmpty(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	ifEmpty := func() int {
		return r.h.API("POST", "/api/agents/"+r.id+"/ui/screens/habits/draft/discard", map[string]bool{"ifEmpty": true}, nil)
	}
	if s := ifEmpty(); s != http.StatusNoContent {
		t.Fatalf("discard: %d", s)
	}
	if _, ok := uiOf(t, r.h, r.id).Drafts["habits"]; ok {
		t.Fatalf("an empty draft goes")
	}
	draftSend(t, r.h, r.id, "add reading", true)
	readUserMessage(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	if s := ifEmpty(); s != http.StatusNoContent || uiOf(t, r.h, r.id).Drafts["habits"].Spec == nil {
		t.Fatalf("a draft with a change stays: %d", s)
	}
}

// The turn ends by the task's state, not by a message: an approval wait or task.end saves at once; an answered approval,
// a message mid-turn (the bridge's 「다시 골라 주세요」), or a new message after the end drafts again.
func TestDraftFollowsTheTurnState(t *testing.T) {
	r := newDraftRig(t)
	put := func(streak string) {
		acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":` + streak + `}`)}), true)
	}
	drafted := func(streak, why string) {
		t.Helper()
		if u := uiOf(t, r.h, r.id); string(u.Drafts["habits"].Data["habits"].Value) != `{"streak":`+streak+`}` || string(u.Data["habits"].Value) == `{"streak":`+streak+`}` {
			t.Fatalf("%s: drafted, not saved: %+v", why, u)
		}
	}
	saved := func(streak, why string) {
		t.Helper()
		if u := uiOf(t, r.h, r.id); string(u.Data["habits"].Value) != `{"streak":`+streak+`}` {
			t.Fatalf("%s: saved: %+v", why, u)
		}
	}
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "approval", Task: task.ID, ID: "ap-1", Question: "Change it?", Options: []string{"Yes", "No"}})
	put("5")
	saved("5", "waiting on an approval")
	if s := r.h.API("POST", "/api/tasks/"+task.ID+"/approvals/ap-1", map[string]string{"choice": "Yes"}, nil); s/100 != 2 {
		t.Fatalf("answer: %d", s)
	}
	put("6")
	drafted("6", "an answered approval")
	agentSays(t, r.conn, protocol.AgentMessage{Type: "message", Task: task.ID, Text: "다시 골라 주세요"})
	put("7")
	drafted("7", "after a message mid-turn")
	agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: task.ID, Result: "done"})
	put("8")
	saved("8", "after task.end")
	draftSend(t, r.h, r.id, "and more", true)
	readUserMessage(t, r.conn, task.ID)
	put("9")
	drafted("9", "a new message after the end")
}

// The bridge's switch to a new run (Hermes): a new message while an approval waits closes it, the old run's text comes
// as a message, and the new run's writes still go to the draft.
func TestDraftAcrossTheBridgeSwitchingRuns(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "approval", Task: task.ID, ID: "ap-1", Question: "Change it?", Options: []string{"Yes", "No"}})
	r.h.WaitFor(r.c, "approval waits", taskEvent(task.ID, "approval"))
	draftSend(t, r.h, r.id, "no, something else", true)
	readUserMessage(t, r.conn, task.ID)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "approval.closed", Task: task.ID, ID: "ap-1", Reason: "superseded"})
	agentSays(t, r.conn, protocol.AgentMessage{Type: "message", Task: task.ID, Text: "확인해 볼게요"})
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	u := uiOf(t, r.h, r.id)
	if specOf(u, "habits") != r.saved || !strings.Contains(string(u.Drafts["habits"].Spec), "Read 20 pages") {
		t.Fatalf("the new run's put goes to the draft: %+v", u)
	}
}

// After a stop the fence holds the stopped screen and what it reads, even with an approval waiting in another task;
// another task's write and a write to a bundle the screen does not read go through.
func TestDraftFenceIsTheStoppedTasks(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	var other protocol.Task
	if s := r.h.API("POST", "/api/tasks", map[string]any{"agentId": r.id, "text": "book dinner"}, &other); s/100 != 2 {
		t.Fatalf("start: %d", s)
	}
	readTaskStart(t, r.conn, other.ID)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "approval", Task: other.ID, ID: "ap-9", Question: "Book it?", Options: []string{"Yes", "No"}})
	r.h.WaitFor(r.c, "approval waits", taskEvent(other.ID, "approval"))
	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("stop and discard: %d", s)
	}
	if ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: task.ID, Name: "habits", Data: json.RawMessage(`{"streak":0}`)}); ack.OK == nil || *ack.OK {
		t.Fatalf("with another task waiting, the stopped task's write is still refused: %+v", ack)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: other.ID, Name: "other", Data: json.RawMessage(`{"v":1}`)}), true)
	if ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":7}`)}); ack.OK == nil || *ack.OK {
		t.Fatalf("a write without a task to a bundle the stopped screen reads is refused: %+v", ack)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "weather", Data: json.RawMessage(`{"t":1}`)}), true)
	if u := uiOf(t, r.h, r.id); string(u.Data["weather"].Value) != `{"t":1}` || string(u.Data["habits"].Value) != `{"streak":3}` {
		t.Fatalf("a write without a task to a bundle the screen does not read goes through: %+v", u)
	}
}

// 멈추고 나가기 stops the chat even when there is no draft to drop.
func TestDraftStopWithoutADraft(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	if s := draftAction(r.h, r.id, "discard", false); s != http.StatusNoContent {
		t.Fatalf("discard: %d", s)
	}
	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("stop without a draft: %d", s)
	}
	for {
		if m := readServer(t, r.conn); m.Type == "cancel" && m.Task == task.ID {
			break
		}
	}
}

// A late write without a task after 저장 안 함 (a Hermes tool call already on its way) does not reach the tab.
func TestDraftLateUntaggedWriteAfterDiscard(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":9}`)}), true)
	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("stop and discard: %d", s)
	}
	lateWritesRefused(t, r)
}

// The same after 멈추고 저장: what lands late is not saved over what the person saw.
func TestDraftLateUntaggedWriteAfterStopAndSave(t *testing.T) {
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":9}`)}), true)
	if s := draftAction(r.h, r.id, "save", true); s != http.StatusNoContent {
		t.Fatalf("stop and save: %d", s)
	}
	if u := uiOf(t, r.h, r.id); string(u.Data["habits"].Value) != `{"streak":9}` {
		t.Fatalf("saved: %+v", u)
	}
	if ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":0}`)}); ack.OK == nil || *ack.OK {
		t.Fatalf("a late bundle write is refused: %+v", ack)
	}
	if u := uiOf(t, r.h, r.id); string(u.Data["habits"].Value) != `{"streak":9}` {
		t.Fatalf("the saved value stays: %+v", u)
	}
}

func lateWritesRefused(t *testing.T, r draftRig) {
	t.Helper()
	if ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}); ack.OK == nil || *ack.OK {
		t.Fatalf("a late screen put without a task is refused: %+v", ack)
	}
	if ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"streak":0}`)}); ack.OK == nil || *ack.OK {
		t.Fatalf("a late bundle put without a task is refused: %+v", ack)
	}
	u := uiOf(t, r.h, r.id)
	if specOf(u, "habits") != r.saved || string(u.Data["habits"].Value) != `{"streak":3}` {
		t.Fatalf("the tab stays as saved: %+v", u)
	}
}

// An agent's ui.revert during an edit goes to the draft only.
func TestDraftAgentRevertWhileDrafting(t *testing.T) {
	r := newDraftRig(t)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	live := specOf(uiOf(t, r.h, r.id), "habits")
	task := draftSend(t, r.h, r.id, "go back", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.revert", Task: task.ID, ID: "habits", To: 1}), true)
	u := uiOf(t, r.h, r.id)
	if specOf(u, "habits") != live || u.Drafts["habits"].Spec == nil || strings.Contains(string(u.Drafts["habits"].Spec), "Read 20 pages") {
		t.Fatalf("the revert waits in the draft, the tab stays: %+v", u)
	}
}

// An agent's ui.revert outside an edit adds one version, and says which.
func TestDraftAgentRevertAddsOneVersion(t *testing.T) {
	r := newDraftRig(t)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.revert", ID: "habits", To: 1})
	acked(t, ack, true)
	u := uiOf(t, r.h, r.id)
	if v := u.Screens[0].Version; v != 3 || !strings.Contains(ack.Reason+ack.Text, "as version 3") {
		t.Fatalf("one new version, named in the answer: version %d, ack %+v", v, ack)
	}
}

// The owner's list marks show in the draft too, so the edit and the agent see the row where the owner put it.
func TestDraftShowsListMarks(t *testing.T) {
	r := newDraftRig(t)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"saved":[{"title":"A"}],"read":[]}`)}), true)
	if s := r.h.API("PUT", "/api/agents/"+r.id+"/ui/data/habits/marks", map[string]any{"key": "title:A", "to": "read", "among": []string{"saved", "read"}}, nil); s != http.StatusOK {
		t.Fatalf("mark %d", s)
	}
	task := draftSend(t, r.h, r.id, "edit", true)
	readTaskStart(t, r.conn, task.ID)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"saved":[{"title":"A"}],"read":[],"n":1}`)}), true)
	d := uiOf(t, r.h, r.id).Drafts["habits"]
	if d.Data["habits"] == nil || !strings.Contains(string(d.Data["habits"].Value), `"read":[{"title":"A"}]`) {
		t.Fatalf("the draft bundle has the mark laid over: %+v", d.Data["habits"])
	}
	agentSays(t, r.conn, protocol.AgentMessage{Type: "ui.list"})
	for {
		m := readServer(t, r.conn)
		if m.Type != "ui.state" {
			continue
		}
		var st draftUI
		json.Unmarshal(m.UI, &st)
		if !strings.Contains(string(st.Data["habits"].Value), `"read":[{"title":"A"}]`) {
			t.Fatalf("the agent's ui.list of its draft has the mark laid over: %s", st.Data["habits"].Value)
		}
		break
	}
}

// Rows the user moves while a draft is open survive the draft: written before or after the move, listed in between, saved or discarded.
func TestDraftKeepsMovedRow(t *testing.T) {
	const live, noA, withC = `{"picks":[{"title":"A"}],"saved":[]}`, `{"picks":[{"title":"B"}],"saved":[]}`, `{"picks":[{"title":"C"}],"saved":[]}`
	for _, c := range []struct {
		name                     string
		before, list, after, end string
		want                     string
	}{
		{"draft put after the move", "", "", noA, "save", `{"picks":[{"title":"B"}],"saved":[{"title":"A"}]}`},
		{"draft put before the move", noA, "", "", "save", `{"picks":[{"title":"B"}],"saved":[{"title":"A"}]}`},
		{"draft put before and after", noA, "", withC, "save", `{"picks":[{"title":"C"}],"saved":[{"title":"A"}]}`},
		{"the list showed a draft without the row", noA, "list", withC, "save", `{"picks":[{"title":"C"}],"saved":[{"title":"A"}]}`},
		{"discarded, then a stale put", noA, "list", "", "discard", `{"picks":[{"title":"C"}],"saved":[{"title":"A"}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newDraftRig(t)
			put := func(v string) {
				t.Helper()
				acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(v)}), true)
			}
			put(live)
			task := draftSend(t, r.h, r.id, "edit", true)
			readTaskStart(t, r.conn, task.ID)
			if c.before != "" {
				put(c.before)
			}
			if s := r.h.API("PUT", "/api/agents/"+r.id+"/ui/data/habits/marks", map[string]any{"key": "title:A", "to": "saved", "among": []string{"picks"}}, nil); s != http.StatusOK {
				t.Fatalf("mark %d", s)
			}
			if c.list != "" {
				agentSays(t, r.conn, protocol.AgentMessage{Type: "ui.list"})
				for readServer(t, r.conn).Type != "ui.state" {
				}
			}
			if c.after != "" {
				ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(c.after)})
				acked(t, ack, true)
				if !strings.Contains(ack.Reason, "saved in the draft") || !strings.Contains(ack.Reason, "옮긴 줄 1개") {
					t.Fatalf("the ack says both that it went to the draft and that a row was kept: %s", ack.Reason)
				}
			}
			if s := draftAction(r.h, r.id, c.end, true); s != http.StatusNoContent {
				t.Fatalf("%s %d", c.end, s)
			}
			if c.end == "discard" {
				acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: "another", Name: "habits", Data: json.RawMessage(withC)}), true)
			}
			if got := string(uiOf(t, r.h, r.id).Data["habits"].Value); got != c.want {
				t.Fatalf("got %s\nwant %s", got, c.want)
			}
		})
	}
}

// A draft put that leaves the saved row in picks says the row stays saved, like a live put.
func TestDraftPutOverruledByMarkSaysSo(t *testing.T) {
	r := newDraftRig(t)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"picks":[{"title":"A"}],"saved":[]}`)}), true)
	task := draftSend(t, r.h, r.id, "edit", true)
	readTaskStart(t, r.conn, task.ID)
	if s := r.h.API("PUT", "/api/agents/"+r.id+"/ui/data/habits/marks", map[string]any{"key": "title:A", "to": "saved", "among": []string{"picks"}}, nil); s != http.StatusOK {
		t.Fatalf("mark %d", s)
	}
	ack := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "habits", Data: json.RawMessage(`{"picks":[{"title":"A"},{"title":"B"}],"saved":[]}`)})
	acked(t, ack, true)
	if !strings.Contains(ack.Reason, "saved in the draft") || !strings.Contains(ack.Reason, "그대로 뒀다: A") {
		t.Fatalf("the ack says the row stayed saved: %s", ack.Reason)
	}
}

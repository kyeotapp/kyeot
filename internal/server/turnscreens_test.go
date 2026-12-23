package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/coder/websocket"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

type linkRig struct {
	t    *testing.T
	h    *decktest.Harness
	id   string
	conn *websocket.Conn
}

func newLinkRig(t *testing.T) linkRig {
	h := decktest.New(t)
	c := h.ConnectClient()
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	h.WaitFor(c, "online", decktest.AgentState(a.Agent.ID, protocol.AgentIdle))
	return linkRig{t, h, a.Agent.ID, conn}
}

func (r linkRig) ask(room string) string {
	r.t.Helper()
	var task protocol.Task
	path, body := "/api/tasks", map[string]any{"agentId": r.id, "text": "go"}
	if room != "" {
		path, body = "/api/rooms/"+room+"/messages", map[string]any{"text": "go"}
	}
	if s := r.h.API("POST", path, body, &task); s != http.StatusCreated {
		r.t.Fatalf("task: %d", s)
	}
	readTaskStart(r.t, r.conn, task.ID)
	return task.ID
}

func (r linkRig) put(id, task string) {
	r.t.Helper()
	spec := fmt.Sprintf(`{"version":1,"id":%q,"title":"Title %s","icon":"star","blocks":[{"type":"text","text":"x"}]}`, id, id)
	acked(r.t, agentWrites(r.t, r.conn, protocol.AgentMessage{Type: "ui.put", Task: task, Screen: json.RawMessage(spec)}), true)
}

func (r linkRig) tool(task, phase string) {
	r.t.Helper()
	done := true
	agentSays(r.t, r.conn, protocol.AgentMessage{Type: "tool", Task: task, Call: "c", Phase: phase, Name: "terminal", Summary: "s", OK: &done})
}

// links are the task's screen events as "id how".
func (r linkRig) links(token, task string) []string {
	r.t.Helper()
	var events []protocol.Event
	s := 0
	if token == "" {
		s = r.h.API("GET", "/api/tasks/"+task+"/events", nil, &events)
	} else {
		s = r.h.APIAs(token, "GET", "/api/tasks/"+task+"/events", nil, &events)
	}
	if s != http.StatusOK {
		r.t.Fatalf("events: %d", s)
	}
	out := []string{}
	for _, e := range events {
		if e.Type != protocol.EventScreen {
			continue
		}
		var p struct{ ID, Title, Icon, How string }
		json.Unmarshal(e.Payload, &p)
		if p.Title == "" || e.Source != "agent" {
			r.t.Fatalf("screen event: %s %s", e.Source, e.Payload)
		}
		out = append(out, p.ID+" "+p.How)
	}
	return out
}

func (r linkRig) want(task string, want ...string) {
	r.t.Helper()
	if got := r.links("", task); !slices.Equal(got, want) {
		r.t.Fatalf("task links %v, want %v", got, want)
	}
}

// Every accepted write that makes or changes a screen leaves a link in the running conversation, though the write names no task.
func TestScreenWritesLinkTheirConversation(t *testing.T) {
	r := newLinkRig(t)
	r.put("early", "") // nothing running: no conversation to link from
	task := r.ask("")
	r.put("runs", "")
	r.put("runs", "")
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.revert", ID: "runs", To: 1}), true)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.template", ID: "habits"}), true)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.template", ID: "habits"}), true)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(`{"version":1,"id":"runs"}`)}), false)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.revert", ID: "runs", To: 99}), false)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "runs", Data: json.RawMessage(`{"v":1}`)}), true)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.remove", ID: "early"}), true)
	r.want(task, "runs made", "runs changed", "runs changed", "habits made", "habits kept")
}

// A new version of a composed part changes the screens that use it.
func TestPartWriteLinksItsScreens(t *testing.T) {
	r := newLinkRig(t)
	part := func(text string) {
		acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.part.put", Part: json.RawMessage(`{"version":1,"id":"line","title":"Line","params":{"text":{"kind":"text","default":"d"}},"blocks":[{"type":"heading","text":"` + text + `"},{"type":"text","text":{"$param":"text"}}]}`)}), true)
	}
	task := r.ask("")
	part("a")
	r.want(task)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(`{"version":1,"id":"user","title":"User","blocks":[{"type":"use","part":"line"}]}`)}), true)
	part("b")
	r.want(task, "user made", "user changed")
}

// With several conversations running, the write belongs to the one whose tool call is open; when that is not one, to none.
func TestScreenLinkPicksTheWorkingConversation(t *testing.T) {
	r := newLinkRig(t)
	a, b := r.ask(""), r.ask("")
	r.put("one", "")
	r.tool(a, "started")
	r.put("two", "")
	r.tool(b, "started")
	r.put("three", "")
	r.tool(a, "completed")
	r.put("four", "")
	r.put("five", a) // named: no guessing
	r.want(a, "two made", "five made")
	r.want(b, "four made")

	other := r.h.CreateAgent("B")
	conn, _ := dialAgent(t, r.h, other.Token)
	acked(t, agentWrites(t, conn, protocol.AgentMessage{Type: "ui.put", Task: a, Screen: json.RawMessage(`{"version":1,"id":"x","title":"X","blocks":[{"type":"text","text":"x"}]}`)}), true)
	r.want(a, "two made", "five made")
}

// A tab's own chat never links to that tab, and a write kept in a draft has nothing saved to link to.
func TestTabChatLinksOnlyOtherScreens(t *testing.T) {
	for _, draft := range []bool{false, true} {
		r := newDraftRig(t)
		l := linkRig{t, r.h, r.id, r.conn}
		task := draftSend(t, r.h, r.id, "edit", draft)
		readTaskStart(t, r.conn, task.ID)
		acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
		l.put("detail", "")
		l.want(task.ID, "detail made")
	}
}

// An untagged write kept in a tab edit's draft leaves no link in the other conversation at work either.
func TestDraftWriteLinksNoOtherConversation(t *testing.T) {
	r := newDraftRig(t)
	l := linkRig{t, r.h, r.id, r.conn}
	edit := draftSend(t, r.h, r.id, "edit", true)
	readTaskStart(t, r.conn, edit.ID)
	other := l.ask("")
	l.tool(other, "started")
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}), true)
	l.want(other)
	l.put("detail", "")
	l.want(other, "detail made")
}

// A write between a lone conversation's tool calls came from elsewhere, such as a routine; an agent that reports no tools keeps its links.
func TestScreenLinkNeedsTheToolOpen(t *testing.T) {
	r := newLinkRig(t)
	task := r.ask("")
	r.put("before", "")
	r.tool(task, "started")
	r.put("during", "")
	r.tool(task, "completed")
	r.put("routine", "")
	r.want(task, "before made", "during made")
}

// A screen link is not an answer: the task stays open when the agent goes idle, and a late link does not make it look new.
func TestScreenLinkIsNoAnswer(t *testing.T) {
	r := newLinkRig(t)
	get := func(id string) (task protocol.Task) {
		var all []protocol.Task
		r.h.API("GET", "/api/tasks", nil, &all)
		for _, x := range all {
			if x.ID == id {
				return x
			}
		}
		t.Fatal("no task " + id)
		return
	}
	id := r.ask("")
	r.put("runs", "")
	agentSays(t, r.conn, protocol.AgentMessage{Type: "status", State: protocol.AgentIdle})
	r.put("sync", id) // its ack: the idle before it is handled
	if got := get(id).State; got != protocol.TaskRunning {
		t.Fatalf("task %s after only a screen link, want running", got)
	}
	agentSays(t, r.conn, protocol.AgentMessage{Type: "message", Task: id, Text: "done"})
	agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: id, Result: "done"})
	r.put("sync2", "")
	before := get(id)
	r.put("late", id)
	if after := get(id); before.State != protocol.TaskDone || after.State != before.State || after.UpdatedAt != before.UpdatedAt {
		t.Fatalf("a late link changed the task: %+v, was %+v", after, before)
	}
	r.want(id, "runs made", "sync made", "late made")
}

// The link goes to the owner only: a room member reads the conversation without the owner's screens.
func TestRoomMemberGetsNoScreenLinks(t *testing.T) {
	r := newLinkRig(t)
	room := makeRoom(t, r.h, "Contest", r.id)
	tok := invite(t, r.h, "Alice")
	shareRoom(t, r.h, room.ID, tok)
	mine, theirs := r.h.ConnectClient(), r.h.ConnectClientAs(tok)
	task := r.ask(room.ID)
	r.put("runs", "")
	agentSays(t, r.conn, protocol.AgentMessage{Type: "message", Task: task, Text: "done"})
	r.h.WaitFor(mine, "link", taskEvent(task, protocol.EventScreen))
	r.h.WaitFor(theirs, "answer", func(m protocol.ClientMessage) bool {
		if taskEvent(task, protocol.EventScreen)(m) {
			t.Fatal("a member was sent the owner's screen")
		}
		return taskEvent(task, "message")(m)
	})
	r.want(task, "runs made")
	if got := r.links(tok, task); len(got) != 0 {
		t.Fatalf("a member reads the owner's screens: %v", got)
	}
}

package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/fakeagent"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

// lifecycleRig is one agent, one screen and one task waiting on approval ap-1.
type lifecycleRig struct {
	h     *decktest.Harness
	c     *decktest.Client
	a     decktest.Created
	agent *fakeagent.Agent
	task  protocol.Task
	marks int
}

func newLifecycleRig(t *testing.T) *lifecycleRig {
	t.Helper()
	h := decktest.New(t)
	r := &lifecycleRig{h: h, a: h.CreateAgent("bot"), c: h.ConnectClient()}
	r.agent = rawAgent(t, h, r.a.Token)
	h.WaitFor(r.c, "idle", decktest.AgentState(r.a.Agent.ID, "idle"))
	h.API("POST", "/api/tasks", map[string]string{"agentId": r.a.Agent.ID, "text": "clean up"}, &r.task)
	r.ask("ap-1")
	h.WaitFor(r.c, "waiting", decktest.TaskState(r.task.ID, "waiting"))
	return r
}

func (r *lifecycleRig) send(m protocol.AgentMessage) {
	m.Task = r.task.ID
	r.agent.Send(context.Background(), m)
}

func (r *lifecycleRig) ask(id string) {
	r.send(protocol.AgentMessage{Type: "approval", ID: id, Question: "Delete " + id + "?", Options: []string{"Yes", "No"}})
}

// sync waits until everything the agent sent before has been handled.
func (r *lifecycleRig) sync() {
	r.marks++
	mark := []byte("mark-" + string(rune('a'+r.marks)))
	r.send(protocol.AgentMessage{Type: "message", Text: string(mark)})
	r.h.WaitFor(r.c, string(mark), func(m protocol.ClientMessage) bool {
		return m.Type == "event" && m.Event.TaskID == r.task.ID && bytes.Contains(m.Event.Payload, mark)
	})
}

func (r *lifecycleRig) pending(t *testing.T) []string {
	t.Helper()
	var list []protocol.Event
	r.h.API("GET", "/api/approvals", nil, &list)
	var ids []string
	for _, e := range list {
		var p struct{ ID string }
		json.Unmarshal(e.Payload, &p)
		ids = append(ids, p.ID)
	}
	return ids
}

func (r *lifecycleRig) answer(id string) int {
	return r.h.API("POST", "/api/tasks/"+r.task.ID+"/approvals/"+id, map[string]string{"choice": "Yes"}, nil)
}

func (r *lifecycleRig) state() string {
	var tasks []protocol.Task
	r.h.API("GET", "/api/tasks", nil, &tasks)
	for _, x := range tasks {
		if x.ID == r.task.ID {
			return x.State
		}
	}
	return ""
}

func (r *lifecycleRig) closedReasons() []string {
	var events []protocol.Event
	r.h.API("GET", "/api/tasks/"+r.task.ID+"/events", nil, &events)
	var out []string
	for _, e := range events {
		if e.Type == "approval.closed" {
			var p struct{ ID, Reason string }
			json.Unmarshal(e.Payload, &p)
			out = append(out, p.ID+":"+p.Reason)
		}
	}
	return out
}

func eqList(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %v, want %v", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
}

// The reported bug: an approval left open when the turn ended came back live once the next turn asked something.
func TestApprovalFromEndedTurnStaysClosed(t *testing.T) {
	r := newLifecycleRig(t)
	r.send(protocol.AgentMessage{Type: "task.end", Result: "done"})
	r.h.WaitFor(r.c, "done", decktest.TaskState(r.task.ID, "done"))
	r.h.API("POST", "/api/tasks/"+r.task.ID+"/messages", map[string]string{"text": "again"}, nil)
	r.ask("ap-2")
	r.h.WaitFor(r.c, "waiting again", decktest.TaskState(r.task.ID, "waiting"))
	eqList(t, "pending", r.pending(t), "ap-2")
	if s := r.answer("ap-1"); s != http.StatusNotFound {
		t.Fatalf("answering the ended turn's approval: %d", s)
	}
}

func TestApprovalCancelledTurnStaysClosed(t *testing.T) {
	r := newLifecycleRig(t)
	r.h.API("POST", "/api/tasks/"+r.task.ID+"/cancel", nil, nil)
	r.h.WaitFor(r.c, "cancelled", decktest.TaskState(r.task.ID, "cancelled"))
	r.h.API("POST", "/api/tasks/"+r.task.ID+"/messages", map[string]string{"text": "again"}, nil)
	r.ask("ap-2")
	r.h.WaitFor(r.c, "waiting again", decktest.TaskState(r.task.ID, "waiting"))
	eqList(t, "pending", r.pending(t), "ap-2")
}

// An agent that stops waiting (its time limit) closes the approval on the server: no live buttons, and the task runs on.
func TestAgentExpiredApprovalCloses(t *testing.T) {
	r := newLifecycleRig(t)
	r.send(protocol.AgentMessage{Type: "approval.closed", ID: "ap-1", Reason: "expired"})
	r.h.WaitFor(r.c, "running", decktest.TaskState(r.task.ID, "running"))
	r.send(protocol.AgentMessage{Type: "approval.closed", ID: "ap-1", Reason: "expired"}) // twice: stored once
	r.send(protocol.AgentMessage{Type: "approval.closed", ID: "nope"})                    // unknown id: ignored
	r.sync()
	eqList(t, "pending", r.pending(t))
	eqList(t, "closed", r.closedReasons(), "ap-1:expired")
	if s := r.answer("ap-1"); s != http.StatusNotFound {
		t.Fatalf("answering an expired approval: %d", s)
	}
}

// With two open approvals, closing one keeps the task waiting on the other.
func TestAgentClosedOneOfTwoKeepsWaiting(t *testing.T) {
	r := newLifecycleRig(t)
	r.ask("ap-2")
	r.send(protocol.AgentMessage{Type: "approval.closed", ID: "ap-1", Reason: "withdrawn"})
	r.sync()
	eqList(t, "pending", r.pending(t), "ap-2")
	if s := r.state(); s != "waiting" {
		t.Fatalf("state %s", s)
	}
}

// Unlinking the agent fails its open tasks and closes their approvals, so restoring it does not bring them back live.
func TestUnlinkThenRestoreLeavesNoLiveApproval(t *testing.T) {
	r := newLifecycleRig(t)
	if s := r.h.API("DELETE", "/api/agents/"+r.a.Agent.ID, nil, nil); s != http.StatusNoContent && s != http.StatusOK {
		t.Fatalf("unlink: %d", s)
	}
	if s := r.h.API("POST", "/api/agents/"+r.a.Agent.ID+"/restore", nil, nil); s != http.StatusOK {
		t.Fatalf("restore: %d", s)
	}
	eqList(t, "pending", r.pending(t))
	if s := r.state(); s != "failed" {
		t.Fatalf("state after unlink and restore: %s", s)
	}
	eqList(t, "closed", r.closedReasons(), "ap-1:ended")
}

// Two screens answer the same approval at once: one wins, the other is told it is gone (the app then redraws).
func TestTwoScreensAnswerAtOnce(t *testing.T) {
	r := newLifecycleRig(t)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Add(1)
		go func() { defer wg.Done(); codes[i] = r.answer("ap-1") }()
	}
	wg.Wait()
	ok, gone := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusNoContent:
			ok++
		case http.StatusNotFound:
			gone++
		}
	}
	if ok != 1 || gone != 1 {
		t.Fatalf("codes %v", codes)
	}
}

// An approval the agent sent before it saw the cancel arrives on a finished task. It must not come back live when the
// task reopens, nor keep the task waiting after the next approval is answered.
func TestLateApprovalOnFinishedTaskStaysClosed(t *testing.T) {
	r := newLifecycleRig(t)
	r.h.API("POST", "/api/tasks/"+r.task.ID+"/cancel", nil, nil)
	r.h.WaitFor(r.c, "cancelled", decktest.TaskState(r.task.ID, "cancelled"))
	r.ask("ap-late")
	r.sync()
	r.h.API("POST", "/api/tasks/"+r.task.ID+"/messages", map[string]string{"text": "again"}, nil)
	r.ask("ap-3")
	r.h.WaitFor(r.c, "waiting again", decktest.TaskState(r.task.ID, "waiting"))
	eqList(t, "pending", r.pending(t), "ap-3")
	if s := r.answer("ap-3"); s != http.StatusNoContent {
		t.Fatalf("answer ap-3: %d", s)
	}
	if s := r.state(); s != "running" {
		t.Fatalf("state after answering the only live approval: %s", s)
	}
}

package hermesbridge_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/hermesbridge"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

// Hermes sends nothing when its approval wait runs out; the run carries on as if denied. The bridge closes the
// approval on the deck before then, so the app shows it closed and the server refuses a late answer.
func TestBridgeClosesApprovalHermesStopsWaitingOn(t *testing.T) {
	h := decktest.New(t)
	hermes, hermesURL := newFakeHermes(t)
	c := h.ConnectClient()
	agent := startBridgeWith(t, h, hermesbridge.Config{HermesURL: hermesURL, HermesKey: hermesKey, ApprovalWait: 300 * time.Millisecond})
	h.WaitFor(c, "bridge idle", decktest.AgentState(agent.Agent.ID, "idle"))
	task, id := waitApproval(t, h, c, agent.Agent.ID)
	h.WaitFor(c, "expired", eventWith(task.ID, "approval.closed", `"expired"`))
	h.WaitFor(c, "running", decktest.TaskState(task.ID, "running"))
	h.WaitFor(c, "bridge working", decktest.AgentState(agent.Agent.ID, "working"))
	var pending []protocol.Event
	h.API("GET", "/api/approvals", nil, &pending)
	if len(pending) != 0 {
		t.Fatalf("still pending after expiry: %d", len(pending))
	}
	if s := h.API("POST", "/api/tasks/"+task.ID+"/approvals/"+id, map[string]string{"choice": "한 번 허용"}, nil); s != http.StatusNotFound {
		t.Fatalf("late answer: %d", s)
	}
	hermes.push("run_1", "run.completed", map[string]any{"output": "Approval timed out, nothing deleted"})
	h.WaitFor(c, "task done", decktest.TaskState(task.ID, "done"))
	if _, approvals, _ := hermes.snapshot(); len(approvals) != 0 {
		t.Fatalf("hermes got an answer: %v", approvals)
	}
}

// A message while waiting makes the bridge deny the approval to Hermes; the deck must close it too, before the new run's reply.
func TestBridgeMessageWhileWaitingClosesApproval(t *testing.T) {
	h, c, _, agent := approvalSetup(t, nil)
	task, _ := waitApproval(t, h, c, agent.Agent.ID)
	h.API("POST", "/api/tasks/"+task.ID+"/messages", map[string]string{"text": "never mind, do something else"}, nil)
	h.WaitFor(c, "withdrawn", eventWith(task.ID, "approval.closed", `"withdrawn"`))
	var pending []protocol.Event
	h.API("GET", "/api/approvals", nil, &pending)
	if len(pending) != 0 {
		t.Fatalf("still pending after the message: %d", len(pending))
	}
	h.WaitFor(c, "new run reply", eventWith(task.ID, "message", "Continuing replying"))
	h.WaitFor(c, "task done", decktest.TaskState(task.ID, "done"))
}

// A choice question left by a run another run took over can no longer be answered; it closes when that run ends.
func TestBridgeClosesChoiceOfReplacedRun(t *testing.T) {
	h, c, hermes, agent := approvalSetup(t, nil)
	var task protocol.Task
	h.API("POST", "/api/tasks", map[string]string{"agentId": agent.Agent.ID, "text": "choose the login method"}, &task)
	h.WaitFor(c, "choice", eventWith(task.ID, "approval", `"kind":"choice"`))
	h.API("POST", "/api/tasks/"+task.ID+"/messages", map[string]string{"text": "a long answer please"}, nil) // steer 409: a new run takes over and keeps going
	h.WaitFor(c, "new run draft", func(m protocol.ClientMessage) bool { return m.Type == "draft" && m.TaskID == task.ID })
	hermes.push("run_1", "run.completed", map[string]any{"output": ""})
	h.WaitFor(c, "withdrawn", eventWith(task.ID, "approval.closed", `"withdrawn"`))
	var pending []protocol.Event
	h.API("GET", "/api/approvals", nil, &pending)
	if len(pending) != 0 {
		t.Fatalf("choice still pending: %d", len(pending))
	}
}

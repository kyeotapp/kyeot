package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

func (r *lifecycleRig) say(t *testing.T, text string) {
	t.Helper()
	if s := r.h.API("POST", "/api/tasks/"+r.task.ID+"/messages", map[string]string{"text": text}, nil); s != http.StatusNoContent {
		t.Fatalf("message: %d", s)
	}
}

// heard reads what the agent gets until the message text, then every answer up to the marker message.
func (r *lifecycleRig) heard(t *testing.T, until string) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out []string
	for {
		var m protocol.ServerMessage
		if err := wsjson.Read(ctx, r.agent.Conn, &m); err != nil {
			t.Fatalf("agent read: %v after %v", err, out)
		}
		switch m.Type {
		case "user_message":
			if m.Text == until {
				return out
			}
			out = append(out, "say:"+m.Text)
		case "approval_result":
			out = append(out, m.ID+":"+m.Choice)
		}
	}
}

// A message instead of an answer refuses the open request, even when the words say yes, and the agent is told.
func TestMessageRefusesOpenApproval(t *testing.T) {
	r := newLifecycleRig(t)
	r.say(t, "Yes")
	eqList(t, "pending", r.pending(t))
	if s := r.state(); s != "running" {
		t.Fatalf("state %s", s)
	}
	if s := r.answer("ap-1"); s != http.StatusNotFound {
		t.Fatalf("answering the refused approval: %d", s)
	}
	r.say(t, "end")
	eqList(t, "agent heard", r.heard(t, "end"), "say:Yes", "ap-1:No")
}

func TestMessageLeavesQuestionsAndUnrefusableOpen(t *testing.T) {
	r := newLifecycleRig(t)
	r.send(protocol.AgentMessage{Type: "approval", Kind: "choice", ID: "pick", Question: "Which?", Options: []string{"A", "No"}})
	r.send(protocol.AgentMessage{Type: "approval", ID: "odd", Question: "Go on?", Options: []string{"Go", "Always deny"}})
	r.sync()
	r.say(t, "wait")
	eqList(t, "pending", r.pending(t), "pick", "odd")
	if s := r.state(); s != "waiting" {
		t.Fatalf("state %s", s)
	}
	r.say(t, "end")
	eqList(t, "agent heard", r.heard(t, "end"), "say:wait", "ap-1:No")
}

// A room member may talk in the owner's task but not answer its approvals, so their words refuse nothing.
func TestMemberMessageRefusesNothing(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("bot")
	c := h.ConnectClient()
	r := &lifecycleRig{h: h, a: a, c: c, agent: rawAgent(t, h, a.Token)}
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))
	var room protocol.Room
	h.API("POST", "/api/rooms", map[string]any{"name": "Shared", "agentId": a.Agent.ID}, &room)
	tok := invite(t, h, "Bob")
	var inv struct{ Code string }
	h.API("POST", "/api/rooms/"+room.ID+"/invite", nil, &inv)
	h.APIAs(tok, "POST", "/api/rooms/join", map[string]string{"code": inv.Code}, nil)
	var members []struct{ OwnerID string }
	h.API("GET", "/api/rooms/"+room.ID+"/members", nil, &members)
	h.API("PATCH", "/api/rooms/"+room.ID+"/members/"+members[0].OwnerID, map[string]string{"role": "agent"}, nil)
	h.API("POST", "/api/rooms/"+room.ID+"/messages", map[string]any{"text": "tidy", "ask": true}, &r.task)
	r.ask("ap-1")
	h.WaitFor(c, "waiting", decktest.TaskState(r.task.ID, "waiting"))
	if s := h.APIAs(tok, "POST", "/api/tasks/"+r.task.ID+"/messages", map[string]string{"text": "no, stop"}, nil); s != http.StatusNoContent {
		t.Fatalf("member message: %d", s)
	}
	eqList(t, "pending", r.pending(t), "ap-1")
}

func TestRefusalRecordedAsAnswer(t *testing.T) {
	r := newLifecycleRig(t)
	r.say(t, "show me first")
	var events []protocol.Event
	r.h.API("GET", "/api/tasks/"+r.task.ID+"/events", nil, &events)
	last := events[len(events)-1]
	var p struct{ ID, Choice string }
	json.Unmarshal(last.Payload, &p)
	if last.Type != "approval_result" || last.Source != "user" || p.ID != "ap-1" || p.Choice != "No" {
		t.Fatalf("last event %s %s %s", last.Type, last.Source, last.Payload)
	}
}

// Only a label that is a refusal as a whole is picked for the person.
func TestMessageNeverPicksAnAction(t *testing.T) {
	r := newLifecycleRig(t)
	r.say(t, "clear ap-1")
	var want []string
	for _, options := range [][]string{
		{"Stop", "Don't reject, continue"}, {"중단", "거부하지 않고 진행"}, {"Approve PR", "Reject PR"}, {"승인 메일 보내기", "거절 메일 보내기"},
	} {
		want = append(want, options[1])
		r.send(protocol.AgentMessage{Type: "approval", ID: options[1], Question: "Which way?", Options: options})
	}
	r.sync()
	r.say(t, "wait, show me first")
	eqList(t, "pending", r.pending(t), want...)
	r.say(t, "end")
	eqList(t, "agent heard", r.heard(t, "end"), "say:clear ap-1", "ap-1:No", "say:wait, show me first")
}

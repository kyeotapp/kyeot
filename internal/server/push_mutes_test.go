package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
)

const iosToken2 = "1122334455667788990011223344556677889900112233445566778899001122"

type mutes struct {
	Agents map[string]struct {
		Off   bool
		Kinds []string
	}
}

func mute(t *testing.T, h *decktest.Harness, token, agentID string, off bool, kinds ...string) {
	t.Helper()
	if kinds == nil {
		kinds = []string{}
	}
	if s := h.APIAs(token, "PUT", "/api/push/mutes/"+agentID, map[string]any{"off": off, "kinds": kinds}, nil); s != http.StatusNoContent {
		t.Fatalf("mute %s: %d", agentID, s)
	}
}

func TestMutedAgentGetsNoPushOthersDo(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	b := h.CreateAgent("Agent B")
	registerDevice(t, h, iosToken, "sandbox") // no deviceId: how an older app registers
	agentA := h.StartFakeAgent(a.Token)
	agentB := h.StartFakeAgent(b.Token)
	mute(t, h, decktest.OwnerToken, a.Agent.ID, true)

	ctx := context.Background()
	openTask(agentA, "ta")
	agentA.Send(ctx, protocol.AgentMessage{Type: "approval", Task: "ta", ID: "x1", Question: "Pay?", Options: []string{"Yes", "No"}})
	agentA.Send(ctx, protocol.AgentMessage{Type: "routine.run", Routine: "job1", Run: "r1", Text: "routine"})
	noPush(t, f)

	openTask(agentB, "tb")
	agentB.Send(ctx, protocol.AgentMessage{Type: "approval", Task: "tb", ID: "x2", Question: "Send?", Options: []string{"Yes", "No"}})
	if s := nextPush(t, f); s.notice.AgentID != b.Agent.ID || s.device.Token != iosToken {
		t.Fatalf("other agent's push: %+v", s)
	}

	mute(t, h, decktest.OwnerToken, a.Agent.ID, false) // back on
	agentA.Send(ctx, protocol.AgentMessage{Type: "task.end", Task: "ta", Result: "done"})
	if s := nextPush(t, f); s.notice.AgentID != a.Agent.ID {
		t.Fatalf("unmuted push: %+v", s.notice)
	}
}

func TestMutedKindOnly(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)
	mute(t, h, decktest.OwnerToken, a.Agent.ID, false, "approval", "routine")

	ctx := context.Background()
	openTask(agent, "t1", "Reply")
	agent.Send(ctx, protocol.AgentMessage{Type: "approval", Task: "t1", ID: "x1", Question: "Pay?", Options: []string{"Yes", "No"}})
	agent.Send(ctx, protocol.AgentMessage{Type: "routine.run", Routine: "job1", Run: "r1", Text: "routine", OK: new(bool)}) // routine.failed is a routine too
	noPush(t, f)
	agent.Send(ctx, protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "failed"})
	if s := nextPush(t, f); s.notice.Kind != "task.failed" {
		t.Fatalf("answer push: %+v", s.notice)
	}
}

func TestOldAppRegistrationUnchangedWithoutMutes(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	b := h.CreateAgent("Agent B")
	registerDevice(t, h, iosToken, "production")
	agent := h.StartFakeAgent(a.Token)
	mute(t, h, decktest.OwnerToken, b.Agent.ID, true) // a row for another agent must not touch this one

	openTask(agent, "t1", "Reply")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "done"})
	if s := nextPush(t, f); s.device.Token != iosToken || s.device.Env != "production" || s.notice.Kind != "task.done" {
		t.Fatalf("push: %+v", s)
	}
}

func TestMemberMuteSilencesOnlyThatMember(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)
	tok2 := invite(t, h, "Bob")
	if s := h.APIAs(tok2, "POST", "/api/devices", map[string]string{"token": iosToken2, "platform": "ios", "env": "sandbox"}, nil); s != http.StatusOK {
		t.Fatalf("bob device: %d", s)
	}
	var room protocol.Room
	h.API("POST", "/api/rooms", map[string]any{"name": "Contest", "agentId": a.Agent.ID, "routineIds": []string{"job1"}}, &room)
	var inv struct{ Code string }
	h.API("POST", "/api/rooms/"+room.ID+"/invite", nil, &inv)
	if s := h.APIAs(tok2, "POST", "/api/rooms/join", map[string]string{"code": inv.Code}, nil); s != http.StatusOK {
		t.Fatalf("join: %d", s)
	}

	run := func(id string) map[string]bool {
		agent.Send(context.Background(), protocol.AgentMessage{Type: "routine.run", Routine: "job1", RoutineName: "contest", Run: id, Text: "result " + id})
		got := map[string]bool{}
		got[nextPush(t, f).device.Token] = true
		select {
		case s := <-f.got:
			got[s.device.Token] = true
		case <-time.After(300 * time.Millisecond): // quiet: no second push when the member muted
		}
		return got
	}
	if got := run("r1"); !got[iosToken] || !got[iosToken2] {
		t.Fatalf("before mute both get it: %v", got)
	}
	mute(t, h, tok2, a.Agent.ID, false, "routine")
	if got := run("r2"); !got[iosToken] || got[iosToken2] {
		t.Fatalf("after Bob mutes only the owner gets it: %v", got)
	}
	var m mutes
	h.API("GET", "/api/push/mutes", nil, &m)
	if len(m.Agents) != 0 {
		t.Fatalf("Bob's choice leaked to the owner: %+v", m)
	}

	var me struct{ OwnerID string }
	h.APIAs(tok2, "GET", "/api/me", nil, &me)
	if s := h.APIAs(tok2, "DELETE", "/api/rooms/"+room.ID+"/members/"+me.OwnerID, nil, nil); s != http.StatusNoContent {
		t.Fatalf("Bob leaves the room: %d", s)
	}
	m = mutes{}
	h.APIAs(tok2, "GET", "/api/push/mutes", nil, &m)
	if len(m.Agents) != 0 {
		t.Fatalf("a room Bob left still lists its agent: %+v", m)
	}
	if s := h.APIAs(tok2, "DELETE", "/api/me", nil, nil); s != http.StatusNoContent {
		t.Fatalf("Bob leaves with a mute row: %d", s)
	}
}

func TestPushMuteRoutes(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	put := func(token, id string, body any) int { return h.APIAs(token, "PUT", "/api/push/mutes/"+id, body, nil) }

	var m mutes
	if s := h.API("GET", "/api/push/mutes", nil, &m); s != http.StatusOK || len(m.Agents) != 0 {
		t.Fatalf("empty: %d %+v", s, m)
	}
	for _, body := range []any{
		map[string]any{"off": true},
		map[string]any{"kinds": []string{}},
		map[string]any{"off": false, "kinds": []string{"join"}},
		map[string]any{"off": false, "kinds": []string{"task.done"}},
	} {
		if s := put(decktest.OwnerToken, a.Agent.ID, body); s != http.StatusBadRequest {
			t.Fatalf("%v: %d", body, s)
		}
	}
	if s := put(decktest.OwnerToken, "nope", map[string]any{"off": true, "kinds": []string{}}); s != http.StatusNotFound {
		t.Fatalf("unknown agent: %d", s)
	}
	tok2 := invite(t, h, "Bob")
	if s := put(tok2, a.Agent.ID, map[string]any{"off": true, "kinds": []string{}}); s != http.StatusNotFound {
		t.Fatalf("someone else's agent: %d", s)
	}

	mute(t, h, decktest.OwnerToken, a.Agent.ID, true, "routine", "approval", "routine")
	h.API("GET", "/api/push/mutes", nil, &m)
	got := m.Agents[a.Agent.ID]
	if !got.Off || len(got.Kinds) != 2 || got.Kinds[0] != "approval" || got.Kinds[1] != "routine" {
		t.Fatalf("stored: %+v", m)
	}
	mute(t, h, decktest.OwnerToken, a.Agent.ID, false)
	m = mutes{}
	h.API("GET", "/api/push/mutes", nil, &m)
	if len(m.Agents) != 0 {
		t.Fatalf("all on leaves no row: %+v", m)
	}

	mute(t, h, decktest.OwnerToken, a.Agent.ID, true)
	if s := h.API("DELETE", "/api/agents/"+a.Agent.ID, nil, nil); s != http.StatusNoContent {
		t.Fatalf("unlink: %d", s)
	}
	if s := h.API("DELETE", "/api/agents/"+a.Agent.ID+"/removed", nil, nil); s != http.StatusNoContent {
		t.Fatalf("purge with a mute row: %d", s)
	}
	m = mutes{}
	h.API("GET", "/api/push/mutes", nil, &m)
	if len(m.Agents) != 0 {
		t.Fatalf("purge leaves the row: %+v", m)
	}
}

func TestPushMuteFeature(t *testing.T) {
	h := decktest.NewWith(t, func(o *server.Options) { o.Version = "0.1.0" })
	var v struct{ Features []string }
	h.API("GET", "/version", nil, &v)
	for _, f := range v.Features {
		if f == "push.mute" {
			return
		}
	}
	t.Fatalf("push.mute missing: %v", v.Features)
}

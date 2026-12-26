package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

func startVia(t *testing.T, h *decktest.Harness, agentID string, via any, quiet bool, want int) protocol.Task {
	t.Helper()
	var task protocol.Task
	if s := h.API("POST", "/api/tasks", map[string]any{"agentId": agentID, "text": "Refresh the numbers", "via": via, "quiet": quiet}, &task); s != want {
		t.Fatalf("start task via %v: %d, want %d", via, s, want)
	}
	return task
}

func TestTaskViaIsKeptOnTaskAndStartEvent(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)
	putHabits(t, h, a.Agent.ID)

	task := startVia(t, h, a.Agent.ID, map[string]string{"kind": "refresh", "screen": "habits", "title": "spoofed"}, false, http.StatusCreated)
	if m := readTaskStart(t, conn, task.ID); m.Text != "Refresh the numbers\n(guide: from-the-app)" {
		t.Fatalf("agent gets the words as sent, then the line naming the page for words from the app: %+v", m)
	}
	want := protocol.TaskVia{Kind: "refresh", Screen: "habits", Title: "Habits"}
	if task.Via == nil || *task.Via != want {
		t.Fatalf("created task via: %+v", task.Via)
	}
	var tasks []protocol.Task
	h.API("GET", "/api/tasks", nil, &tasks)
	if len(tasks) != 1 || tasks[0].Via == nil || *tasks[0].Via != want {
		t.Fatalf("listed task via: %+v", tasks)
	}
	var events []protocol.Event
	h.API("GET", "/api/tasks/"+task.ID+"/events", nil, &events)
	var start struct {
		Text string            `json:"text"`
		Via  *protocol.TaskVia `json:"via"`
	}
	if len(events) == 0 || json.Unmarshal(events[0].Payload, &start) != nil || start.Via == nil || *start.Via != want {
		t.Fatalf("task.start event via: %+v", events)
	}
	if start.Text != "Refresh the numbers" || task.Title != "Refresh the numbers" {
		t.Fatalf("the stored words and the title stay as the person's app sent them: %q, %q", start.Text, task.Title)
	}

	gone := startVia(t, h, a.Agent.ID, map[string]string{"kind": "check", "screen": "nope"}, true, http.StatusCreated)
	if gone.Via == nil || gone.Via.Title != "" || gone.Via.Screen != "nope" {
		t.Fatalf("an unknown screen still goes through, without a title: %+v", gone.Via)
	}

	typed := startQuiet(t, h, a.Agent.ID, "hello", false)
	if typed.Via != nil {
		t.Fatalf("typed words carry no via: %+v", typed.Via)
	}
	if m := readTaskStart(t, conn, typed.ID); m.Text != "hello" {
		t.Fatalf("typed words reach the agent unchanged: %+v", m)
	}
}

func TestTaskViaDropsBadShapeAndStillStarts(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	dialAgent(t, h, a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)
	for _, via := range []map[string]string{{"kind": "typed", "screen": "habits"}, {"kind": "refresh"}, {"kind": "refresh", "screen": "Not An Id!"}} {
		if task := startVia(t, h, a.Agent.ID, via, false, http.StatusCreated); task.Via != nil {
			t.Fatalf("a malformed via %v is dropped: %+v", via, task.Via)
		}
	}
}

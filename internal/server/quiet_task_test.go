package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

func startQuiet(t *testing.T, h *decktest.Harness, agentID, text string, quiet bool) protocol.Task {
	t.Helper()
	var task protocol.Task
	if s := h.API("POST", "/api/tasks", map[string]any{"agentId": agentID, "text": text, "quiet": quiet}, &task); s != http.StatusCreated {
		t.Fatalf("start task: %d", s)
	}
	return task
}

func readTaskStart(t *testing.T, conn *websocket.Conn, id string) protocol.ServerMessage {
	t.Helper()
	for {
		if m := readServer(t, conn); m.Type == "task.start" && m.Task == id {
			return m
		}
	}
}

func agentSays(t *testing.T, conn *websocket.Conn, msgs ...protocol.AgentMessage) {
	t.Helper()
	for _, m := range msgs {
		if err := wsjson.Write(context.Background(), conn, m); err != nil {
			t.Fatalf("agent write: %v", err)
		}
	}
}

func aboutTask(m protocol.ClientMessage, id string) bool {
	return (m.Task != nil && m.Task.ID == id) || (m.Event != nil && m.Event.TaskID == id) || m.TaskID == id
}

func TestQuietTaskStaysOffScreensUntilApproval(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	c := h.ConnectClient()
	conn, _ := dialAgent(t, h, a.Token)
	h.WaitFor(c, "online", func(m protocol.ClientMessage) bool {
		return m.Type == "agent" && m.Agent.ID == a.Agent.ID && m.Agent.State != "offline"
	})

	quiet := startQuiet(t, h, a.Agent.ID, "Water 2L done\nStretching undone", true)
	if m := readTaskStart(t, conn, quiet.ID); !m.Quiet || m.Text != "Water 2L done\nStretching undone" {
		t.Fatalf("agent task.start: %+v", m)
	}
	agentSays(t, conn,
		protocol.AgentMessage{Type: "draft", Task: quiet.ID, Text: "Not"},
		protocol.AgentMessage{Type: "message", Task: quiet.ID, Text: "Noted"},
		protocol.AgentMessage{Type: "task.end", Task: quiet.ID, Result: protocol.TaskDone})

	// Agent messages are handled in order, so once the loud task's reply shows up the quiet ones are done
	loud := startQuiet(t, h, a.Agent.ID, "hello", false)
	readTaskStart(t, conn, loud.ID)
	agentSays(t, conn, protocol.AgentMessage{Type: "message", Task: loud.ID, Text: "hi"})
	h.WaitFor(c, "loud reply", func(m protocol.ClientMessage) bool {
		if aboutTask(m, quiet.ID) {
			t.Fatalf("quiet task reached the screen: %+v", m)
		}
		return m.Type == "event" && m.Event.TaskID == loud.ID && m.Event.Type == "message"
	})

	var tasks []protocol.Task
	h.API("GET", "/api/tasks", nil, &tasks)
	if len(tasks) != 1 || tasks[0].ID != loud.ID {
		t.Fatalf("list should hold only the loud task: %+v", tasks)
	}
	var events []protocol.Event
	if s := h.API("GET", "/api/tasks/"+quiet.ID+"/events", nil, &events); s != http.StatusOK || len(events) != 3 {
		t.Fatalf("quiet history is kept: %d %+v", s, events)
	}

	ask := startQuiet(t, h, a.Agent.ID, "Pay rent done", true)
	readTaskStart(t, conn, ask.ID)
	agentSays(t, conn, protocol.AgentMessage{Type: "approval", Task: ask.ID, ID: "a1", Question: "Transfer now?", Options: []string{"Yes", "No"}})
	h.WaitAll(c, "approval surfaces the task",
		func(m protocol.ClientMessage) bool { return m.Type == "task" && m.Task.ID == ask.ID },
		func(m protocol.ClientMessage) bool {
			return m.Type == "event" && m.Event.TaskID == ask.ID && m.Event.Type == "approval"
		})
	h.API("GET", "/api/tasks", nil, &tasks)
	if len(tasks) != 2 {
		t.Fatalf("approval task should be listed: %+v", tasks)
	}
}

func TestQuietTaskSendsNoPush(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("A")
	registerDevice(t, h, iosToken, "sandbox")
	conn, _ := dialAgent(t, h, a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)

	quiet := startQuiet(t, h, a.Agent.ID, "Water 2L done", true)
	readTaskStart(t, conn, quiet.ID)
	agentSays(t, conn,
		protocol.AgentMessage{Type: "message", Task: quiet.ID, Text: "Noted"},
		protocol.AgentMessage{Type: "task.end", Task: quiet.ID, Result: protocol.TaskDone})
	noPush(t, f)

	loud := startQuiet(t, h, a.Agent.ID, "hello", false)
	readTaskStart(t, conn, loud.ID)
	agentSays(t, conn,
		protocol.AgentMessage{Type: "message", Task: loud.ID, Text: "hi"},
		protocol.AgentMessage{Type: "task.end", Task: loud.ID, Result: protocol.TaskDone})
	if s := nextPush(t, f); s.notice.TaskID != loud.ID {
		t.Fatalf("push: %+v", s.notice)
	}
}

func TestQuietTaskStateReadableWhenClosedWithoutTaskEnd(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)
	quiet := startQuiet(t, h, a.Agent.ID, "save https://example.com/a", true)
	readTaskStart(t, conn, quiet.ID)
	agentSays(t, conn,
		protocol.AgentMessage{Type: "message", Task: quiet.ID, Text: "Saved"},
		protocol.AgentMessage{Type: "status", State: "idle"})

	deadline := time.Now().Add(testlimit.Wait)
	var got protocol.Task
	for {
		if s := h.API("GET", "/api/tasks/"+quiet.ID, nil, &got); s != http.StatusOK {
			t.Fatalf("GET task: %d", s)
		}
		if got.State == protocol.TaskDone || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got.ID != quiet.ID || got.State != protocol.TaskDone {
		t.Fatalf("idle closes the quiet task as done and the app can read it: %+v", got)
	}
	var events []protocol.Event
	h.API("GET", "/api/tasks/"+quiet.ID+"/events", nil, &events)
	for _, e := range events {
		if e.Type == "task.end" {
			t.Fatalf("this path has no task.end event, the state is the only signal: %+v", events)
		}
	}
	if s := h.API("GET", "/api/tasks/nope", nil, nil); s != http.StatusNotFound {
		t.Fatalf("unknown task: %d", s)
	}
}

func TestTaskReadOnlyByItsOwner(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)
	quiet := startQuiet(t, h, a.Agent.ID, "save https://example.com/a", true)
	readTaskStart(t, conn, quiet.ID)
	path := "/api/tasks/" + quiet.ID

	if s := h.API("GET", path, nil, nil); s != http.StatusOK {
		t.Fatalf("owner: %d", s)
	}
	if s := h.APIAs(invite(t, h, "Bob"), "GET", path, nil, nil); s != http.StatusNotFound {
		t.Fatalf("another owner must not learn the task exists: %d", s)
	}
	if s := h.APIAs(a.Token, "GET", path, nil, nil); s != http.StatusUnauthorized {
		t.Fatalf("an agent token is not an owner token: %d", s)
	}
	if s := h.APIAs("", "GET", path, nil, nil); s != http.StatusUnauthorized {
		t.Fatalf("no token: %d", s)
	}
}

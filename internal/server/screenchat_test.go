package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

const habitsScreen = `{"version":1,"id":"habits","title":"Habits","icon":"checkmark.seal","blocks":[{"type":"stat","label":"Streak","value":{"$data":"habits.streak"}}]}`

type screenChat struct {
	Screen string        `json:"screen"`
	Task   protocol.Task `json:"task"`
}

func putHabits(t *testing.T, h *decktest.Harness, agentID string) {
	t.Helper()
	if s := h.API("POST", "/api/agents/"+agentID+"/ui/screens", json.RawMessage(habitsScreen), nil); s != http.StatusOK {
		t.Fatalf("put screen: %d", s)
	}
}

func chatSend(t *testing.T, h *decktest.Harness, agentID, screen, text string, want int) protocol.Task {
	t.Helper()
	var task protocol.Task
	if s := h.API("POST", "/api/agents/"+agentID+"/ui/screens/"+screen+"/chat", map[string]string{"text": text, "lang": "en"}, &task); s != want {
		t.Fatalf("chat send %q: %d, want %d", text, s, want)
	}
	return task
}

func readUserMessage(t *testing.T, conn *websocket.Conn, id string) protocol.ServerMessage {
	t.Helper()
	for {
		m := readServer(t, conn)
		if m.Type == "task.start" {
			t.Fatalf("a later send must continue the task, got a new task.start: %+v", m)
		}
		if m.Type == "user_message" && m.Task == id {
			return m
		}
	}
}

func TestScreenChatIsHiddenStreamsAndContinues(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	c := h.ConnectClient()
	conn, _ := dialAgent(t, h, a.Token)
	h.WaitFor(c, "online", decktest.AgentState(a.Agent.ID, protocol.AgentIdle))
	putHabits(t, h, a.Agent.ID)

	var chats []screenChat
	h.API("GET", "/api/agents/"+a.Agent.ID+"/ui/chats", nil, &chats)
	if len(chats) != 0 {
		t.Fatalf("opening a sheet makes nothing; no chat before the first send: %+v", chats)
	}

	task := chatSend(t, h, a.Agent.ID, "habits", "add a weekly count", http.StatusOK)
	start := readTaskStart(t, conn, task.ID)
	if start.Quiet || start.Context != "" || !strings.HasSuffix(start.Text, "\nadd a weekly count") || !strings.Contains(start.Text, `"Habits"`) || !strings.Contains(start.Text, "id habits") {
		t.Fatalf("the agent gets a note naming the screen, then the person's words: %+v", start)
	}
	var events []protocol.Event
	h.API("GET", "/api/tasks/"+task.ID+"/events", nil, &events)
	if len(events) != 1 || !strings.Contains(string(events[0].Payload), `"text":"add a weekly count"`) {
		t.Fatalf("the chat keeps only the person's words: %+v", events)
	}
	agentSays(t, conn,
		protocol.AgentMessage{Type: "draft", Task: task.ID, Text: "Add"},
		protocol.AgentMessage{Type: "message", Task: task.ID, Text: "Added a weekly count"},
		protocol.AgentMessage{Type: "task.end", Task: task.ID, Result: protocol.TaskDone})
	h.WaitAll(c, "the sheet sees the chat live",
		func(m protocol.ClientMessage) bool {
			if m.Type == "task" && m.Task.ID == task.ID {
				t.Fatalf("a screen chat must not reach the lists: %+v", m)
			}
			return m.Type == "draft" && m.TaskID == task.ID
		},
		func(m protocol.ClientMessage) bool {
			return m.Type == "event" && m.Event.TaskID == task.ID && m.Event.Type == "message"
		},
		func(m protocol.ClientMessage) bool {
			return m.Type == "event" && m.Event.TaskID == task.ID && m.Event.Type == "task.end"
		})

	var tasks []protocol.Task
	h.API("GET", "/api/tasks", nil, &tasks)
	if len(tasks) != 0 {
		t.Fatalf("screen chats stay out of the conversation list: %+v", tasks)
	}
	h.API("GET", "/api/agents/"+a.Agent.ID+"/ui/chats", nil, &chats)
	if len(chats) != 1 || chats[0].Screen != "habits" || chats[0].Task.ID != task.ID || chats[0].Task.State != protocol.TaskDone {
		t.Fatalf("chats: %+v", chats)
	}

	again := chatSend(t, h, a.Agent.ID, "habits", "and a monthly one", http.StatusOK)
	if again.ID != task.ID {
		t.Fatalf("reopening the sheet continues the same chat: %s != %s", again.ID, task.ID)
	}
	if m := readUserMessage(t, conn, task.ID); m.Text != "and a monthly one" {
		t.Fatalf("a later send is just the words: %+v", m)
	}
	var about protocol.Task
	if s := h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens/habits/chat", map[string]string{"text": "water", "about": "Add a habit row", "lang": "en"}, &about); s != http.StatusOK {
		t.Fatalf("send with about: %d", s)
	}
	if m := readUserMessage(t, conn, task.ID); !strings.Contains(m.Text, "Request from the screen: Add a habit row") || !strings.HasSuffix(m.Text, "\nwater") || strings.Contains(m.Text, "id habits") {
		t.Fatalf("the pressed entry's request goes with the words: %+v", m)
	}
	if again.State != protocol.TaskRunning {
		t.Fatalf("talking reopens the finished chat: %+v", again)
	}
	body := map[string]any{"text": "make it closed issues", "lang": "en", "block": map[string]any{"index": 3, "type": "spark", "label": "Open issues"}}
	if s := h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens/habits/chat", body, nil); s != http.StatusOK {
		t.Fatalf("send with a picked block: %d", s)
	}
	if m := readUserMessage(t, conn, task.ID); !strings.Contains(m.Text, "blocks[3]") || !strings.Contains(m.Text, "type spark") || !strings.Contains(m.Text, `"Open issues"`) || !strings.HasSuffix(m.Text, "\nmake it closed issues") {
		t.Fatalf("the picked block goes with the words: %+v", m)
	}
	var after []protocol.Event
	h.API("GET", "/api/tasks/"+task.ID+"/events", nil, &after)
	if last := string(after[len(after)-1].Payload); strings.Contains(last, "blocks[3]") {
		t.Fatalf("the chat keeps only the person's words: %s", last)
	}
}

func TestScreenChatRejects(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	other := h.CreateAgent("B")
	putHabits(t, h, a.Agent.ID)
	chatSend(t, h, a.Agent.ID, "habits", "hi", http.StatusConflict) // offline agent
	conn, _ := dialAgent(t, h, a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)
	_ = conn
	chatSend(t, h, a.Agent.ID, "nope", "hi", http.StatusNotFound)
	chatSend(t, h, a.Agent.ID, "habits", "   ", http.StatusBadRequest)
	if s := h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens/habits/chat", map[string]any{"text": "hi", "block": map[string]any{"index": -1, "type": "text"}}, nil); s != http.StatusBadRequest {
		t.Fatalf("a bad block is refused: %d", s)
	}
	chatSend(t, h, other.Agent.ID, "habits", "hi", http.StatusNotFound) // that agent has no such screen
	var chats []screenChat
	h.API("GET", "/api/agents/"+a.Agent.ID+"/ui/chats", nil, &chats)
	if len(chats) != 0 {
		t.Fatalf("a refused send makes no chat: %+v", chats)
	}
}

func TestScreenChatApprovalStaysInSheetAndPushes(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("A")
	registerDevice(t, h, iosToken, "sandbox")
	conn, _ := dialAgent(t, h, a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)
	putHabits(t, h, a.Agent.ID)

	task := chatSend(t, h, a.Agent.ID, "habits", "delete the streak", http.StatusOK)
	readTaskStart(t, conn, task.ID)
	agentSays(t, conn, protocol.AgentMessage{Type: "approval", Task: task.ID, ID: "a1", Question: "Delete it?", Options: []string{"Yes", "No"}})
	s := nextPush(t, f)
	if s.notice.TaskID != task.ID || s.notice.ScreenID != "habits" || s.notice.Body != "Delete it?" {
		t.Fatalf("an approval in a screen chat still pushes, naming the screen: %+v", s.notice)
	}
	var tasks []protocol.Task
	h.API("GET", "/api/tasks", nil, &tasks)
	if len(tasks) != 0 {
		t.Fatalf("the approval stays in the sheet, not the list: %+v", tasks)
	}
	var pending []protocol.Event
	if h.API("GET", "/api/approvals", nil, &pending); len(pending) != 0 {
		t.Fatalf("nor the approvals list and its badge: %+v", pending)
	}
	var got protocol.Task
	h.API("GET", "/api/tasks/"+task.ID, nil, &got)
	if got.State != protocol.TaskWaiting {
		t.Fatalf("waiting on the approval: %+v", got)
	}
	if st := h.API("POST", "/api/tasks/"+task.ID+"/approvals/a1", map[string]string{"choice": "Yes"}, nil); st != http.StatusNoContent {
		t.Fatalf("answer from the sheet: %d", st)
	}
	for {
		if m := readServer(t, conn); m.Type == "approval_result" && m.Task == task.ID {
			break
		}
	}
}

func TestDeletingScreenDeletesItsChat(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)
	putHabits(t, h, a.Agent.ID)
	task := chatSend(t, h, a.Agent.ID, "habits", "add a count", http.StatusOK)
	readTaskStart(t, conn, task.ID)

	// taking the screen off the tab bar keeps the chat
	if s := h.API("PUT", "/api/agents/"+a.Agent.ID+"/ui/tabs", map[string]any{"tabs": []string{}}, nil); s != http.StatusNoContent {
		t.Fatalf("tabs: %d", s)
	}
	var chats []screenChat
	h.API("GET", "/api/agents/"+a.Agent.ID+"/ui/chats", nil, &chats)
	if len(chats) != 1 {
		t.Fatalf("off the tab bar the chat stays: %+v", chats)
	}

	if s := h.API("DELETE", "/api/agents/"+a.Agent.ID+"/ui/screens/habits", nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete screen: %d", s)
	}
	deadline := time.Now().Add(testlimit.Wait)
	for {
		m := readServer(t, conn)
		if m.Type == "cancel" && m.Task == task.ID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("an open chat is cancelled at the agent")
		}
	}
	h.API("GET", "/api/agents/"+a.Agent.ID+"/ui/chats", nil, &chats)
	if len(chats) != 0 {
		t.Fatalf("the chat goes with the screen: %+v", chats)
	}
	if s := h.API("GET", "/api/tasks/"+task.ID+"/events", nil, nil); s != http.StatusNotFound {
		t.Fatalf("its history is gone too: %d", s)
	}

	putHabits(t, h, a.Agent.ID) // the same id again starts fresh
	fresh := chatSend(t, h, a.Agent.ID, "habits", "hi", http.StatusOK)
	if fresh.ID == task.ID {
		t.Fatal("a screen made again gets a new chat")
	}
}

func TestOrdinaryQuietTaskUnaffectedByScreenChats(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	c := h.ConnectClient()
	conn, _ := dialAgent(t, h, a.Token)
	h.WaitFor(c, "online", decktest.AgentState(a.Agent.ID, protocol.AgentIdle))
	quiet := startQuiet(t, h, a.Agent.ID, "tick", true)
	readTaskStart(t, conn, quiet.ID)
	agentSays(t, conn, protocol.AgentMessage{Type: "message", Task: quiet.ID, Text: "ok"})
	loud := startQuiet(t, h, a.Agent.ID, "hello", false)
	readTaskStart(t, conn, loud.ID)
	agentSays(t, conn, protocol.AgentMessage{Type: "message", Task: loud.ID, Text: "hi"})
	h.WaitFor(c, "loud reply", func(m protocol.ClientMessage) bool {
		if aboutTask(m, quiet.ID) {
			t.Fatalf("a quiet task not tied to a screen still never reaches the app: %+v", m)
		}
		return m.Type == "event" && m.Event.TaskID == loud.ID && m.Event.Type == "message"
	})
}

// Files sent into a screen chat (through the API; the app's sheet takes text only) go with it.
func TestDeletingScreenDeletesItsChatFiles(t *testing.T) {
	dir := t.TempDir()
	h := decktest.NewWith(t, func(o *server.Options) { o.DBPath, o.UploadDir = filepath.Join(dir, "k.db"), filepath.Join(dir, "uploads") })
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)
	putHabits(t, h, a.Agent.ID)
	task := chatSend(t, h, a.Agent.ID, "habits", "add a count", http.StatusOK)
	readTaskStart(t, conn, task.ID)
	var up struct{ ID string }
	if s := h.Post("/api/uploads?name=a.png", "image/png", []byte("PNGDATA"), &up); s != http.StatusCreated {
		t.Fatalf("upload: %d", s)
	}
	if s := h.API("POST", "/api/tasks/"+task.ID+"/messages", map[string]any{"text": "this", "attachments": []string{up.ID}}, nil); s != http.StatusNoContent {
		t.Fatalf("attach: %d", s)
	}
	file := filepath.Join(dir, "uploads", up.ID)
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the file is on disk: %v", err)
	}
	if s := h.API("DELETE", "/api/agents/"+a.Agent.ID+"/ui/screens/habits", nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete screen: %d", s)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("the chat's file goes with the screen: %v", err)
	}
}

func TestOwnerPutsBundleBack(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	path := "/api/agents/" + a.Agent.ID + "/ui/data/metrics"
	if s := h.API("PUT", path, map[string]any{"cards": []int{1, 2}}, nil); s != http.StatusNoContent {
		t.Fatalf("owner put: %d", s)
	}
	var st struct {
		Data map[string]struct {
			Value json.RawMessage `json:"value"`
		} `json:"data"`
	}
	h.API("GET", "/api/agents/"+a.Agent.ID+"/ui", nil, &st)
	if got := string(st.Data["metrics"].Value); got != `{"cards":[1,2]}` {
		t.Fatalf("the bundle is back: %s", got)
	}
	if s := h.API("PUT", "/api/agents/"+a.Agent.ID+"/ui/data/deck", map[string]any{}, nil); s != http.StatusBadRequest {
		t.Fatalf("deck is not a bundle name: %d", s)
	}
	if s := h.API("PUT", "/api/agents/nope/ui/data/metrics", map[string]any{}, nil); s != http.StatusNotFound {
		t.Fatalf("someone else's agent: %d", s)
	}
}

// A block picked inside an assembly part reaches the agent as the stored screen's use, not the expanded position.
func TestScreenChatBlockNamesStoredIndex(t *testing.T) {
	h := decktest.New(t)
	c := h.ConnectClient()
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	h.WaitFor(c, "online", decktest.AgentState(a.Agent.ID, protocol.AgentIdle))
	part := `{"version": 1, "id": "card", "title": "Card", "params": {"label": {"kind": "text", "required": true, "sample": "x"}},
	  "blocks": [{"type": "heading", "text": {"$param": "label"}}, {"type": "text", "text": "one"}, {"type": "text", "text": "two"}]}`
	if err := wsjson.Write(context.Background(), conn, map[string]any{"type": "ui.part.put", "part": json.RawMessage(part)}); err != nil {
		t.Fatal(err)
	}
	screen := `{"version": 1, "id": "board", "title": "Board", "blocks": [{"type": "heading", "text": "Top"}, {"type": "use", "part": "card", "with": {"label": "Card"}}, {"type": "text", "text": "Last"}]}`
	eventually(t, "the screen using the part is stored", func() bool {
		return h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens", json.RawMessage(screen), nil) == http.StatusOK
	})
	body := map[string]any{"text": "change this", "lang": "en", "block": map[string]any{"index": 4, "type": "text", "label": "Last"}}
	var task protocol.Task
	if s := h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens/board/chat", body, &task); s != http.StatusOK {
		t.Fatalf("chat: %d", s)
	}
	if m := readTaskStart(t, conn, task.ID); !strings.Contains(m.Text, "blocks[2] of the screen you saved") {
		t.Fatalf("the drawn index 4 is the stored blocks[2]: %s", m.Text)
	}
	body["block"] = map[string]any{"index": 2, "type": "text", "label": "two"}
	h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens/board/chat", body, nil)
	if m := readUserMessage(t, conn, task.ID); !strings.Contains(m.Text, "blocks[1]") || !strings.Contains(m.Text, `part "card"`) {
		t.Fatalf("a block inside a part names the use and the part: %s", m.Text)
	}
}

// A bundle put while the agent's only open task is a screen chat carries that task; anything else carries none.
func TestBundleCarriesScreenChatTask(t *testing.T) {
	h := decktest.New(t)
	c := h.ConnectClient()
	a := h.CreateAgent("A")
	conn, _ := dialAgent(t, h, a.Token)
	h.WaitFor(c, "online", decktest.AgentState(a.Agent.ID, protocol.AgentIdle))
	putHabits(t, h, a.Agent.ID)
	data := func() map[string]store.DataRow {
		var ui struct {
			Data map[string]store.DataRow `json:"data"`
		}
		h.API("GET", "/api/agents/"+a.Agent.ID+"/ui", nil, &ui)
		return ui.Data
	}
	put := func(name, v string) {
		agentSays(t, conn, protocol.AgentMessage{Type: "data.put", Name: name, Data: json.RawMessage(v)})
		eventually(t, "bundle "+name+" stored", func() bool { return string(data()[name].Value) == v })
	}
	put("before", `{"v":1}`)
	task := chatSend(t, h, a.Agent.ID, "habits", "add water", http.StatusOK)
	readTaskStart(t, conn, task.ID)
	put("habit", `{"v":1}`)
	if got := data(); got["habit"].Task != task.ID || got["before"].Task != "" {
		t.Fatalf("the chat's put carries its task, an earlier one none: %+v", got)
	}
	if s := h.API("PUT", "/api/agents/"+a.Agent.ID+"/ui/data/habit", map[string]any{"v": 0}, nil); s != http.StatusNoContent {
		t.Fatalf("owner put: %d", s)
	}
	if data()["habit"].Task != "" {
		t.Fatal("the owner's put is not the chat's")
	}
	var other protocol.Task
	h.API("POST", "/api/tasks", map[string]any{"agentId": a.Agent.ID, "text": "something else"}, &other)
	readTaskStart(t, conn, other.ID)
	put("habit", `{"v":2}`)
	if data()["habit"].Task != "" {
		t.Fatal("with two open tasks the writer is unknown")
	}
}

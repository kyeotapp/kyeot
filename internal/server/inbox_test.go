package server_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/fakeagent"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

func inboxOf(t *testing.T, h *decktest.Harness, token, query string) protocol.Inbox {
	t.Helper()
	var b protocol.Inbox
	if s := h.APIAs(token, "GET", "/api/inbox"+query, nil, &b); s != http.StatusOK {
		t.Fatalf("inbox: %d", s)
	}
	return b
}

// lateAnswer sends one more message to a finished conversation and waits for the inbox notice that follows it, not an earlier one.
func lateAnswer(h *decktest.Harness, c *decktest.Client, a *fakeagent.Agent, id, text string) {
	a.Send(context.Background(), protocol.AgentMessage{Type: "message", Task: id, Text: text})
	h.WaitFor(c, text, func(m protocol.ClientMessage) bool {
		return m.Type == "event" && m.Event != nil && strings.Contains(string(m.Event.Payload), text)
	})
	h.WaitFor(c, text+" inbox", isInbox)
}

func isInbox(m protocol.ClientMessage) bool { return m.Type == "inbox" }

// answer opens a conversation, sends the texts and ends it, and waits until the server has it all.
func answer(t *testing.T, h *decktest.Harness, c *decktest.Client, a *fakeagent.Agent, id string, texts ...string) {
	t.Helper()
	openTask(a, id, texts...)
	a.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: id, Result: "done"})
	h.WaitFor(c, id+" done", decktest.TaskState(id, protocol.TaskDone))
	h.WaitFor(c, id+" inbox", isInbox)
}

func readInbox(t *testing.T, h *decktest.Harness, token string, items ...map[string]any) {
	t.Helper()
	if s := h.APIAs(token, "POST", "/api/inbox/read", map[string]any{"items": items}, nil); s != http.StatusNoContent {
		t.Fatalf("read: %d", s)
	}
}

func seen(i protocol.InboxItem) map[string]any { return map[string]any{"id": i.ID, "at": i.At} }

func TestInboxReadOnOnePhoneShowsOnTheOther(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	one, two := h.ConnectClient(), h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	answer(t, h, one, agent, "t1", "first", "second", "third")
	h.WaitFor(two, "t1 inbox", isInbox)

	b := inboxOf(t, h, decktest.OwnerToken, "")
	if len(b.Unread) != 1 || len(b.Read) != 0 {
		t.Fatalf("inbox: %+v", b)
	}
	if i := b.Unread[0]; i.ID != "t1" || i.AgentID != a.Agent.ID || i.Title == "" || i.State != "done" || !i.Unread || i.Count != 3 {
		t.Fatalf("item: %+v", i)
	}
	h.Quiet(two, "drain", 100*time.Millisecond, func(protocol.ClientMessage) bool { return false })
	readInbox(t, h, decktest.OwnerToken, seen(b.Unread[0]))
	h.WaitFor(two, "read elsewhere", isInbox)
	b = inboxOf(t, h, decktest.OwnerToken, "")
	if len(b.Unread) != 0 || len(b.Read) != 1 || b.Read[0].Unread || b.Read[0].Count != 0 {
		t.Fatalf("after read: %+v", b)
	}
	readInbox(t, h, decktest.OwnerToken, seen(b.Read[0]))
	h.Quiet(two, "nothing changed", 200*time.Millisecond, isInbox)

	agent.Send(context.Background(), protocol.AgentMessage{Type: "message", Task: "t1", Text: "one more"}) // to a finished conversation
	h.WaitFor(two, "late message", isInbox)
	if b = inboxOf(t, h, decktest.OwnerToken, ""); len(b.Unread) != 1 || b.Unread[0].Count != 1 {
		t.Fatalf("after a late message: %+v", b)
	}
}

func TestInboxReadLeavesALaterAnswer(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	answer(t, h, c, agent, "t1", "first")
	old := inboxOf(t, h, decktest.OwnerToken, "").Unread[0]
	time.Sleep(3 * time.Millisecond)
	lateAnswer(h, c, agent, "t1", "second")

	readInbox(t, h, decktest.OwnerToken, seen(old))
	b := inboxOf(t, h, decktest.OwnerToken, "")
	if len(b.Unread) != 1 || b.Unread[0].Count != 1 {
		t.Fatalf("read up to the first: %+v", b)
	}
	if s := h.API("DELETE", fmt.Sprintf("/api/inbox/t1?at=%d", old.At), nil, nil); s != http.StatusNoContent {
		t.Fatalf("remove: %d", s)
	}
	if b = inboxOf(t, h, decktest.OwnerToken, ""); len(b.Unread) != 1 {
		t.Fatalf("a removal hid a later answer: %+v", b)
	}
	h.API("DELETE", fmt.Sprintf("/api/inbox/t1?at=%d", b.Unread[0].At), nil, nil)
	if b = inboxOf(t, h, decktest.OwnerToken, ""); len(b.Unread)+len(b.Read) != 0 {
		t.Fatalf("removed: %+v", b)
	}
	if s := h.API("GET", "/api/tasks/t1", nil, nil); s != http.StatusOK {
		t.Fatalf("the conversation must stay: %d", s)
	}
	time.Sleep(3 * time.Millisecond)
	lateAnswer(h, c, agent, "t1", "third")
	if b = inboxOf(t, h, decktest.OwnerToken, ""); len(b.Unread) != 1 || b.Unread[0].Count != 1 {
		t.Fatalf("a new answer must come back: %+v", b)
	}
}

func TestInboxLeavesOutRoutinesRoomsAndDeleted(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	agent.Send(context.Background(), protocol.AgentMessage{Type: "routine.run", Routine: "job", Run: "r1", Text: "result"})
	answer(t, h, c, agent, "t1", "x")
	if b := inboxOf(t, h, decktest.OwnerToken, ""); len(b.Unread) != 1 || b.Unread[0].ID != "t1" {
		t.Fatalf("inbox: %+v", b)
	}
	if s := h.API("DELETE", "/api/tasks/t1", nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete: %d", s)
	}
	if b := inboxOf(t, h, decktest.OwnerToken, ""); len(b.Unread) != 0 {
		t.Fatalf("a deleted conversation stayed: %+v", b)
	}
}

func TestInboxPagesReadOnesOnly(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	const n = 7
	for i := range n {
		answer(t, h, c, agent, fmt.Sprintf("t%d", i), "x")
	}
	b := inboxOf(t, h, decktest.OwnerToken, "?limit=2")
	if len(b.Unread) != n || b.Next != "" {
		t.Fatalf("unread ones must all come: %d, next %q", len(b.Unread), b.Next)
	}
	var items []map[string]any
	for _, i := range b.Unread[1:] {
		items = append(items, seen(i))
	}
	readInbox(t, h, decktest.OwnerToken, items...)
	got, query := []string{}, "?limit=2"
	for page := 0; ; page++ {
		b = inboxOf(t, h, decktest.OwnerToken, query)
		if want := map[bool]int{true: 1, false: 0}[page == 0]; len(b.Unread) != want {
			t.Fatalf("page %d has %d unread", page, len(b.Unread))
		}
		for _, i := range b.Read {
			got = append(got, i.ID)
		}
		if b.Next == "" {
			break
		}
		query = "?limit=2&before=" + b.Next
	}
	if fmt.Sprint(got) != "[t5 t4 t3 t2 t1 t0]" {
		t.Fatalf("pages: %v", got)
	}
	for _, q := range []string{"?limit=0", "?limit=x", "?before=x", "?before=5:", "?before=-1:a"} {
		if s := h.API("GET", "/api/inbox"+q, nil, nil); s != http.StatusBadRequest {
			t.Errorf("%s: %d", q, s)
		}
	}
}

func TestInboxIsPerPerson(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	other := invite(t, h, "Other")
	theirs := h.ConnectClientAs(other)
	answer(t, h, c, agent, "t1", "x")
	i := inboxOf(t, h, decktest.OwnerToken, "").Unread[0]
	if b := inboxOf(t, h, other, ""); len(b.Unread)+len(b.Read) != 0 {
		t.Fatalf("another person sees it: %+v", b)
	}
	readInbox(t, h, other, seen(i))
	h.APIAs(other, "DELETE", fmt.Sprintf("/api/inbox/t1?at=%d", i.At), nil, nil)
	if b := inboxOf(t, h, decktest.OwnerToken, ""); len(b.Unread) != 1 {
		t.Fatalf("another person changed it: %+v", b)
	}
	if b := inboxOf(t, h, other, ""); len(b.Unread)+len(b.Read) != 0 {
		t.Fatalf("another person got a row: %+v", b)
	}
	h.Quiet(theirs, "nothing of mine", 200*time.Millisecond, isInbox)
}

func TestInboxRejectsBadReads(t *testing.T) {
	h := decktest.New(t)
	for _, body := range []any{map[string]any{}, map[string]any{"items": []any{}}, map[string]any{"items": []any{map[string]any{"id": "x"}}}, map[string]any{"items": []any{map[string]any{"at": 5}}}} {
		if s := h.API("POST", "/api/inbox/read", body, nil); s != http.StatusBadRequest {
			t.Errorf("%v: %d", body, s)
		}
	}
	if s := h.API("DELETE", "/api/inbox/x", nil, nil); s != http.StatusBadRequest {
		t.Errorf("remove without at: %d", s)
	}
}

func TestInboxComesBackWithTheAgent(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("A")
	c := h.ConnectClient()
	answer(t, h, c, h.StartFakeAgent(a.Token), "t1", "first")
	if s := h.APIAs(decktest.OwnerToken, "DELETE", "/api/agents/"+a.Agent.ID, nil, nil); s >= 300 {
		t.Fatalf("unlink: %d", s)
	}
	if b := inboxOf(t, h, decktest.OwnerToken, ""); len(b.Unread) != 0 {
		t.Fatalf("unlinked: %+v", b)
	}
	h.Quiet(c, "drain", 100*time.Millisecond, func(protocol.ClientMessage) bool { return false })
	if s := h.APIAs(decktest.OwnerToken, "POST", "/api/agents/"+a.Agent.ID+"/restore", nil, nil); s != http.StatusOK {
		t.Fatalf("restore: %d", s)
	}
	h.WaitFor(c, "inbox after restore", isInbox)
	if b := inboxOf(t, h, decktest.OwnerToken, ""); len(b.Unread) != 1 {
		t.Fatalf("restored: %+v", b)
	}
}

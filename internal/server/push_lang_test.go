package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/push"
)

func registerIn(t *testing.T, h *decktest.Harness, token, lang string) {
	t.Helper()
	body := map[string]string{"token": token, "platform": "ios", "env": "sandbox"}
	if lang != "" {
		body["lang"] = lang
	}
	if s := h.API("POST", "/api/devices", body, nil); s != http.StatusOK {
		t.Fatalf("register %q: %d", lang, s)
	}
}

// Everything the server words itself, on an English phone and on one whose app sends no language, from one event.
func TestPushSpeaksEachPhonesLanguage(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Moka")
	room := makeRoom(t, h, "Family", a.Agent.ID)
	friend := invite(t, h, "Alice")
	friendID := shareRoom(t, h, room.ID, friend)
	other := invite(t, h, "Bob")
	shareRoom(t, h, room.ID, other)
	var guestBot struct{ Agent protocol.Agent }
	h.APIAs(friend, "POST", "/api/agents", map[string]string{"name": "bot"}, &guestBot)
	var guestRoom protocol.Room
	h.APIAs(friend, "POST", "/api/rooms", map[string]any{"name": "Book club", "agentId": guestBot.Agent.ID}, &guestRoom)
	registerIn(t, h, iosToken, "en")
	registerIn(t, h, otherToken, "")
	agent := h.StartFakeAgent(a.Token)
	send := func(m protocol.AgentMessage) { agent.Send(context.Background(), m) }

	for _, c := range []struct {
		name   string
		do     func()
		ko, en push.Notice // Title, Body, Text
	}{
		{"routine failed", func() {
			send(protocol.AgentMessage{Type: "routine.run", Routine: "r1", RoutineName: "Coins", Run: "1", Text: "boom", OK: new(bool)})
		}, push.Notice{Title: "Moka", Body: "Coins 실행이 실패했어요", Text: "Coins 실행이 실패했어요"}, push.Notice{Title: "Moka", Body: "Coins failed", Text: "Coins failed"}},
		{"routine failed, no name left", func() {
			send(protocol.AgentMessage{Type: "routine.run", Routine: "r2", RoutineName: "---", Run: "1", Text: "boom", OK: new(bool)})
		}, push.Notice{Title: "Moka", Body: "루틴이 실패했어요"}, push.Notice{Title: "Moka", Body: "A routine failed"}},
		{"task failed", func() {
			openTask(agent, "t1", "boom")
			send(protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "failed"})
		}, push.Notice{Title: "Moka", Body: "작업이 끝나지 못했어요", Text: "Moka"}, push.Notice{Title: "Moka", Body: "A task could not finish", Text: "Moka"}},
		{"empty answer", func() {
			openTask(agent, "t2")
			send(protocol.AgentMessage{Type: "task.end", Task: "t2", Result: "done"})
		}, push.Notice{Title: "Moka", Body: "답이 도착했어요"}, push.Notice{Title: "Moka", Body: "A reply has arrived"}},
		{"approval without a description", func() {
			openTask(agent, "t3")
			send(protocol.AgentMessage{Type: "approval", Task: "t3", ID: "a1", Question: "rm x", Why: "why", Options: []string{"Yes"}})
		}, push.Notice{Title: "Moka", Body: "하는 일 설명이 없어요", Text: "하는 일 설명이 없어요"}, push.Notice{Title: "Moka", Body: "No description of what it does", Text: "No description of what it does"}},
		{"approval without a question", func() {
			send(protocol.AgentMessage{Type: "approval", Task: "t3", ID: "a2", Question: "  ", Options: []string{"Yes"}})
		}, push.Notice{Title: "Moka", Body: "확인이 필요해요"}, push.Notice{Title: "Moka", Body: "Your approval is needed"}},
		{"agent's own words", func() {
			openTask(agent, "t4", "다 했어요, 확인해 주세요")
			send(protocol.AgentMessage{Type: "task.end", Task: "t4", Result: "done"})
		}, push.Notice{Title: "Moka", Body: "다 했어요, 확인해 주세요", Text: "다 했어요, 확인해 주세요"}, push.Notice{Title: "Moka", Body: "다 했어요, 확인해 주세요", Text: "다 했어요, 확인해 주세요"}},
		{"report", func() {
			report(t, h, other, room.ID, map[string]any{"targetId": friendID, "reason": "harassment"}, http.StatusCreated)
		}, push.Notice{Title: "Family에 신고가 들어왔어요", Body: "괴롭힘이나 욕설", Text: "Family"}, push.Notice{Title: "New report in Family", Body: "Harassment or abuse", Text: "Family"}},
		{"join", func() {
			if s, _ := pairRoom(t, h, roomCode(t, h, friend, guestRoom.ID), "Carol"); s != http.StatusAccepted {
				t.Fatalf("pair: %d", s)
			}
		}, push.Notice{Title: "곁", Body: "Carol 님이 Alice 님의 방 「Book club」에 들어오려 해요", Text: "Book club"}, push.Notice{Title: "kyeot", Body: "Carol wants to join Alice’s room “Book club”", Text: "Book club"}},
	} {
		c.do()
		for range 2 {
			s := nextPush(t, f)
			want := c.ko
			if s.device.Token == iosToken {
				want = c.en
			}
			if got := (push.Notice{Title: s.notice.Title, Body: s.notice.Body, Text: s.notice.Text}); got != want {
				t.Fatalf("%s: got %+v, want %+v", c.name, got, want)
			}
		}
	}
}

func TestPushLanguageFollowsTheLatestRegistration(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Moka")
	agent := h.StartFakeAgent(a.Token)
	for i, c := range []struct{ lang, want string }{
		{"en", "A task could not finish"},
		{"ko", "작업이 끝나지 못했어요"},
		{"en", "A task could not finish"},
		{"fr", "작업이 끝나지 못했어요"}, // a language this server has no words for
		{"en", "A task could not finish"},
		{"", "작업이 끝나지 못했어요"}, // an older app
	} {
		registerIn(t, h, iosToken, c.lang)
		id := string(rune('a' + i))
		openTask(agent, id)
		agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: id, Result: "failed"})
		if s := nextPush(t, f); s.notice.Body != c.want {
			t.Fatalf("%d, lang %q: %q", i, c.lang, s.notice.Body)
		}
	}
}

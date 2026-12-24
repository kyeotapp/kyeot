package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/fakeagent"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/push"
	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

type sent struct {
	device push.Device
	notice push.Notice
}

type fakeSender struct {
	got chan sent
	err error
}

func (f *fakeSender) Send(_ context.Context, d push.Device, n push.Notice) error {
	f.got <- sent{d, n}
	return f.err
}

const iosToken = "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"

func pushHarness(t *testing.T) (*decktest.Harness, *fakeSender) {
	t.Helper()
	f := &fakeSender{got: make(chan sent, 16)}
	h := decktest.NewWith(t, func(o *server.Options) { o.Push = f })
	return h, f
}

// registerDevice registers without a deviceId (a first registration or an older app) and returns the id the server issued.
func registerDevice(t *testing.T, h *decktest.Harness, token, env string) string {
	t.Helper()
	return registerDeviceID(t, h, token, env, "")
}

// registerDeviceID registers like a current app sending back the deviceId this server issued it. It returns the id the server kept.
func registerDeviceID(t *testing.T, h *decktest.Harness, token, env, id string) string {
	t.Helper()
	var out struct{ DeviceID string }
	if s := h.API("POST", "/api/devices", map[string]string{"token": token, "platform": "ios", "env": env, "deviceId": id}, &out); s != http.StatusOK {
		t.Fatalf("register device: %d", s)
	}
	return out.DeviceID
}

func nextPush(t *testing.T, f *fakeSender) sent {
	t.Helper()
	select {
	case s := <-f.got:
		return s
	case <-time.After(testlimit.Wait):
		t.Fatal("push was not sent")
		return sent{}
	}
}

func noPush(t *testing.T, f *fakeSender) {
	t.Helper()
	select {
	case s := <-f.got:
		t.Fatalf("push that must not be sent: %+v", s.notice)
	case <-time.After(300 * time.Millisecond): // quiet: nothing must arrive
	}
}

func openTask(agent *fakeagent.Agent, id string, msgs ...string) {
	ctx := context.Background()
	agent.Send(ctx, protocol.AgentMessage{Type: "task.open", Task: id, Title: "Job"})
	for _, m := range msgs {
		agent.Send(ctx, protocol.AgentMessage{Type: "message", Task: id, Text: m})
	}
}

func TestPushOnTaskEndWhenAppClosed(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)

	long := strings.Repeat("a", 130)
	openTask(agent, "t1", "First reply", long)
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "done"})
	s := nextPush(t, f)
	if s.notice.Title != "Agent A" || s.notice.Body != strings.Repeat("a", 119)+"…" || s.notice.TaskID != "t1" || s.notice.AgentID != a.Agent.ID || len(s.notice.ServerID) != 32 {
		t.Fatalf("notice: %+v", s.notice)
	}
	if s.device.Token != iosToken || s.device.Env != "sandbox" {
		t.Fatalf("device: %+v", s.device)
	}

	openTask(agent, "t2")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t2", Result: "failed"})
	if s := nextPush(t, f); s.notice.Body != "작업이 끝나지 못했어요" || s.notice.TaskID != "t2" {
		t.Fatalf("failed without message: %+v", s.notice)
	}

	openTask(agent, "t3", "Dropped")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t3", Result: "cancelled"})
	noPush(t, f)
}

func TestNoPushWhileAppConnected(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "sandbox")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))

	openTask(agent, "t1", "Reply")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "done"})
	h.WaitFor(c, "done", decktest.TaskState("t1", "done"))
	noPush(t, f)
}

func TestPushOnApproval(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "production")
	agent := h.StartFakeAgent(a.Token)

	openTask(agent, "t1")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "approval", Task: "t1", ID: "a1", Question: "Pay now?", Options: []string{"Yes", "No"}})
	s := nextPush(t, f)
	if s.notice.Body != "Pay now?" || s.notice.Title != "Agent A" || s.device.Env != "production" {
		t.Fatalf("push: %+v", s)
	}
}

func TestApprovalPushSaysTheEffectNotTheCommand(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("모카")
	registerDevice(t, h, iosToken, "production")
	agent := h.StartFakeAgent(a.Token)
	openTask(agent, "t1")
	ask := func(id string, m protocol.AgentMessage) string {
		m.Type, m.Task, m.ID, m.Options = "approval", "t1", id, []string{"한 번 허용", "거절"}
		agent.Send(context.Background(), m)
		return nextPush(t, f).notice.Body
	}
	cmd := "recursive delete\nrm -r ~/.hermes/cache/scratch/old"
	if got := ask("a1", protocol.AgentMessage{Question: cmd, Effect: "old 폴더를 폴더째 지워요", Why: "폴더째 지우는 명령이라 물어봐요"}); got != "old 폴더를 폴더째 지워요" {
		t.Fatalf("effect: %q", got)
	}
	if got := ask("a2", protocol.AgentMessage{Question: "script execution via -e/-c flag\npython3 -c 'x'", Why: "스크립트를 바로 실행하는 명령이라 물어봐요"}); got != "하는 일 설명이 없어요" {
		t.Fatalf("no effect: %q", got)
	}
	if got := ask("a3", protocol.AgentMessage{Question: "Deploy to staging?\n./deploy.sh staging"}); got != "Deploy to staging?" {
		t.Fatalf("plain agent: %q", got)
	}
}

func TestPushOnRoutineRun(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)

	run := protocol.AgentMessage{Type: "routine.run", Routine: "job1", Run: "r1", Text: "This week's contest"}
	agent.Send(context.Background(), run)
	if s := nextPush(t, f); s.notice.Body != "This week's contest" {
		t.Fatalf("routine push: %+v", s.notice)
	}
	agent.Send(context.Background(), run) // the same run is neither stored nor notified again
	noPush(t, f)
}

func TestRoutinePushIsPlainText(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("모카")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)

	capture := "# Cron Job: 읽을거리-자동-추천 **Job ID:** 27486776f941 **Run Time:** 2026-12-22 09:00:01 **Mode:** monitor **Status:** no_chan"
	agent.Send(context.Background(), protocol.AgentMessage{Type: "routine.run", Routine: "job1", Run: "r1", Text: capture})
	want := "Cron Job: 읽을거리-자동-추천 Job ID: 27486776f941 Run Time: 2026-12-22 09:00:01 Mode: monitor Status: no_chan"
	if s := nextPush(t, f); s.notice.Body != want || s.notice.Text != want {
		t.Fatalf("routine push: body %q text %q", s.notice.Body, s.notice.Text)
	}
}

func TestRoutinePushShowsTheFirstLineOnly(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)

	text := "3 new contests, the first closes on Jan 3\n\n- one\n- two"
	yes := true
	for i, ok := range []*bool{nil, &yes} {
		agent.Send(context.Background(), protocol.AgentMessage{Type: "routine.run", Routine: "job1", Run: "r" + strconv.Itoa(i), Text: text, OK: ok})
		s := nextPush(t, f)
		if s.notice.Body != "3 new contests, the first closes on Jan 3" || s.notice.Text != s.notice.Body {
			t.Fatalf("run %d: body %q text %q", i, s.notice.Body, s.notice.Text)
		}
		var stored json.RawMessage
		if c := h.API("GET", "/api/tasks/"+s.notice.TaskID+"/events", nil, &stored); c != http.StatusOK || !strings.Contains(string(stored), "- two") {
			t.Fatalf("the stored result must stay whole: %d %s", c, stored)
		}
	}
	openTask(agent, "t1", text)
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "done"})
	if s := nextPush(t, f); s.notice.Body != "3 new contests, the first closes on Jan 3 one two" {
		t.Fatalf("an answer keeps the whole text: %q", s.notice.Body)
	}
}

func TestDeviceRoutes(t *testing.T) {
	h, f := pushHarness(t)
	for _, b := range []map[string]string{
		{"token": "abc", "platform": "ios", "env": "sandbox"},
		{"token": strings.Repeat("z", 64), "platform": "ios", "env": "sandbox"},
		{"token": strings.Repeat("a", 31), "platform": "ios", "env": "sandbox"},
		{"token": strings.Repeat("a", 201), "platform": "ios", "env": "sandbox"},
		{"token": iosToken, "platform": "ios", "env": "staging"},
		{"token": iosToken, "platform": "android", "env": "sandbox"},
	} {
		if s := h.API("POST", "/api/devices", b, nil); s != http.StatusBadRequest {
			t.Fatalf("%v: %d", b, s)
		}
	}
	if s := h.APIAs("wrong-token", "POST", "/api/devices", map[string]string{"token": iosToken, "platform": "ios", "env": "sandbox"}, nil); s != http.StatusUnauthorized {
		t.Fatalf("unauthorized: %d", s)
	}
	if s := h.API("DELETE", "/api/devices/xyz", nil, nil); s != http.StatusBadRequest {
		t.Fatalf("delete bad token: %d", s)
	}

	registerDevice(t, h, iosToken, "sandbox")
	registerDevice(t, h, iosToken, "production") // the same token is overwritten

	a := h.CreateAgent("Agent A")
	agent := h.StartFakeAgent(a.Token)
	openTask(agent, "t1", "Reply")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "done"})
	if s := nextPush(t, f); s.device.Env != "production" {
		t.Fatalf("env not overwritten: %+v", s.device)
	}
	noPush(t, f) // one device only once

	if s := h.API("DELETE", "/api/devices/"+iosToken, nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete: %d", s)
	}
	openTask(agent, "t2", "Reply")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t2", Result: "done"})
	noPush(t, f)
}

func TestInvalidDeviceTokenIsRemoved(t *testing.T) {
	f := &fakeSender{got: make(chan sent, 16), err: push.ErrBadToken}
	path := filepath.Join(t.TempDir(), "k.db")
	h := decktest.NewWith(t, func(o *server.Options) { o.Push, o.DBPath = f, path })
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)

	openTask(agent, "t1", "Reply")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "done"})
	nextPush(t, f)
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for deadline := time.Now().Add(testlimit.Wait); ; time.Sleep(10 * time.Millisecond) { // deletion follows the send
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM devices WHERE token = ?`, iosToken).Scan(&n); err == nil && n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the invalid device was not removed")
		}
	}

	openTask(agent, "t2", "Reply")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t2", Result: "done"})
	noPush(t, f)
}

func TestApprovalWithoutQuestionHasItsOwnText(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)

	openTask(agent, "t1")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "approval", Task: "t1", ID: "a1", Question: "  ", Options: []string{"Yes"}}) // the wire refuses an empty question; a blank one gets through
	if s := nextPush(t, f); s.notice.Body != "확인이 필요해요" {
		t.Fatalf("approval fallback: %q", s.notice.Body)
	}
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "done"})
	if s := nextPush(t, f); s.notice.Body != "답이 도착했어요" || s.notice.TaskID != "t1" {
		t.Fatalf("end fallback: %+v", s.notice)
	}
}

const otherToken = "99887766554433221100ffeeddccbbaa99887766554433221100ffeeddccbbaa"

func endTask(t *testing.T, h *decktest.Harness, agent *fakeagent.Agent, c *decktest.Client, id string) {
	t.Helper()
	openTask(agent, id, "Reply")
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: id, Result: "done"})
	h.WaitFor(c, id, decktest.TaskState(id, "done"))
}

const rotated = "11112222333344445555666677778888999900001111222233334444555566667"

const (
	deviceA = "0123456789abcdef0123456789abcdef"
	deviceB = "fedcba9876543210fedcba9876543210"
)

func TestPushSkipsOnlyTheOpenDevice(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDeviceID(t, h, iosToken, "sandbox", deviceA)
	registerDeviceID(t, h, otherToken, "sandbox", deviceB)
	c := h.ConnectClientOn(deviceA)
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))

	endTask(t, h, agent, c, "t1")
	if s := nextPush(t, f); s.device.Token != otherToken {
		t.Fatalf("the phone with the app open must be skipped: %+v", s.device)
	}
	noPush(t, f)
}

func TestOldAppWithoutDeviceSilencesEveryDevice(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDeviceID(t, h, iosToken, "sandbox", deviceA)
	registerDevice(t, h, otherToken, "sandbox")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))

	endTask(t, h, agent, c, "t1")
	noPush(t, f)
}

func TestInvalidDeviceHeaderCountsAsNoHeader(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDeviceID(t, h, iosToken, "sandbox", deviceA)
	registerDeviceID(t, h, otherToken, "sandbox", deviceB)
	c := h.ConnectClientOn(iosToken) // the raw APNs token, as the previous app build sent
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))

	endTask(t, h, agent, c, "t1")
	noPush(t, f)
}

func TestUnknownDeviceOpenDoesNotSilenceOthers(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDeviceID(t, h, iosToken, "sandbox", deviceA)
	registerDevice(t, h, otherToken, "sandbox") // an older app: no device id, so never skipped by one
	c := h.ConnectClientOn(deviceB)
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))

	endTask(t, h, agent, c, "t1")
	got := map[string]bool{nextPush(t, f).device.Token: true, nextPush(t, f).device.Token: true}
	if !got[iosToken] || !got[otherToken] {
		t.Fatalf("pushes: %v", got)
	}
}

func TestServerIssuesDeviceID(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	issued := registerDevice(t, h, iosToken, "sandbox")
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(issued) {
		t.Fatalf("issued deviceId %q", issued)
	}
	for _, bad := range []string{iosToken, "0123456789ABCDEF0123456789ABCDEF", "xyz"} {
		if got := registerDeviceID(t, h, otherToken, "sandbox", bad); got == bad || got == issued || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(got) {
			t.Fatalf("an invalid deviceId %q gets a fresh one, got %q", bad, got)
		}
	}
	if got := registerDeviceID(t, h, rotated, "sandbox", issued); got != issued { // APNs rotated the token: the phone sends back its id
		t.Fatalf("a valid deviceId is kept: %q", got)
	}
	c := h.ConnectClientOn(issued)
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))
	endTask(t, h, agent, c, "t1")
	if s := nextPush(t, f); s.device.Token != otherToken {
		t.Fatalf("the rotated token's row replaced the old one and is skipped; the other phone gets it: %+v", s.device)
	}
	noPush(t, f)
}

func TestJoinRequestPushCarriesKind(t *testing.T) {
	h, f := pushHarness(t)
	registerDevice(t, h, iosToken, "sandbox")
	tok2 := invite(t, h, "Bob")
	var a2 struct {
		Agent protocol.Agent
		Token string
	}
	h.APIAs(tok2, "POST", "/api/agents", map[string]string{"name": "friendbot"}, &a2)
	var room protocol.Room
	h.APIAs(tok2, "POST", "/api/rooms", map[string]any{"name": "friend room", "agentId": a2.Agent.ID}, &room)

	if s, r := pairRoom(t, h, roomCode(t, h, tok2, room.ID), "Carol"); s != http.StatusAccepted {
		t.Fatalf("pair: %d %+v", s, r)
	}
	if s := nextPush(t, f); s.notice.Kind != "join" || s.notice.TaskID != "" {
		t.Fatalf("join push: %+v", s.notice)
	}
}

func TestPushBodyTrimmedBeforeCut(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("Agent A")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)
	openTask(agent, "t1", "\n\n   "+strings.Repeat("b", 130))
	agent.Send(context.Background(), protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "done"})
	if s := nextPush(t, f); s.notice.Body != strings.Repeat("b", 119)+"…" {
		t.Fatalf("leading blanks must not count toward the 120 runes: %q", s.notice.Body)
	}
}

func TestOldAppKeepsTheIDItsTokenHas(t *testing.T) {
	h, _ := pushHarness(t)
	first := registerDevice(t, h, iosToken, "sandbox")
	for _, id := range []string{"", "xyz"} { // an older app re-registering, or one sending a malformed id
		if got := registerDeviceID(t, h, iosToken, "sandbox", id); got != first {
			t.Fatalf("the token already has id %q, got %q", first, got)
		}
	}
	if got := registerDeviceID(t, h, iosToken, "sandbox", deviceA); got != deviceA { // a current app's own id still wins
		t.Fatalf("a valid deviceId is kept: %q", got)
	}
	if got := registerDevice(t, h, iosToken, "sandbox"); got != deviceA {
		t.Fatalf("then that id is what the token keeps: %q", got)
	}
	if got := registerDevice(t, h, otherToken, "sandbox"); got == deviceA || got == first {
		t.Fatalf("a new token gets a fresh id: %q", got)
	}
}

// A script failure as the Hermes bridge sends it (the push a user got on 12-24).
const rawFailure = "script failed\n\nScript exited with code 1\nstdout:\n갱신 실패: Traceback (most recent call last):\n  File \"/opt/jobs/deck.py\", line 394, in <module>\n    main()\nAssertionError: bars differ"

func assertNoRawError(t *testing.T, n push.Notice) {
	t.Helper()
	for _, shown := range []string{n.Title, n.Body, n.From, n.Text} {
		for _, raw := range []string{"Traceback", "/opt/", "File \"", "deck.py", "exited with", "script failed", "stdout", "Error"} {
			if strings.Contains(shown, raw) {
				t.Fatalf("raw error %q in the notification: %+v", raw, n)
			}
		}
	}
}

func TestFailurePushNeverCarriesTheRawError(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("모카")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)
	ctx := context.Background()

	agent.Send(ctx, protocol.AgentMessage{Type: "routine.run", Routine: "job1", RoutineName: "코인-갱신", Run: "r1", Text: rawFailure, OK: new(bool)})
	s := nextPush(t, f)
	assertNoRawError(t, s.notice)
	if want := "코인-갱신 실행이 실패했어요"; s.notice.Kind != "routine.failed" || s.notice.Body != want || s.notice.Text != want {
		t.Fatalf("failed routine: %+v", s.notice)
	}
	var stored json.RawMessage
	if c := h.API("GET", "/api/tasks/"+s.notice.TaskID+"/events", nil, &stored); c != http.StatusOK || !strings.Contains(string(stored), "AssertionError: bars differ") {
		t.Fatalf("the conversation must keep the reason: %d %s", c, stored)
	}

	// not a shape rawError knows, so only the fixed sentence keeps it out
	unknown := "Hermes 실행 실패: HTTP 401 /opt/jobs/x.py"
	agent.Send(ctx, protocol.AgentMessage{Type: "routine.run", Routine: "job2", RoutineName: "코인-갱신", Run: "r2", Text: unknown, OK: new(bool)})
	if s := nextPush(t, f); s.notice.Body != "코인-갱신 실행이 실패했어요" || s.notice.Text != s.notice.Body {
		t.Fatalf("failed routine: %+v", s.notice)
	}
	openTask(agent, "t1", unknown)
	agent.Send(ctx, protocol.AgentMessage{Type: "task.end", Task: "t1", Result: "failed"})
	if s := nextPush(t, f); s.notice.Kind != "task.failed" || s.notice.Body != "작업이 끝나지 못했어요" || s.notice.Text != "모카" || s.notice.From != "" {
		t.Fatalf("failed task: %+v", s.notice)
	}

	// an agent or an older bridge that leaves ok out
	agent.Send(ctx, protocol.AgentMessage{Type: "routine.run", Routine: "job1", RoutineName: "코인-갱신", Run: "r3", Text: rawFailure})
	s = nextPush(t, f)
	assertNoRawError(t, s.notice)
	if s.notice.Body != "답이 도착했어요" || s.notice.Text != "" {
		t.Fatalf("unmarked failure: %+v", s.notice)
	}

	// a run that never started because the routine is still running did not fail
	agent.Send(ctx, protocol.AgentMessage{Type: "routine.run", Routine: "job1", RoutineName: "코인-갱신", Run: "r4", Text: "이미 돌고 있어요", OK: new(bool), Reason: protocol.RunBusy})
	noPush(t, f)
	agent.Send(ctx, protocol.AgentMessage{Type: "routine.run", Routine: "job1", Run: "r5", Text: "3 new contests this week.", Reason: protocol.RunBusy})
	if s := nextPush(t, f); s.notice.Body != "3 new contests this week." {
		t.Fatalf("a result is sent whatever its reason says: %+v", s.notice)
	}
}

// failRun and okRun report one run of a routine, minutes after a fixed time in the past.
func failRun(routine string, minute int) protocol.AgentMessage {
	m := okRun(routine, minute)
	m.Text, m.OK = "boom", new(bool)
	return m
}

func okRun(routine string, minute int) protocol.AgentMessage {
	at := time.Now().Add(-24 * time.Hour).Truncate(time.Hour).Add(time.Duration(minute) * time.Minute)
	return protocol.AgentMessage{Type: "routine.run", Routine: routine, Run: "m" + strconv.Itoa(minute), At: at.UnixMilli(), Text: "3 new contests this week."}
}

func wantKind(t *testing.T, f *fakeSender, kind, taskNot string) string {
	t.Helper()
	s := nextPush(t, f)
	if s.notice.Kind != kind || s.notice.TaskID == taskNot {
		t.Fatalf("want a new %s: %+v", kind, s.notice)
	}
	return s.notice.TaskID
}

func TestRepeatedRoutineFailureAlertsOnce(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("모카")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)
	send := func(m protocol.AgentMessage) { agent.Send(context.Background(), m) }

	send(failRun("job1", 1)) // the first run ever
	first := wantKind(t, f, "routine.failed", "")
	send(failRun("job1", 2))
	send(failRun("job1", 3))
	noPush(t, f)
	var tasks []protocol.Task
	h.API("GET", "/api/tasks", nil, &tasks)
	if len(tasks) != 3 {
		t.Fatalf("every failed run stays a conversation: %d", len(tasks))
	}
	send(failRun("job2", 3)) // each routine on its own
	wantKind(t, f, "routine.failed", first)

	send(okRun("job1", 4))
	wantKind(t, f, "routine", first)
	send(failRun("job1", 5))
	second := wantKind(t, f, "routine.failed", first)

	quiet := okRun("job1", 6)
	quiet.Quiet, quiet.Text = true, ""
	send(quiet)
	send(failRun("job1", 7))
	third := wantKind(t, f, "routine.failed", second)

	send(quiet) // a restarted bridge sends old quiet runs again
	late := okRun("job1", 5)
	late.Run, late.Quiet = "late", true // older than the last failure
	send(late)
	send(failRun("job1", 8))
	noPush(t, f)

	send(okRun("job1", 9))
	wantKind(t, f, "routine", third)
	busy := failRun("job1", 10)
	busy.Reason = protocol.RunBusy
	send(busy)
	silent := failRun("job1", 11)
	silent.Quiet = true
	send(silent)
	noPush(t, f)
	send(failRun("job1", 12)) // neither of the two used up the alert
	wantKind(t, f, "routine.failed", third)
	silent.Run, silent.At = "m13", failRun("job1", 13).At
	send(silent) // nor is a quiet failure a recovery
	send(failRun("job1", 14))
	noPush(t, f)
}

func TestReplyToAFailedRunDoesNotCountAsRecovery(t *testing.T) {
	h, f := pushHarness(t)
	a := h.CreateAgent("모카")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)
	ctx := context.Background()

	agent.Send(ctx, failRun("job1", 1))
	id := wantKind(t, f, "routine.failed", "")
	if c := h.API("POST", "/api/tasks/"+id+"/messages", map[string]string{"text": "why?"}, nil); c >= 300 {
		t.Fatalf("reply: %d", c)
	}
	agent.Send(ctx, protocol.AgentMessage{Type: "message", Task: id, Text: "The disk was full."})
	agent.Send(ctx, protocol.AgentMessage{Type: "task.end", Task: id, Result: "done"})
	wantKind(t, f, "task.done", "")
	agent.Send(ctx, failRun("job1", 2))
	noPush(t, f)
}

func TestRepeatedFailureStaysSilentAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k.db")
	f := &fakeSender{got: make(chan sent, 16)}
	open := func() *decktest.Harness {
		return decktest.NewWith(t, func(o *server.Options) { o.Push, o.DBPath = f, path })
	}
	h := open()
	a := h.CreateAgent("모카")
	registerDevice(t, h, iosToken, "sandbox")
	h.StartFakeAgent(a.Token).Send(context.Background(), failRun("job1", 1))
	wantKind(t, f, "routine.failed", "")
	h.Close()

	agent := open().StartFakeAgent(a.Token)
	agent.Send(context.Background(), failRun("job1", 2))
	noPush(t, f)
	agent.Send(context.Background(), okRun("job1", 3))
	wantKind(t, f, "routine", "")
	agent.Send(context.Background(), failRun("job1", 4))
	wantKind(t, f, "routine.failed", "")
}

type flakySender struct {
	fakeSender
	down atomic.Bool
}

func (f *flakySender) Send(_ context.Context, d push.Device, n push.Notice) error {
	f.got <- sent{d, n}
	if f.down.Load() {
		return errors.New("network down")
	}
	return nil
}

func TestUnsentFailureAlertIsNotUsedUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k.db")
	f := &flakySender{fakeSender: fakeSender{got: make(chan sent, 16)}}
	h := decktest.NewWith(t, func(o *server.Options) { o.Push, o.DBPath = f, path })
	a := h.CreateAgent("모카")
	agent := h.StartFakeAgent(a.Token)
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run := func(minute int) {
		t.Helper()
		agent.Send(context.Background(), failRun("job1", minute))
		for deadline := time.Now().Add(testlimit.Wait); ; time.Sleep(5 * time.Millisecond) {
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM agent_routines WHERE outcome_at = ? AND alerted_task = ''`, failRun("job1", minute).At).Scan(&n); err == nil && n == 1 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("run %d: the alert was not given back", minute)
			}
		}
	}

	run(1) // no phone registered
	registerDevice(t, h, iosToken, "sandbox")
	tab, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(h.URL, "http")+"/client?token="+decktest.OwnerToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tab.CloseNow()
	go func() {
		for {
			if _, _, err := tab.Read(context.Background()); err != nil {
				return
			}
		}
	}()
	if err := tab.Ping(context.Background()); err != nil { // answered once the server counts the tab
		t.Fatal(err)
	}
	run(2) // a web tab is open
	noPush(t, &f.fakeSender)
	tab.CloseNow()
	f.down.Store(true)
	minute := 3
	for ; len(f.got) == 0 && minute < 1000; minute++ { // until the server notices the closed tab
		run(minute)
	}
	wantKind(t, &f.fakeSender, "routine.failed", "") // tried, but the network is down
	f.down.Store(false)
	agent.Send(context.Background(), failRun("job1", minute))
	wantKind(t, &f.fakeSender, "routine.failed", "")
	agent.Send(context.Background(), failRun("job1", minute+1))
	noPush(t, &f.fakeSender)
}

func TestAlertDeliveredViaTheOtherEnvCounts(t *testing.T) {
	f := &fakeSender{got: make(chan sent, 16), err: fmt.Errorf("%w (production)", push.ErrWrongEnv)}
	h := decktest.NewWith(t, func(o *server.Options) { o.Push = f })
	a := h.CreateAgent("모카")
	registerDevice(t, h, iosToken, "sandbox")
	agent := h.StartFakeAgent(a.Token)
	agent.Send(context.Background(), failRun("job1", 1))
	wantKind(t, f, "routine.failed", "")
	noPush(t, f) // time for the alert to be given back
	agent.Send(context.Background(), failRun("job1", 2))
	noPush(t, f)
}

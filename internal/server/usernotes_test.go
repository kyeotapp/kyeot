package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/store"
)

func memoRig(t *testing.T) draftRig { return memoRigWith(t, decktest.New(t)) }

func memoRigWith(t *testing.T, h *decktest.Harness) draftRig {
	r := newDraftRigWith(t, h)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(memoScreen)}), true)
	return r
}

func agentSees(t *testing.T, r draftRig) string {
	t.Helper()
	agentSays(t, r.conn, protocol.AgentMessage{Type: "ui.list"})
	for {
		if m := readServer(t, r.conn); m.Type == "ui.state" {
			return string(m.UI)
		}
	}
}

func patchNotes(t *testing.T, r draftRig, patch map[string]any) {
	t.Helper()
	patch["list"] = "items"
	if s := r.h.API("PATCH", "/api/agents/"+r.id+"/ui/data/memo/notes", patch, nil); s != http.StatusNoContent {
		t.Fatalf("patch notes: %d", s)
	}
}

func ownerAsks(t *testing.T, r draftRig) string {
	t.Helper()
	var task protocol.Task
	if s := r.h.API("POST", "/api/tasks", map[string]any{"agentId": r.id, "text": "look in my notes"}, &task); s != http.StatusCreated {
		t.Fatalf("the owner asks: %d", s)
	}
	return task.ID
}

// The owner's own writing never reaches the agent with its screens, and is searched only while the owner allows it.
func TestAgentReadsNotesOnlyWhenAllowed(t *testing.T) {
	r := memoRig(t)
	putMemo(t, r, `{"items":[{"id":"1","title":"from the agent"}]}`)
	setRow(r, "items", "note:aaaaaaaa", "secret plan\nastryx is a component kit")
	setRow(r, "items", "id:1", "secret edit")
	if s := agentSees(t, r); strings.Contains(s, "secret") || !strings.Contains(s, "from the agent") {
		t.Fatalf("the agent sees its own rows only: %s", s)
	}
	find := func(q string) protocol.ServerMessage {
		return agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.find", Text: q})
	}
	ownerAsks(t, r)
	if a := find("astryx"); *a.OK || strings.Contains(string(a.UI)+a.Reason, "secret") {
		t.Fatalf("off by default: %+v", a)
	}
	patchNotes(t, r, map[string]any{"find": true})
	if a := find("Astryx repo"); !*a.OK || !strings.Contains(string(a.UI), "component kit") || strings.Contains(string(a.UI), "secret edit") {
		t.Fatalf("only what matches: %s", a.UI)
	}
	if a := find("nothing-like-it"); !*a.OK || !strings.Contains(string(a.UI), `"notes":[]`) {
		t.Fatalf("no match is an empty list: %s", a.UI)
	}
	patchNotes(t, r, map[string]any{"find": false})
	if a := find("astryx"); *a.OK {
		t.Fatal("off again")
	}
}

// 「Note this down」 in a conversation: the note is the owner's from then on.
func TestAgentAddsANote(t *testing.T) {
	r := newDraftRig(t)
	add := func(text string) protocol.ServerMessage {
		return agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.add", Text: text})
	}
	if a := add("x"); *a.OK || !strings.Contains(a.Reason, "메모 탭이 없다") {
		t.Fatalf("without a notes tab: %+v", a)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(memoScreen)}), true)
	acked(t, add("Buy milk\nand eggs"), true)
	acked(t, add("Buy milk\nand eggs"), true) // resent after a lost answer
	putMemo(t, r, `{"items":[]}`)
	if got := memoRows(t, r); got != "Buy milk*" {
		t.Fatalf("one note, kept through an upload: %q", got)
	}
	if !strings.Contains(agentSees(t, r), "Buy milk") {
		t.Fatal("the agent sees what it wrote")
	}
	own, _ := ownOf(t, r, "Buy milk")
	if s := setRow(r, "items", own.Key, "Buy oat milk"); s != http.StatusOK {
		t.Fatalf("the owner edits it: %d", s)
	}
	if strings.Contains(agentSees(t, r), "oat") {
		t.Fatal("once the owner edits it, it is theirs alone")
	}
	if s := setRow(r, "items", own.Key, nil); s != http.StatusOK || memoRows(t, r) != "" {
		t.Fatal("the owner deletes it")
	}
}

func TestDigestOfALink(t *testing.T) {
	r := memoRig(t)
	const key = "note:aaaaaaaa"
	ask := func(k string) int {
		return r.h.API("POST", "/api/agents/"+r.id+"/ui/data/memo/digest", map[string]any{"list": "items", "key": k, "lang": "en"}, nil)
	}
	setRow(r, "items", key, "private words https://e.example/a")
	setRow(r, "items", "note:bbbbbbbb", "no link")
	if ask("note:bbbbbbbb") != 400 || ask("note:cccccccc") != 404 {
		t.Fatal("a note without a link, or none")
	}
	run := func(answer string) string {
		t.Helper()
		if s := ask(key); s != http.StatusNoContent {
			t.Fatalf("ask: %d", s)
		}
		var start protocol.ServerMessage
		for start.Type != "task.start" {
			start = readServer(t, r.conn)
		}
		if strings.Contains(start.Text, "private") || !strings.Contains(start.Text, "https://e.example/a") || !start.Quiet {
			t.Fatalf("the agent gets the address alone: %+v", start)
		}
		if v := string(uiOf(t, r.h, r.id).Data["memo"].Value); !strings.Contains(v, `"digesting":true`) {
			t.Fatalf("shown as running: %s", v)
		}
		agentSays(t, r.conn, protocol.AgentMessage{Type: "message", Task: start.Task, Text: answer})
		agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: start.Task, Result: "done"})
		for range 100 {
			if v := string(uiOf(t, r.h, r.id).Data["memo"].Value); !strings.Contains(v, `"digesting"`) {
				return v
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("never ended")
		return ""
	}
	if v := run("Could not read"); !strings.Contains(v, `"digestFailed":true`) || strings.Contains(v, `"digest":`) {
		t.Fatalf("a failure is said: %s", v)
	}
	v := run("- One.\n2. Two.\n\nThree.\nFour.\nTags: kit, #open, a, b")
	if !strings.Contains(v, `"digest":{"lines":["One.","Two.","Three."],"tags":["kit","open","a"],"url":"https://e.example/a"}`) || !strings.Contains(v, "private words") {
		t.Fatalf("under the note, the text untouched: %s", v)
	}
	if strings.Contains(agentSees(t, r), "private") {
		t.Fatal("a summary does not open the note to the agent")
	}
}

func TestNoteReminder(t *testing.T) {
	r := newDraftRigWith(t, decktest.NewWith(t, func(o *server.Options) { o.RemindEvery = 20 * time.Millisecond }))
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(memoScreen)}), true)
	setRow(r, "items", "note:aaaaaaaa", "Look again")
	setRow(r, "items", "note:bbbbbbbb", "Later")
	now := time.Now().UnixMilli()
	set := func(key string, at int64) int {
		return r.h.API("PUT", "/api/agents/"+r.id+"/ui/data/memo/remind", map[string]any{"list": "items", "key": key, "at": at}, nil)
	}
	if set("note:aaaaaaaa", 5) != 400 || set("note:zzzzzzzz", now+1e6) != 404 || set("note:bbbbbbbb", now+1e6) != 204 || set("note:aaaaaaaa", now+400) != 204 {
		t.Fatal("answers")
	}
	var got *protocol.NoteRemind
	r.h.WaitFor(r.c, "note.remind", func(m protocol.ClientMessage) bool {
		if m.Type == "note.remind" {
			got = m.Note
		}
		return got != nil
	})
	value := string(uiOf(t, r.h, r.id).Data["memo"].Value)
	if got.Screen != "memo" || got.Title != "Look again" || !strings.Contains(value, got.Ref) || time.Now().UnixMilli() < now+400 {
		t.Fatalf("%+v", got)
	}
	if strings.Count(value, `"remind":`) != 1 {
		t.Fatalf("the one that came is forgotten, the other waits: %s", value)
	}
}

func digestsOf(t *testing.T, r draftRig, title string) string {
	t.Helper()
	var v struct {
		Items []struct {
			Title string
			Own   struct{ Digests []store.LinkDigest }
		}
	}
	json.Unmarshal(uiOf(t, r.h, r.id).Data["memo"].Value, &v)
	var out []string
	for _, x := range v.Items {
		if x.Title == title {
			for _, d := range x.Own.Digests {
				out = append(out, strings.TrimSpace(d.URL+" "+d.State+" "+strings.Join(d.Lines, " ")))
			}
		}
	}
	return strings.Join(out, ", ")
}

// Every link of a note has a summary of its own: asked, failed and finished apart from the others.
func TestDigestOfEachLink(t *testing.T) {
	r := memoRig(t)
	const key, a, b = "note:aaaaaaaa", "https://a.example/x", "https://b.example/y"
	setRow(r, "items", key, "Two\n"+a+"?\nsee ("+b+").")
	ask := func(url string) int {
		return r.h.API("POST", "/api/agents/"+r.id+"/ui/data/memo/digest", map[string]any{"list": "items", "key": key, "url": url}, nil)
	}
	start := func() protocol.ServerMessage {
		for {
			if m := readServer(t, r.conn); m.Type == "task.start" {
				return m
			}
		}
	}
	finish := func(task, answer, want string) {
		t.Helper()
		agentSays(t, r.conn, protocol.AgentMessage{Type: "message", Task: task, Text: answer})
		agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: task, Result: "done"})
		for range 200 {
			if digestsOf(t, r, "Two") == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%q, want %q", digestsOf(t, r, "Two"), want)
	}
	if s := ask("https://c.example/z"); s != 400 {
		t.Fatalf("a link the note does not have: %d", s)
	}
	if ask(b) != 204 || ask(b) != 204 { // the second changes nothing: it is being read
		t.Fatal("ask")
	}
	second := start()
	if !strings.HasSuffix(second.Text, "\n"+b) {
		t.Fatalf("the link that was asked for: %s", second.Text)
	}
	if ask("") != 204 { // an older app names none
		t.Fatal("ask the first")
	}
	first := start()
	if !strings.HasSuffix(first.Text, "\n"+a) {
		t.Fatalf("the first link, and one task for each: %s", first.Text)
	}
	finish(second.Task, "About b.", b+"  About b., "+a+" running")
	finish(first.Task, "Could not read", b+"  About b., "+a+" failed")
	own, _ := ownOf(t, r, "Two")
	if v := string(uiOf(t, r.h, r.id).Data["memo"].Value); !strings.Contains(v, `"digestFailed":true`) || strings.Contains(v, `"digest":`) {
		t.Fatalf("an older app sees the first link's: %+v %s", own, v)
	}
	patchNotes(t, r, map[string]any{"find": true})
	ownerAsks(t, r)
	if f := agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.find", Text: "about"}); !strings.Contains(string(f.UI), `"digests":[{"lines":["About b."],"url":"`+b+`"}]`) {
		t.Fatalf("found by any link's summary: %s", f.UI)
	}
	setRow(r, "items", key, "Two\n"+a)
	if got := digestsOf(t, r, "Two"); got != a+" failed" {
		t.Fatalf("a link taken out takes its summary along: %q", got)
	}
	setRow(r, "items", key, nil)
	setRow(r, "items", key, "Two\n"+a+" "+b)
	if got := digestsOf(t, r, "Two"); got != "" {
		t.Fatalf("a deleted note leaves no summary: %q", got)
	}
}

// The one summary an older app knows is the first link's, also on a row the agent put.
func TestOldAppSeesTheFirstLinksDigest(t *testing.T) {
	r := memoRig(t)
	putMemo(t, r, `{"items":[{"id":"1","title":"https://a.example/x","subtitle":"https://b.example/y"}]}`)
	ask := func(url string) string {
		if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/data/memo/digest", map[string]any{"list": "items", "key": "id:1", "url": url}, nil); s != 204 {
			t.Fatalf("ask: %d", s)
		}
		return string(uiOf(t, r.h, r.id).Data["memo"].Value)
	}
	if v := ask("https://b.example/y"); strings.Contains(v, `"digesting"`) || !strings.Contains(v, `"state":"running"`) || strings.Contains(v, `"lines":null`) {
		t.Fatalf("the second link's is not the first's: %s", v)
	}
	if v := ask(""); !strings.Contains(v, `"digesting":true`) {
		t.Fatalf("the first link's: %s", v)
	}
}

func TestAgentNoteSummarizesEveryLink(t *testing.T) {
	r := memoRig(t)
	patchNotes(t, r, map[string]any{"digest": true})
	text := "Links"
	for i := range 12 {
		text += fmt.Sprintf("\nhttps://a.example/%d", i)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.add", Text: text}), true)
	if got := digestsOf(t, r, "Links"); strings.Count(got, "running") != 10 || !strings.Contains(got, "https://a.example/9 ") {
		t.Fatalf("each link, ten at most: %s", got)
	}
}

// A conversation started from a note may read that note alone, and only while the agent works in it.
func TestAskAboutANote(t *testing.T) {
	r := memoRig(t)
	long := "Plan\n" + strings.Repeat("secret ", 200) + "the end"
	setRow(r, "items", "note:aaaaaaaa", long)
	setRow(r, "items", "note:bbbbbbbb", "Other secret")
	refOf := func(title string) string {
		var v struct {
			Items []struct {
				Title string
				Own   struct{ Ref string }
			}
		}
		json.Unmarshal(uiOf(t, r.h, r.id).Data["memo"].Value, &v)
		for _, x := range v.Items {
			if x.Title == title {
				return x.Own.Ref
			}
		}
		t.Fatalf("no note %q", title)
		return ""
	}
	plan, other := refOf("Plan"), refOf("Other secret")
	open := func(note string) string {
		t.Helper()
		var task protocol.Task
		if s := r.h.API("POST", "/api/tasks", map[string]any{"agentId": r.id, "text": "about it", "note": note}, &task); s != http.StatusCreated {
			t.Fatalf("start: %d", s)
		}
		return task.ID
	}
	read := func(task, ref string) protocol.ServerMessage {
		return agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.find", Task: task, Ref: ref})
	}
	refused := func(when string, a protocol.ServerMessage) {
		t.Helper()
		if *a.OK || strings.Contains(string(a.UI)+a.Reason, "secret") {
			t.Fatalf("%s: %+v", when, a)
		}
	}
	refused("no conversation", read("", plan))
	asked := open(plan)
	if a := read("", plan); !*a.OK || !strings.Contains(string(a.UI), "the end") {
		t.Fatalf("the whole note, without naming the only conversation: %+v", a)
	}
	refused("another note", read(asked, other))
	refused("no such note", read(asked, "0000000000000000"))
	refused("searching stays off", agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.find", Text: "secret"}))
	plain := open("")
	refused("another conversation", read(plain, plan))
	refused("cannot tell which conversation", read("", plan))
	if a := read(asked, plan); !*a.OK {
		t.Fatalf("named: %+v", a)
	}
	agentSays(t, r.conn, protocol.AgentMessage{Type: "tool", Task: asked, Call: "c1", Phase: "started", Name: "terminal", Summary: "ls"})
	refused("a tool open in one of two is a guess", read("", plan))
	agentSays(t, r.conn, protocol.AgentMessage{Type: "approval", Task: plain, ID: "a1", Question: "rm?", Options: []string{"yes", "no"}})
	if a := read("", plan); !*a.OK {
		t.Fatalf("a conversation waiting for the person does not stand in the way: %+v", a)
	}
	agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: plain, Result: "done"})
	write := func(task string) {
		t.Helper()
		if s := r.h.API("POST", "/api/tasks/"+task+"/messages", map[string]any{"text": "never mind, go on"}, nil); s >= 300 {
			t.Fatalf("message: %d", s)
		}
	}
	for _, q := range []protocol.AgentMessage{{Kind: "choice", Options: []string{"x", "y"}}, {Options: []string{"Go", "Later"}}} {
		q.Type, q.Question = "approval", "which?"
		b := open("")
		q.Task, q.ID = b, "q-"+b
		agentSays(t, r.conn, q)
		if a := read("", plan); !*a.OK {
			t.Fatalf("parked on %v: %+v", q.Options, a)
		}
		write(b) // the request stays open and the task waiting, but the agent works again
		refused("a waiting conversation the owner wrote to is at work", read("", plan))
		agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: b, Result: "done"})
	}
	agentSays(t, r.conn, protocol.AgentMessage{Type: "approval", Task: asked, ID: "a2", Question: "which?", Kind: "choice", Options: []string{"x", "y"}})
	write(asked)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "tool", Task: asked, Call: "c2", Phase: "started", Name: "terminal", Summary: "ls"})
	if a := read("", plan); !*a.OK {
		t.Fatalf("the asked conversation goes on with its question open: %+v", a)
	}
	setRow(r, "items", "note:cccccccc", "Link https://a.example/x")
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/data/memo/digest", map[string]any{"list": "items", "key": "note:cccccccc"}, nil); s != 204 {
		t.Fatalf("digest: %d", s)
	}
	if a := read("", plan); !*a.OK {
		t.Fatalf("a running summary does not stand in the way: %+v", a)
	}
	if s := r.h.API("PUT", "/api/agents/"+r.id+"/ui/data/memo/rows", map[string]any{"list": "items", "key": "note:cccccccc", "text": nil}, nil); s >= 300 {
		t.Fatalf("delete: %d", s)
	}
	if a := read("", plan); !*a.OK {
		t.Fatalf("nor does the summary of a note deleted since: %+v", a)
	}
	agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: asked, Result: "done"})
	refused("after the turn", read(asked, plan))
	if s := r.h.API("POST", "/api/tasks/"+asked+"/messages", map[string]any{"text": "and then?"}, nil); s >= 300 {
		t.Fatalf("go on: %d", s)
	}
	if a := read(asked, plan); !*a.OK {
		t.Fatalf("the next turn of the same conversation: %+v", a)
	}
	refused("a ref that names nothing opens nothing", read(open("0000000000000000"), plan))
	setRow(r, "items", "note:aaaaaaaa", nil)
	setRow(r, "items", "note:aaaaaaaa", "Plan\nsecret again")
	refused("deleting the note closes it", read(asked, plan))
	patchNotes(t, r, map[string]any{"find": true})
	if a := read("", plan); !*a.OK {
		t.Fatalf("searchable notes can be read by ref: %+v", a)
	}
}

// guestRig has a notes tab with searching on and a room whose guest may ask the agent.
type guestRig struct {
	draftRig
	t           *testing.T
	room, guest string
	ref         string // of the note "secret plan"
}

const byGuest, byNobody = "손님", "누가 시킨 일인지"

func newGuestRig(t *testing.T, grace time.Duration) guestRig {
	t.Helper()
	r := memoRigWith(t, decktest.NewWith(t, func(o *server.Options) { o.AgentGrace = grace }))
	setRow(r, "items", "note:aaaaaaaa", "secret plan")
	patchNotes(t, r, map[string]any{"find": true})
	own, _ := ownOf(t, r, "secret plan")
	var room protocol.Room
	if s := r.h.API("POST", "/api/rooms", map[string]string{"name": "Shared", "agentId": r.id}, &room); s != http.StatusCreated {
		t.Fatalf("room: %d", s)
	}
	guest := invite(t, r.h, "Bob")
	guestID := shareRoom(t, r.h, room.ID, guest)
	if s := r.h.API("PATCH", "/api/rooms/"+room.ID+"/members/"+guestID, map[string]string{"role": "agent"}, nil); s != http.StatusOK {
		t.Fatalf("role: %d", s)
	}
	return guestRig{r, t, room.ID, guest, own.Ref}
}

func (g guestRig) ask(token string) string {
	g.t.Helper()
	var task protocol.Task
	if s := g.h.APIAs(token, "POST", "/api/rooms/"+g.room+"/messages", map[string]any{"text": "find it in the notes", "ask": true}, &task); s != http.StatusCreated {
		g.t.Fatalf("ask: %d", s)
	}
	return task.ID
}

func (g guestRig) write(token, task string) {
	g.t.Helper()
	if s := g.h.APIAs(token, "POST", "/api/tasks/"+task+"/messages", map[string]any{"text": "and this"}, nil); s != http.StatusNoContent {
		g.t.Fatalf("write: %d", s)
	}
}

func (g guestRig) cancel(task string) {
	g.t.Helper()
	if s := g.h.API("POST", "/api/tasks/"+task+"/cancel", nil, nil); s >= 300 {
		g.t.Fatalf("cancel: %d", s)
	}
}

func (g guestRig) end(task string) {
	g.t.Helper()
	agentSays(g.t, g.conn, protocol.AgentMessage{Type: "task.end", Task: task, Result: "done"})
	g.h.WaitFor(g.c, "ended", decktest.TaskState(task, protocol.TaskDone)) // the next words come by another connection
}

func (g guestRig) tool(task, call, phase string) {
	g.t.Helper()
	agentSays(g.t, g.conn, protocol.AgentMessage{Type: "tool", Task: task, Call: call, Phase: phase, Name: "terminal", Summary: "x"})
}

// check searches and reads, with and without naming the conversation. why is part of the refusal, "" when both are allowed.
func (g guestRig) check(when, task, why string) {
	g.t.Helper()
	for _, m := range []protocol.AgentMessage{{Text: "secret"}, {Text: "secret", Task: task}, {Ref: g.ref}, {Ref: g.ref, Task: task}} {
		m.Type = "note.find"
		a := agentWrites(g.t, g.conn, m)
		if got := strings.Contains(string(a.UI), "secret plan"); *a.OK != (why == "") || got != (why == "") || !strings.Contains(a.Reason, why) {
			g.t.Fatalf("%s: text %q ref %q task %q: ok %v %s %s", when, m.Text, m.Ref, m.Task, *a.OK, a.Reason, a.UI)
		}
	}
}

// Cancelled here, a guest's request still runs at the agent until it stops.
func TestNotesStayClosedAfterAGuestsRequestIsCancelled(t *testing.T) {
	const grace = 2 * time.Second
	g := newGuestRig(t, grace)
	mine := ownerAsks(t, g.draftRig)
	theirs := g.ask(g.guest)
	g.cancel(theirs)
	g.check("just cancelled", mine, byGuest)
	time.Sleep(grace + 100*time.Millisecond)
	g.check("the agent has been silent in it for the grace period", mine, "")
	g.tool(theirs, "c1", "started")
	g.check("the agent shows up in it again", mine, byGuest)
	time.Sleep(grace + 100*time.Millisecond)
	g.check("at work longer than the grace period", mine, byGuest)
	agentSays(t, g.conn, protocol.AgentMessage{Type: "task.end", Task: theirs, Result: "cancelled"})
	g.check("the end may be an earlier run's", mine, byGuest)
	time.Sleep(grace + 100*time.Millisecond)
	g.check("ended and silent", mine, "")
}

// A guest writes while the owner's turn is ending: the end that arrives after is not the end of the guest's request.
func TestNotesStayClosedWhenAnEarlierEndCrossesAGuest(t *testing.T) {
	const grace = 2 * time.Second
	g := newGuestRig(t, grace)
	mine := ownerAsks(t, g.draftRig)
	shared := g.ask(decktest.OwnerToken)
	g.write(g.guest, shared)
	agentSays(t, g.conn, protocol.AgentMessage{Type: "message", Task: shared, Text: "the answer to the owner"})
	g.end(shared)
	g.check("the owner's answer and its end came after the guest's words", mine, byGuest)
	g.write(decktest.OwnerToken, shared)
	g.check("the owner writes there before the guest's request is over", shared, byGuest)
	g.end(shared)
	time.Sleep(grace + 100*time.Millisecond)
	g.check("ended and silent", mine, "")
	g.write(decktest.OwnerToken, shared)
	g.check("the owner's own turn there", shared, "")
}

// With searching on, notes are for work the owner asked for: not while a room guest's request runs, nor when nobody is known to have asked.
func TestNotesStayClosedToAGuestsRequest(t *testing.T) {
	const grace = 300 * time.Millisecond
	g := newGuestRig(t, grace)
	r, guest, ask, write, end, check := g.draftRig, g.guest, g.ask, g.write, g.end, g.check
	settle := func() { time.Sleep(grace + 50*time.Millisecond) } // someone spoke while the turn ran
	// a note the agent wrote down for the owner comes with its screens, but not in a guest's request
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.add", Text: "dictated code"}), true)
	seesDictated := func(when string, want bool) {
		t.Helper()
		v := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.view", ID: "memo"})
		if list, view := strings.Contains(agentSees(t, r), "dictated"), strings.Contains(string(v.UI), "dictated"); list != want || view != want {
			t.Fatalf("%s: dictated note in ui.list %v, ui.view %v, want %v", when, list, view, want)
		}
	}
	check("nothing runs", "", byNobody)
	mine := ownerAsks(t, r)
	check("the owner asked", mine, "")

	theirs := ask(guest)
	check("a guest's request runs beside the owner's, which the agent names", mine, byGuest)
	seesDictated("a guest's request runs", false)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "approval", Task: theirs, ID: "a1", Question: "rm?", Options: []string{"yes", "no"}})
	check("a guest's request waits for an approval", mine, byGuest)
	end(theirs)
	check("the guest's request ended", mine, "")
	seesDictated("the guest's request ended", true)

	write(guest, theirs)
	check("a guest goes on", theirs, byGuest)
	write(decktest.OwnerToken, theirs)
	check("the owner speaks into a guest's turn", theirs, byGuest)
	end(theirs)
	settle()
	write(decktest.OwnerToken, theirs)
	check("the owner's own turn in a conversation a guest started", theirs, "")
	end(theirs)

	shared := ask(decktest.OwnerToken)
	check("the owner asks in the room", shared, "")
	write(guest, shared)
	check("a guest speaks into the owner's turn", shared, byGuest)
	end(shared)
	settle()

	agentSays(t, r.conn, protocol.AgentMessage{Type: "task.open", Task: "opened-by-agent", Title: "x"})
	check("a conversation the agent opened itself", mine, byNobody)
	end("opened-by-agent")
	check("only the owner's is left", mine, "")
	end(mine)

	// an agent that only reports idle ends its turns without an event
	idled := ask(guest)
	for range 2 {
		agentSays(t, r.conn, protocol.AgentMessage{Type: "message", Task: idled, Text: "a"}, protocol.AgentMessage{Type: "status", State: "idle"})
		r.h.WaitFor(r.c, "idle ends it", decktest.TaskState(idled, protocol.TaskDone))
		write(decktest.OwnerToken, idled)
		check("the owner's turn after an idle end", idled, "")
	}
	write(guest, idled)
	check("a guest speaks after the reopening", idled, byGuest)
	end(idled)
	settle()

	setRow(r, "items", "note:bbbbbbbb", "Link https://a.example/x")
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/data/memo/digest", map[string]any{"list": "items", "key": "note:bbbbbbbb"}, nil); s != http.StatusNoContent {
		t.Fatalf("digest: %d", s)
	}
	check("a link summary is not the owner asking", "", byNobody)
}

// Deleting the whole bundle ends its running link summaries too: left alone they would count as conversations at work.
func TestDroppedBundleEndsItsSummaries(t *testing.T) {
	r := memoRig(t)
	setRow(r, "items", "note:aaaaaaaa", "Link https://a.example/x")
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/data/memo/digest", map[string]any{"list": "items", "key": "note:aaaaaaaa"}, nil); s != 204 {
		t.Fatalf("digest: %d", s)
	}
	for {
		if m := readServer(t, r.conn); m.Type == "task.start" {
			break
		}
	}
	if s := r.h.API("DELETE", "/api/agents/"+r.id+"/ui/data/memo", nil, nil); s >= 300 {
		t.Fatalf("delete: %d", s)
	}
	for {
		if m := readServer(t, r.conn); m.Type == "cancel" {
			return
		}
	}
}

// The same note asked for twice in a row stays one note, made at the later request: the app looks for a note made since it asked.
func TestRepeatedNoteCountsAsMadeNow(t *testing.T) {
	r := memoRig(t)
	made := func() (at int64) {
		t.Helper()
		var v struct {
			Items []struct{ Own struct{ Made int64 } }
		}
		json.Unmarshal(uiOf(t, r.h, r.id).Data["memo"].Value, &v)
		if len(v.Items) != 1 {
			t.Fatalf("%d notes, want 1", len(v.Items))
		}
		return v.Items[0].Own.Made
	}
	add := protocol.AgentMessage{Type: "note.add", Text: "Buy milk"}
	acked(t, agentWrites(t, r.conn, add), true)
	first := made()
	time.Sleep(5 * time.Millisecond)
	acked(t, agentWrites(t, r.conn, add), true)
	if again := made(); again <= first {
		t.Fatalf("made %d, first %d", again, first)
	}
}

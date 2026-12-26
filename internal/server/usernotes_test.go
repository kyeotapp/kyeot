package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
)

func memoRig(t *testing.T) draftRig {
	r := newDraftRig(t)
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

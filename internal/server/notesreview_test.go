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
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

func remindOf(r draftRig, key string, after time.Duration) int {
	return r.h.API("PUT", "/api/agents/"+r.id+"/ui/data/memo/remind", map[string]any{"list": "items", "key": key, "at": time.Now().Add(after).UnixMilli()}, nil)
}

func memoHas(t *testing.T, r draftRig, part string) bool {
	t.Helper()
	return strings.Contains(string(uiOf(t, r.h, r.id).Data["memo"].Value), part)
}

// A screen that points a number at a note gets the wrong value quoted back: never the owner's words.
func TestScreenNotesNeverQuoteTheOwner(t *testing.T) {
	r := memoRig(t)
	setRow(r, "items", "note:aaaaaaaa", "SECRETTITLE\nSECRETBODY")
	readTaskStart(t, r.conn, draftSend(t, r.h, r.id, "edit", true).ID)
	for _, path := range []string{"memo.items.0.own.text", "memo.items.0.title", "memo.items.0.subtitle"} {
		for _, b := range []string{
			`{"type":"funnel","items":[{"label":"x","value":{"$data":"PATH"}}]}`,
			`{"type":"bars","items":[{"label":"x","value":{"$data":"PATH"}}]}`,
			`{"type":"rank","items":[{"label":"x","value":{"$data":"PATH"}}]}`,
			`{"type":"treemap","items":[{"label":"x","value":{"$data":"PATH"}}]}`,
			`{"type":"checklist","items":[{"title":"x","done":{"$data":"PATH"}}]}`,
		} {
			spec := func(id string) json.RawMessage {
				return json.RawMessage(`{"version":1,"id":"` + id + `","title":"P","icon":"bookmark","blocks":[` + strings.ReplaceAll(b, "PATH", path) + `]}`)
			}
			for _, id := range []string{"probe", "habits"} { // habits: into the open draft
				a := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: spec(id)})
				if !*a.OK || strings.Contains(a.Reason, "SECRET") {
					t.Fatalf("%s %s: %s", id, b, a.Reason)
				}
			}
		}
	}
}

func TestReminderWaitsForItsNote(t *testing.T) {
	f := &fakeSender{got: make(chan sent, 16)}
	r := newDraftRigWith(t, decktest.NewWith(t, func(o *server.Options) { o.RemindEvery, o.Push = 20*time.Millisecond, f }))
	registerDevice(t, r.h, iosToken, "sandbox")
	put := func(spec string) {
		acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(spec)}), true)
	}
	put(memoScreen)
	setRow(r, "items", "note:aaaaaaaa", "Look again")
	if s := remindOf(r, "note:aaaaaaaa", 200*time.Millisecond); s >= 300 {
		t.Fatal(s)
	}
	put(strings.Replace(memoScreen, `"notes":true,`, "", 1))
	time.Sleep(400 * time.Millisecond) // the time comes while the tab keeps no notes
	if !memoHas(t, r, `"remind"`) {
		t.Fatal("the reminder was lost with the tab away")
	}
	put(memoScreen)
	for end := time.Now().Add(testlimit.Wait); memoHas(t, r, `"remind"`); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never reminded once the tab was back")
		}
	}
	if n := nextPush(t, f).notice; n.Kind != "note.remind" || n.ScreenID != "memo" { // though a web tab is open
		t.Fatalf("%+v", n)
	}
	noPush(t, f)
}

func TestReminderOutlivesARowLeftOut(t *testing.T) {
	r := memoRig(t)
	all := `{"items":[{"id":"1","title":"A"}]}`
	putMemo(t, r, all)
	if s := remindOf(r, "id:1", time.Hour); s >= 300 {
		t.Fatal(s)
	}
	putMemo(t, r, `{"items":[]}`)
	putMemo(t, r, all)
	if !memoHas(t, r, `"remind"`) {
		t.Fatal("the reminder went with one upload that left the row out")
	}
}

// The agent rebuilds the bundle from its own memory of what it once noted, without the own field.
func TestNotesTheAgentWroteStayDeletedAndEdited(t *testing.T) {
	r := memoRig(t)
	for _, text := range []string{"Buy milk", "Call mom", "Pay rent"} {
		acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.add", Text: text}), true)
	}
	key := func(title string) string { own, _ := ownOf(t, r, title); return own.Key }
	setRow(r, "items", key("Buy milk"), nil)
	setRow(r, "items", key("Call mom"), "Call dad")
	setRow(r, "items", key("Pay rent"), "Pay bills")
	setRow(r, "items", key("Pay bills"), nil)
	putMemo(t, r, `{"items":[{"title":"Buy milk"},{"title":"Call mom"},{"title":"Pay rent"},{"title":"new"}]}`)
	got := memoRows(t, r)
	if strings.Contains(got, "Buy milk") || strings.Contains(got, "Call mom") || strings.Contains(got, "Pay") || !strings.Contains(got, "Call dad") || !strings.Contains(got, "new") {
		t.Fatal(got)
	}
}

func TestDeletingANoteLeavesTheAgentsRowOfThatName(t *testing.T) {
	r := memoRig(t)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.add", Text: "Buy milk"}), true)
	own, _ := ownOf(t, r, "Buy milk")
	putMemo(t, r, `{"items":[{"id":"1","title":"other"}]}`)
	putMemo(t, r, `{"items":[{"id":"1","title":"other"},{"title":"Pay"}]}`)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.add", Text: "Pay"}), true)
	setRow(r, "items", "title:Pay", "MY LONG EDIT")
	pay, _ := ownOf(t, r, "Pay")
	setRow(r, "items", pay.Key, nil)
	setRow(r, "items", own.Key, nil)
	if got := memoRows(t, r); !strings.Contains(got, "MY LONG EDIT") || strings.Contains(got, "Pay") || strings.Contains(got, "Buy milk") {
		t.Fatal(got)
	}
}

func TestEditingOneOfTwoSameRowsKeepsTheOther(t *testing.T) {
	r := memoRig(t)
	putMemo(t, r, `{"items":[{"title":"dup"},{"title":"dup"}]}`)
	setRow(r, "items", "title:dup", "edited")
	if got := memoRows(t, r); !strings.Contains(got, "edited") || !strings.Contains(got, "dup") {
		t.Fatal(got)
	}
}

func TestAnOlderCopyDoesNotOverwrite(t *testing.T) {
	r := memoRig(t)
	save := func(text string, was ...string) int {
		return r.h.API("PUT", "/api/agents/"+r.id+"/ui/data/memo/rows", map[string]any{"list": "items", "key": "note:aaaaaaaa", "text": text, "was": append([]string{}, was...)}, nil)
	}
	for _, c := range []struct {
		text string
		was  []string
		want int
	}{
		{"one", nil, 200},
		{"one", nil, 200}, // sent again after a lost answer
		{"two", []string{"one"}, 200},
		{"from elsewhere", []string{"one"}, http.StatusConflict},
		{"three", []string{"one", "two "}, 200}, // two may have arrived
	} {
		if s := save(c.text, c.was...); s != c.want {
			t.Fatalf("%+v: %d", c, s)
		}
	}
}

// The agent renames a row without an id while the owner is editing it.
func TestEditOfARowThatWentAwayIsAConflict(t *testing.T) {
	r := memoRig(t)
	putMemo(t, r, `{"items":[{"title":"old name"}]}`)
	putMemo(t, r, `{"items":[{"title":"new name"}]}`)
	s := r.h.API("PUT", "/api/agents/"+r.id+"/ui/data/memo/rows", map[string]any{"list": "items", "key": "title:old name", "text": "mine", "was": []string{"old name"}}, nil)
	if s != http.StatusConflict {
		t.Fatal(s)
	}
}

func TestPartThatTurnsNotesOnKnowsItsRows(t *testing.T) {
	r := newDraftRig(t)
	putMemo(t, r, `{"items":[{"id":"1","title":"A"}]}`)
	part := func(notes string) {
		acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.part.put", Part: json.RawMessage(`{"version":1,"id":"memo-part","title":"M","params":{"text":{"kind":"text","default":"d"}},"blocks":[{"type":"text","text":{"$param":"text"}},{"type":"list",` + notes + `"items":{"$data":"memo.items"}}]}`)}), true)
	}
	part("")
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(`{"version":1,"id":"memo","title":"Notes","icon":"bookmark","blocks":[{"type":"use","part":"memo-part"}]}`)}), true)
	part(`"notes":true,`)
	if s := remindOf(r, "id:1", time.Hour); s >= 300 {
		t.Fatal(s)
	}
}

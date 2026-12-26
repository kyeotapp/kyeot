package server_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

// A screen put rechecks the bundles with the owner's rows laid over them. The own field the server adds there is no mistake of the agent's.
func TestRecheckTakesOwnField(t *testing.T) {
	r := memoRig(t)
	put := func(spec string) string {
		t.Helper()
		a := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(spec)})
		acked(t, a, true)
		return a.Reason
	}
	clean := func(when, reason string) {
		t.Helper()
		if w := uiOf(t, r.h, r.id).Data["memo"].Warnings; len(w) != 0 || strings.Contains(reason, store.OwnField) {
			t.Fatalf("%s: stored %v, told the agent %q", when, w, reason)
		}
	}
	putMemo(t, r, `{"items":[{"id":"1","title":"A"},{"id":"2","title":"B"}]}`)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "note.add", Text: "noted by the agent"}), true)
	setRow(r, "items", "note:aaaaaaaa", "typed")
	setRow(r, "items", "id:2", "B edited")
	if s := remindOf(r, "id:1", time.Hour); s >= 300 { // the agent's own row, only marked
		t.Fatal(s)
	}
	if !memoHas(t, r, `"own"`) {
		t.Fatal("no row carries own: this test checks nothing")
	}
	clean("notes screen put again", put(memoScreen))
	clean("another screen put", put(`{"version":1,"id":"other","title":"Other","icon":"bookmark","blocks":[{"type":"text","text":"x"}]}`))
	clean("same list without notes", put(strings.Replace(memoScreen, `"notes":true,`, "", 1)))

	readTaskStart(t, r.conn, draftSend(t, r.h, r.id, "edit", true).ID)
	const habits = `{"version":1,"id":"habits","title":"Habits","icon":"bookmark","blocks":[{"type":"list","items":{"$data":"memo.items"}}]}`
	clean("into an open draft", put(habits))
}

// Only the server's own mark is let through: a field the agent made up is still told.
func TestRecheckStillTellsAnUnknownField(t *testing.T) {
	r := memoRig(t)
	for _, row := range []string{`{"id":"1","title":"A","nope":1}`, `{"id":"1","title":"A","nope":{"ref":"x"}}`} {
		putMemo(t, r, `{"items":[`+row+`]}`)
		if s := remindOf(r, "id:1", time.Hour); s >= 300 {
			t.Fatal(s)
		}
		acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(memoScreen)}), true)
		if w := uiOf(t, r.h, r.id).Data["memo"].Warnings; len(w) != 1 || !strings.Contains(w[0].Reason, "nope") {
			t.Fatalf("%s: %v", row, w)
		}
	}
}

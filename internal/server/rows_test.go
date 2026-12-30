package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

const memoScreen = `{"version":1,"id":"memo","title":"Notes","icon":"bookmark","blocks":[{"type":"list","notes":true,"items":{"$data":"memo.items"}}]}`

func memoRows(t *testing.T, r draftRig) string {
	t.Helper()
	var v struct{ Items []map[string]any }
	json.Unmarshal(uiOf(t, r.h, r.id).Data["memo"].Value, &v)
	var out []string
	for _, x := range v.Items {
		s, _ := x["title"].(string)
		if own, _ := x["own"].(map[string]any); own["key"] != nil {
			s += "*"
		}
		out = append(out, s)
	}
	return strings.Join(out, ",")
}

func setRow(r draftRig, list, key string, text any) int {
	return r.h.API("PUT", "/api/agents/"+r.id+"/ui/data/memo/rows", map[string]any{"list": list, "key": key, "text": text}, nil)
}

func putMemo(t *testing.T, r draftRig, data string) string {
	t.Helper()
	a := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "memo", Data: json.RawMessage(data)})
	acked(t, a, true)
	return a.Reason
}

// What the owner types, edits and deletes is saved without the agent and outlives every later upload of the whole bundle.
func TestOwnerRowsSurviveAgentUploads(t *testing.T) {
	r := newDraftRig(t)
	want := func(when, rows string) {
		t.Helper()
		if got := memoRows(t, r); got != rows {
			t.Fatalf("%s: %q, want %q", when, got, rows)
		}
	}
	ok := func(s int) {
		t.Helper()
		if s != http.StatusOK {
			t.Fatalf("rows: %d", s)
		}
	}
	if s := setRow(r, "items", "note:aaaaaaaa", "early"); s != http.StatusNotFound {
		t.Fatalf("no notes list on any screen: %d", s)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(memoScreen)}), true)
	ok(setRow(r, "items", "note:aaaaaaaa", "first"))
	ok(setRow(r, "items", "note:aaaaaaaa", "first")) // a resend is the same row
	want("typed before any bundle", "first*")

	const mine = `{"items":[{"id":"1","title":"A"},{"title":"B"},{"title":"C"}]}`
	putMemo(t, r, mine)
	want("the bundle arrives", "first*,A,B,C")
	ok(setRow(r, "items", "id:1", "A2"))
	ok(setRow(r, "items", "title:B", nil))
	want("edit and delete the agent's rows", "first*,A2*,C")

	if why := putMemo(t, r, `{"items":[{"id":"1","title":"A new"},{"title":"B"},{"title":"C"},{"title":"D"}]}`); !strings.Contains(why, "B") {
		t.Fatalf("the agent is told B stays deleted: %q", why)
	}
	want("the agent uploads them again, changed", "first*,A2*,C,D")

	// The agent uploads back exactly what it was handed: nothing doubles, and the owner's rows stay theirs.
	putMemo(t, r, string(uiOf(t, r.h, r.id).Data["memo"].Value))
	want("handed back with own", "first*,A2*,C,D")
	putMemo(t, r, `{"items":[{"title":"first"},{"id":"1","title":"A2"},{"title":"C"},{"title":"D"}]}`)
	want("handed back without own", "first*,A2*,C,D")
	ok(setRow(r, "items", "note:aaaaaaaa", nil))
	want("a typed row deleted does not come back", "A2*,C,D")

	putMemo(t, r, `{"items":[]}`)
	want("the agent empties the list: the edit stays", "A2*")
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.remove", Name: "memo"}), true)
	want("the agent removes the bundle", "A2*")
	if s := r.h.API("DELETE", "/api/agents/"+r.id+"/ui/data/memo", nil, nil); s/100 != 2 {
		t.Fatalf("owner deletes the bundle: %d", s)
	}
	want("the owner deletes the bundle", "")
}

func TestOwnerRowsRefused(t *testing.T) {
	r := newDraftRig(t)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(memoScreen)}), true)
	for name, c := range map[string]struct {
		list, key string
		text      any
		want      int
	}{
		"empty text":      {"items", "note:aaaaaaaa", " \n", 400},
		"too long":        {"items", "note:aaaaaaaa", strings.Repeat("가", 10001), 400},
		"bad key":         {"items", "note:a b", "x", 400},
		"no key":          {"items", "", "x", 400},
		"another list":    {"other", "note:aaaaaaaa", "x", 404},
		"no such row":     {"items", "title:zzz", "x", 404},
		"delete no row":   {"items", "title:zzz", nil, 404},
		"longest allowed": {"items", "note:aaaaaaaa", strings.Repeat("가", 10000), 200},
	} {
		if s := setRow(r, c.list, c.key, c.text); s != c.want {
			t.Errorf("%s: %d, want %d", name, s, c.want)
		}
	}
	other := r.h.CreateAgent("B")
	if s := r.h.API("PUT", "/api/agents/"+other.Agent.ID+"/ui/data/memo/rows", map[string]any{"list": "items", "key": "note:aaaaaaaa", "text": "x"}, nil); s != http.StatusNotFound {
		t.Errorf("an agent without notes: %d", s)
	}
}

type memoOwn struct {
	Ref          string
	Key, Text    string
	Made, Edited int64
}

func ownOf(t *testing.T, r draftRig, title string) (own memoOwn, subtitle string) {
	t.Helper()
	var v struct {
		Items []struct {
			Title, Subtitle string
			Own             memoOwn
		}
	}
	json.Unmarshal(uiOf(t, r.h, r.id).Data["memo"].Value, &v)
	for _, x := range v.Items {
		if x.Title == title {
			return x.Own, x.Subtitle
		}
	}
	t.Fatalf("no row %q", title)
	return
}

// A note keeps its whole text and when it was made; an agent's row counts from when it was first seen, not from its last upload.
func TestNotesKeepTextTimesAndSort(t *testing.T) {
	r := newDraftRig(t)
	putMemo(t, r, `{"items":[{"id":"1","title":"A"}]}`)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(memoScreen)}), true)
	a, _ := ownOf(t, r, "A")
	if a.Made == 0 || a.Key != "" {
		t.Fatalf("a row there before the screen has a time: %+v", a)
	}
	setRow(r, "items", "note:aaaaaaaa", "Title\n\nbody  one\nbody two")
	n, sub := ownOf(t, r, "Title")
	if n.Text != "Title\n\nbody  one\nbody two" || sub != "body one body two" || n.Made == 0 {
		t.Fatalf("%+v %q", n, sub)
	}
	time.Sleep(5 * time.Millisecond)
	setRow(r, "items", "note:aaaaaaaa", "Title 2")
	setRow(r, "items", "id:1", "A2")
	putMemo(t, r, `{"items":[{"id":"1","title":"A"},{"title":"new"}]}`)
	n2, _ := ownOf(t, r, "Title 2")
	a2, _ := ownOf(t, r, "A2")
	if n2.Made != n.Made || n2.Edited <= n.Edited || a2.Made != a.Made || a2.Edited <= a.Edited {
		t.Fatalf("made stays, edited moves: %+v %+v, %+v %+v", n, n2, a, a2)
	}
	set := func(list string, patch map[string]any) int {
		patch["list"] = list
		return r.h.API("PATCH", "/api/agents/"+r.id+"/ui/data/memo/notes", patch, nil)
	}
	if set("items", map[string]any{"by": "size"}) != 400 || set("other", map[string]any{"by": "title"}) != 404 || set("items", map[string]any{"by": "title", "up": true}) != 204 || set("items", map[string]any{"find": true}) != 204 {
		t.Fatal("settings answers")
	}
	putMemo(t, r, `{"items":[]}`)
	if n := uiOf(t, r.h, r.id).Data["memo"].Notes["items"]; n != (store.NoteList{By: "title", Up: true, Find: true}) {
		t.Fatalf("settings are kept one by one and outlive an upload: %+v", n)
	}
}

// The skill tells agents to give their rows an id, so an id is no mistake.
func TestRowIDsBringNoWarning(t *testing.T) {
	r := memoRig(t)
	a := agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: "memo", Data: json.RawMessage(`{"items":[{"id":"a","title":"x"}]}`)})
	if w := uiOf(t, r.h, r.id).Data["memo"].Warnings; !*a.OK || a.Reason != "" || len(w) != 0 {
		t.Fatalf("%+v %v", a, w)
	}
}

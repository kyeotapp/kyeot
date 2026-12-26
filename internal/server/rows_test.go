package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

const memoScreen = `{"version":1,"id":"memo","title":"Notes","icon":"bookmark","blocks":[{"type":"input","to":"memo.items","placeholder":"Write"},{"type":"list","items":{"$data":"memo.items"}}]}`

func memoRows(t *testing.T, r draftRig) string {
	t.Helper()
	var v struct{ Items []map[string]any }
	json.Unmarshal(uiOf(t, r.h, r.id).Data["memo"].Value, &v)
	var out []string
	for _, x := range v.Items {
		s, _ := x["title"].(string)
		if x["own"] != nil {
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
		t.Fatalf("no input on any screen: %d", s)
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
		"too long":        {"items", "note:aaaaaaaa", strings.Repeat("가", 2001), 400},
		"bad key":         {"items", "note:a b", "x", 400},
		"no key":          {"items", "", "x", 400},
		"another list":    {"other", "note:aaaaaaaa", "x", 404},
		"no such row":     {"items", "title:zzz", "x", 404},
		"delete no row":   {"items", "title:zzz", nil, 404},
		"longest allowed": {"items", "note:aaaaaaaa", strings.Repeat("가", 2000), 200},
	} {
		if s := setRow(r, c.list, c.key, c.text); s != c.want {
			t.Errorf("%s: %d, want %d", name, s, c.want)
		}
	}
	other := r.h.CreateAgent("B")
	if s := r.h.API("PUT", "/api/agents/"+other.Agent.ID+"/ui/data/memo/rows", map[string]any{"list": "items", "key": "note:aaaaaaaa", "text": "x"}, nil); s != http.StatusNotFound {
		t.Errorf("an agent without the input: %d", s)
	}
}

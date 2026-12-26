package server_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

func (r chatRig) view(t *testing.T, id string) uicatalog.View {
	t.Helper()
	m := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.view", ID: id})
	acked(t, m, true)
	var v uicatalog.View
	if err := json.Unmarshal(m.UI, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The bridge names no task; the report still tells the preview with its own data, not the saved screen.
func TestViewTellsThePreview(t *testing.T) {
	r := newChatRig(t)
	if v := r.view(t, "habits"); v.State != "saved" {
		t.Fatalf("state %q", v.State)
	}
	r.ask(t, true)
	r.put(t, gymV1, "", "")
	v := r.view(t, "gym")
	if v.State != "preview" || v.Checks[0].Check != "data" || v.Checks[0].Result != "fix" {
		t.Fatalf("before its data: %+v", v)
	}
	r.data(t, "gym", `{"runs":7}`)
	if v = r.view(t, "gym"); !strings.Contains(strings.Join(v.Blocks[0].Shows, " "), "7") {
		t.Fatalf("the draft's data: %+v", v.Blocks)
	}
	if !slices.ContainsFunc(v.Checks, func(c uicatalog.Check) bool { return c.Check == "refresh" && c.Result == "look" }) {
		t.Fatalf("nothing refreshes it: %+v", v.Checks)
	}
	for _, i := range v.Checks {
		if i.Result == "fix" {
			t.Fatalf("still broken: %+v", i)
		}
	}
}

func TestViewOfNoScreen(t *testing.T) {
	r := newChatRig(t)
	m := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.view", ID: "nope"})
	if acked(t, m, false); !strings.HasPrefix(m.Reason, "no such screen") {
		t.Fatalf("reason %q", m.Reason)
	}
}

// With a refresh on the screen a number written in on purpose is still only worth a look; a refresh of a bundle nobody shows is told.
func TestViewOfARefresh(t *testing.T) {
	r := newChatRig(t)
	r.ask(t, true)
	r.put(t, `{"version":1,"id":"gym","title":"Gym","icon":"star","blocks":[{"type":"stat","label":"Best","value":12},{"type":"stat","label":"Runs","value":{"$data":"gym.runs"}},{"type":"refresh","say":"again","data":"other"}]}`, "", "")
	r.data(t, "gym", `{"runs":7}`)
	var got []uicatalog.Check
	for _, c := range r.view(t, "gym").Checks {
		if c.Check == "refresh" {
			got = append(got, c)
		}
	}
	if len(got) != 2 || got[0].Result != "look" || got[1].Result != "look" || !slices.ContainsFunc(got, func(c uicatalog.Check) bool { return c.Text == "other" }) {
		t.Fatalf("%+v", got)
	}
}

func TestViewOfARefreshWithNoSuchRoutine(t *testing.T) {
	r := newChatRig(t)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "report", Report: json.RawMessage(`{"routines":[{"id":"job_1","name":"Morning"}]}`)})
	r.ask(t, true)
	for id, want := range map[string]bool{"job_1": false, "job_2": true} {
		r.put(t, `{"version":1,"id":"gym","title":"Gym","icon":"star","blocks":[{"type":"text","text":"x"},{"type":"refresh","routine":"`+id+`"}]}`, "", "")
		if got := slices.ContainsFunc(r.view(t, "gym").Checks, func(c uicatalog.Check) bool { return c.Check == "refresh" && c.Text == id }); got != want {
			t.Errorf("%s told: %v", id, got)
		}
	}
}

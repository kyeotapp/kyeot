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

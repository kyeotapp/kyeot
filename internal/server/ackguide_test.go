package server_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

// A rejection or a note names the page that explains it; a plain ok names none.
func TestAckNamesTheGuidePage(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()
	send := func(m map[string]any) protocol.ServerMessage {
		t.Helper()
		agent.Send(ctx, m)
		return recv(t, agent.Acks)
	}
	screen := func(id, blocks string) json.RawMessage {
		return json.RawMessage(`{"version":1,"id":"` + id + `","title":"t","icon":"star","blocks":[` + blocks + `]}`)
	}
	for _, tc := range []struct {
		name  string
		msg   map[string]any
		ok    bool
		guide string
	}{
		{"accepted without a note", map[string]any{"type": "ui.put", "screen": screen("a", `{"type":"divider"}`)}, true, ""},
		{"unknown prop of a component", map[string]any{"type": "ui.put", "screen": screen("x", `{"type":"stat","label":"a","value":1,"nope":1}`)}, false, "component/stat"},
		{"bad link", map[string]any{"type": "ui.put", "screen": screen("x", `{"type":"list","items":[{"title":"a","link":{"url":"https://example.com"}}]}`)}, false, "links"},
		{"refresh with nothing to do", map[string]any{"type": "ui.put", "screen": screen("x", `{"type":"refresh"}`)}, false, "refresh"},
		{"unknown component", map[string]any{"type": "ui.put", "screen": screen("x", `{"type":"map"}`)}, false, "replies"},
		{"replace without place", map[string]any{"type": "ui.put", "screen": screen("x", `{"type":"divider"}`), "replace": "a"}, false, "place"},
		{"layout that drops a tab", map[string]any{"type": "ui.layout", "tabs": []string{}}, false, "place"},
		{"removing a missing screen", map[string]any{"type": "ui.remove", "id": "nope"}, false, "remove"},
		{"removing a missing bundle", map[string]any{"type": "data.remove", "name": "nope"}, false, "remove"},
		{"removing a missing part", map[string]any{"type": "ui.part.remove", "id": "nope"}, false, "remove"},
		{"bundle named deck", map[string]any{"type": "data.put", "name": "deck", "data": map[string]any{}}, false, "data"},
		{"bad part", map[string]any{"type": "ui.part.put", "part": map[string]any{"version": 1}}, false, "parts"},
		{"unknown template", map[string]any{"type": "ui.template", "id": "nope"}, false, "templates"},
		{"versions of a missing screen", map[string]any{"type": "ui.versions", "id": "nope"}, false, "versions"},
		{"note with no notes tab", map[string]any{"type": "note.add", "text": "x"}, false, "notes"},
		{"screen that reads a bundle", map[string]any{"type": "ui.put", "screen": screen("b", `{"type":"stat","label":"a","value":{"$data":"nums.total"}}`)}, true, "data"},
		{"bundle whose shape the screen cannot draw", map[string]any{"type": "data.put", "name": "nums", "data": map[string]any{"total": "many"}}, true, "data"},
		{"bundle that fits", map[string]any{"type": "data.put", "name": "nums", "data": map[string]any{"total": 3}}, true, ""},
		{"date the countdown cannot read", map[string]any{"type": "ui.put", "screen": screen("c", `{"type":"countdown","label":"a","to":"soon"}`)}, true, "component/countdown"},
	} {
		ack := send(tc.msg)
		if ack.Type != "ui.ack" || ack.OK == nil || *ack.OK != tc.ok {
			t.Errorf("%s: ok %v wanted: %+v", tc.name, tc.ok, ack)
			continue
		}
		if ack.Guide != tc.guide {
			t.Errorf("%s: guide %q, want %q (reason %q)", tc.name, ack.Guide, tc.guide, ack.Reason)
		}
		if ack.Guide != "" && ack.Reason == "" {
			t.Errorf("%s: a guide without a reason", tc.name)
		}
	}
	// A full tab bar: the screen is saved outside it and the note says where it went.
	for _, id := range []string{"t2", "t3", "t4"} {
		send(map[string]any{"type": "ui.put", "screen": screen(id, `{"type":"divider"}`), "place": "tab"})
	}
	if ack := send(map[string]any{"type": "ui.put", "screen": screen("t5", `{"type":"divider"}`), "place": "tab"}); !okAck(ack) || ack.Guide != "place" || ack.Reason == "" {
		t.Errorf("a screen that did not fit the tab bar names the place page: %+v", ack)
	}
}

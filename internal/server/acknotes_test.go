package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

func putBundle(name, data string) protocol.AgentMessage {
	return protocol.AgentMessage{Type: "data.put", Name: name, Data: json.RawMessage(data)}
}

func putBlocks(id, blocks string) protocol.AgentMessage {
	return protocol.AgentMessage{Type: "ui.put", ID: id, Place: "off", Screen: json.RawMessage(`{"version":1,"id":"` + id + `","title":"T","icon":"star","blocks":[` + blocks + `]}`)}
}

// says checks an accepted write: ok, and the reason holds want, or is empty when want is "".
func says(t *testing.T, r draftRig, m protocol.AgentMessage, want string) protocol.ServerMessage {
	t.Helper()
	ack := agentWrites(t, r.conn, m)
	acked(t, ack, true)
	if (want == "") != (ack.Reason == "") || !strings.Contains(ack.Reason, want) {
		t.Fatalf("%s %s%s: want reason %q, got %q", m.Type, m.Name, m.ID, want, ack.Reason)
	}
	return ack
}

func refused(t *testing.T, r draftRig, m protocol.AgentMessage, want string) {
	t.Helper()
	ack := agentWrites(t, r.conn, m)
	acked(t, ack, false)
	if !strings.Contains(ack.Reason, want) {
		t.Fatalf("%s: want refusal %q, got %q", m.Type, want, ack.Reason)
	}
}

func TestAckTellsBlankValues(t *testing.T) {
	r := newDraftRig(t)
	says(t, r, putBundle("sales", `{"days":[{"date":"2026-11-24","value":1}],"rows":[{"label":"a","value":1}]}`), "")
	says(t, r, putBlocks("sales", `{"type":"bars","items":{"$data":"sales.rows"}},{"type":"calendar","items":{"$data":"sales.days"}}`), "")
	says(t, r, putBundle("sales", `{"days":[{"date":"2026-11-24","value":1}],"rows":[{"label":"a","value":"1,200"}]}`), "`sales.rows.0.value`")
	says(t, r, putBundle("sales", `{"days":[{"date":"11/24","value":1}],"rows":[{"label":"a","value":1}]}`), "`sales.days.0.date`")
	if ws := uiOf(t, r.h, r.id).Data["sales"].Warnings; len(ws) != 0 {
		t.Fatalf("the app is not sent the new notes: %+v", ws)
	}
	says(t, r, putBlocks("cost", `{"type":"stat","label":"a","value":{"$data":"deck.costs.toady"}}`), "`deck.costs.toady`")
	says(t, r, putBlocks("cost", `{"type":"stat","label":"a","value":{"$data":"deck.costs.today"}}`), "")
}

func TestAckTellsBundleNames(t *testing.T) {
	r := newDraftRig(t)
	says(t, r, putBundle("weather", `{"n":1}`), "") // a new tab's bundle comes before its spec
	says(t, r, putBundle("habitz", `{"streak":4}`), "one reads `habits`")
	says(t, r, putBlocks("rain", `{"type":"stat","label":"a","value":{"$data":"weathr.n"}}`), "there is a bundle `weather`; is `weathr` a typo?")
	says(t, r, putBundle("other", `{"n":1}`), "screens still wait for `weathr`")
	says(t, r, putBlocks("rain", `{"type":"stat","label":"a","value":{"$data":"weather.n"}}`), "")
	says(t, r, putBundle("other", `{"n":1}`), "")
	says(t, r, putBlocks("opt", `{"type":"stat","label":"a","value":{"$data":"errors.n"},"hideWhenEmpty":true}`), "") // hides on purpose until it comes
	says(t, r, putBlocks("opt", `{"type":"stat","label":"a","value":{"$data":"weathr.n"},"hideWhenEmpty":true}`), "is `weathr` a typo?")
	says(t, r, putBlocks("opt", `{"type":"text","text":"a"}`), "")
	says(t, r, putBlocks("mac", `{"type":"stat","label":"a","value":{"$data":"disk.free_gb"}}`), "") // sensors fill it
	says(t, r, putBlocks("news", `{"type":"refresh","data":"feeds","say":"x"},{"type":"text","text":"a"}`), "")
	says(t, r, putBundle("feeds", `{"n":1}`), "")
	says(t, r, putBundle("feeds", `{"n":2}`), "") // named by refresh only, near nothing
}

func TestAckTellsDraft(t *testing.T) {
	const inDraft = "saved in the draft, not live: the person is editing the screen habits"
	r := newDraftRig(t)
	task := draftSend(t, r.h, r.id, "add reading", true)
	readTaskStart(t, r.conn, task.ID)
	says(t, r, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}, inDraft)
	says(t, r, putBundle("habits", `{"streak":4}`), inDraft)
	says(t, r, putBundle("other", `{"n":1}`), "") // outside the edit: live
	ack := says(t, r, protocol.AgentMessage{Type: "ui.revert", ID: "habits", To: 1}, inDraft)
	if strings.Contains(ack.Reason, "as version") || !strings.Contains(ack.Reason, "version 1 is restored in the draft only") {
		t.Fatalf("no new version was made: %q", ack.Reason)
	}
	says(t, r, protocol.AgentMessage{Type: "data.remove", Name: "habits"}, inDraft)
	says(t, r, protocol.AgentMessage{Type: "ui.put", Screen: json.RawMessage(habitsV2)}, "no bundle yet for `habits`") // removed in the draft, still live
	refused(t, r, protocol.AgentMessage{Type: "ui.remove", ID: "habits"}, "Try again after they save or discard")

	if s := draftAction(r.h, r.id, "discard", true); s != http.StatusNoContent {
		t.Fatalf("stop and discard: %d", s)
	}
	refused(t, r, putBundle("habits", `{"streak":5}`), "if not (a routine), send it again in 15 seconds")
	tagged := putBundle("habits", `{"streak":5}`)
	tagged.Task = task.ID
	refused(t, r, tagged, "this write is dropped. Do not send it again")
}

func TestAckTellsLockedScreen(t *testing.T) {
	r := newDraftRig(t)
	if s := r.h.API("PUT", "/api/agents/"+r.id+"/ui/locked", map[string]any{"locked": []string{"habits"}}, nil); s >= 300 {
		t.Fatalf("lock: %d", s)
	}
	refused(t, r, protocol.AgentMessage{Type: "ui.remove", ID: "habits"}, "Trying again does not help")
}

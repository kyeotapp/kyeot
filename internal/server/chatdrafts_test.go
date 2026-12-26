package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

const gymV1 = `{"version":1,"id":"gym","title":"Gym","icon":"star","blocks":[{"type":"stat","label":"Runs","value":{"$data":"gym.runs"}}]}`

type chatRig struct{ draftRig }

func newChatRig(t *testing.T) chatRig { return chatRig{newDraftRig(t)} }

func (r chatRig) ask(t *testing.T, draft bool) string {
	t.Helper()
	var task protocol.Task
	if s := r.h.API("POST", "/api/tasks", map[string]any{"agentId": r.id, "text": "make a gym tab", "draft": draft}, &task); s != http.StatusCreated {
		t.Fatalf("task: %d", s)
	}
	readTaskStart(t, r.conn, task.ID)
	return task.ID
}

func (r chatRig) put(t *testing.T, spec, task, place string) protocol.ServerMessage {
	t.Helper()
	m := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.put", Task: task, Place: place, Screen: json.RawMessage(spec)})
	acked(t, m, true)
	return m
}

func (r chatRig) data(t *testing.T, name, value string) {
	t.Helper()
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Name: name, Data: json.RawMessage(value)}), true)
}

func (r chatRig) act(screen, act string) int {
	return r.h.API("POST", "/api/agents/"+r.id+"/ui/screens/"+screen+"/draft/"+act, nil, nil)
}

func (r chatRig) tabs(t *testing.T) []string {
	t.Helper()
	var u struct{ Tabs []string }
	r.h.API("GET", "/api/agents/"+r.id+"/ui", nil, &u)
	return u.Tabs
}

// events are the task's screen events as "id how draft".
func (r chatRig) events(t *testing.T, task string) (out []string) {
	t.Helper()
	var list []protocol.Event
	r.h.API("GET", "/api/tasks/"+task+"/events", nil, &list)
	for _, e := range list {
		if e.Type == protocol.EventScreen {
			var p struct{ ID, How, Draft string }
			json.Unmarshal(e.Payload, &p)
			out = append(out, strings.TrimSpace(p.ID+" "+p.How+" "+p.Draft))
		}
	}
	return out
}

// The Hermes bridge tags no task, so the write names none: a new screen still waits for the person.
func TestChatNewScreenWaitsUntilAdded(t *testing.T) {
	r := newChatRig(t)
	task := r.ask(t, true)
	r.data(t, "gym", `{"runs":3}`)
	if m := r.put(t, gymV1, "", "tab"); !strings.Contains(m.Reason, "preview") {
		t.Fatalf("the agent is told it is not added: %q", m.Reason)
	}
	r.data(t, "gym", `{"runs":4}`)
	u := uiOf(t, r.h, r.id)
	if specOf(u, "gym") != "" || slices.Contains(r.tabs(t), "gym") {
		t.Fatalf("saved or on the bar before the person added it: %v", r.tabs(t))
	}
	d := u.Drafts["gym"]
	if d.Chat != task || d.Spec == nil || string(d.Data["gym"].Value) != `{"runs":4}` {
		t.Fatalf("the draft: %+v", d)
	}
	if s := r.act("gym", "save"); s != http.StatusNoContent {
		t.Fatalf("add: %d", s)
	}
	u = uiOf(t, r.h, r.id)
	if specOf(u, "gym") == "" || !slices.Contains(r.tabs(t), "gym") || string(u.Data["gym"].Value) != `{"runs":4}` || len(u.Drafts) != 0 {
		t.Fatalf("added: %v %+v", r.tabs(t), u.Drafts)
	}
	if got := r.events(t, task); !slices.Equal(got, []string{"gym made open", "gym made saved"}) {
		t.Fatalf("events %v", got)
	}
}

func TestChatChangeOfSavedScreenWaits(t *testing.T) {
	r := newChatRig(t)
	task := r.ask(t, true)
	r.put(t, habitsV2, task, "")
	r.put(t, strings.Replace(habitsV2, "20 pages", "30 pages", 1), "", "")
	if u := uiOf(t, r.h, r.id); specOf(u, "habits") != r.saved || !strings.Contains(string(u.Drafts["habits"].Spec), "30 pages") {
		t.Fatalf("the saved screen changed, or the second write is not in the draft")
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.revert", ID: "habits", To: 1}), true)
	if u := uiOf(t, r.h, r.id); specOf(u, "habits") != r.saved || strings.Contains(string(u.Drafts["habits"].Spec), "pages") {
		t.Fatalf("a revert goes to the same draft: %s", u.Drafts["habits"].Spec)
	}
	if s := r.act("habits", "discard"); s != http.StatusNoContent {
		t.Fatalf("discard %d", s)
	}
	if u := uiOf(t, r.h, r.id); specOf(u, "habits") != r.saved || len(u.Drafts) != 0 {
		t.Fatal("discard left something")
	}
}

// An app that does not show drafts gets what it always got, also in a conversation another app drafted in.
func TestChatWithoutDraftStaysLive(t *testing.T) {
	r := newChatRig(t)
	task := r.ask(t, true)
	if s := r.h.API("POST", "/api/tasks/"+task+"/messages", map[string]any{"text": "go on"}, nil); s != http.StatusNoContent {
		t.Fatalf("message: %d", s)
	}
	r.put(t, gymV1, "", "")
	if u := uiOf(t, r.h, r.id); specOf(u, "gym") == "" || len(u.Drafts) != 0 {
		t.Fatal("an old app's turn went to a draft it cannot show")
	}
}

// A write that cannot be told to come from the conversation is saved, as a routine's is.
func TestChatDraftLeavesOtherWritersLive(t *testing.T) {
	r := newChatRig(t)
	task := r.ask(t, true)
	r.put(t, gymV1, task, "")
	other := r.ask(t, false)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: other, Name: "gym", Data: json.RawMessage(`{"runs":9}`)}), true)
	if u := uiOf(t, r.h, r.id); string(u.Data["gym"].Value) != `{"runs":9}` || u.Drafts["gym"].Data["gym"] != nil {
		t.Fatalf("another task's bundle went to the draft: %+v", u.Drafts["gym"])
	}
}

func TestChatDraftBringsItsDetailScreens(t *testing.T) {
	r := newChatRig(t)
	r.ask(t, true)
	r.put(t, `{"version":1,"id":"gym-day","title":"Day","icon":"star","blocks":[{"type":"text","text":"x"}]}`, "", "hidden")
	r.put(t, strings.Replace(gymV1, `"label":"Runs"`, `"label":"Runs","link":{"to":"gym-day"}`, 1), "", "")
	if u := uiOf(t, r.h, r.id); !u.Drafts["gym-day"].Hidden || u.Drafts["gym"].Hidden {
		t.Fatalf("hidden: %+v", u.Drafts)
	}
	if s := r.act("gym", "save"); s != http.StatusNoContent {
		t.Fatalf("add: %d", s)
	}
	u := uiOf(t, r.h, r.id)
	if specOf(u, "gym-day") == "" || len(u.Drafts) != 0 || slices.Contains(r.tabs(t), "gym-day") {
		t.Fatalf("the linked screen: tabs %v drafts %v", r.tabs(t), u.Drafts)
	}
}

// A template puts linked screens first, then the main one, all reading one bundle: the preview the person opens must hold it, whichever draft took the write.
func TestChatDraftsShareTheirBundle(t *testing.T) {
	other := strings.NewReplacer(`"id":"gym"`, `"id":"gym-all"`, `"Gym"`, `"All"`).Replace(gymV1)
	r := newChatRig(t)
	r.ask(t, true)
	r.put(t, other, "", "hidden")
	r.data(t, "gym", `{"runs":1}`)
	r.put(t, gymV1, "", "") // after the bundle: takes it over
	if got := r.held(t, "gym"); got != `{"runs":1}` {
		t.Fatalf("a screen put after its bundle has %q", got)
	}
	r.data(t, "gym", `{"runs":2}`)
	for _, id := range []string{"gym", "gym-all"} {
		if got := r.held(t, id); got != `{"runs":2}` {
			t.Fatalf("%s has %q", id, got)
		}
	}
	if s := r.act("gym", "save"); s != http.StatusNoContent {
		t.Fatalf("add: %d", s)
	}
	if u := uiOf(t, r.h, r.id); string(u.Data["gym"].Value) != `{"runs":2}` {
		t.Fatalf("added without its data: %+v", u.Data["gym"])
	}
}

// held is the gym bundle a draft holds.
func (r chatRig) held(t *testing.T, screen string) string {
	t.Helper()
	if row := uiOf(t, r.h, r.id).Drafts[screen].Data["gym"]; row != nil {
		return string(row.Value)
	}
	return ""
}

// Dropping a new screen takes the bundle uploaded for it; deleting the conversation drops what it left.
func TestChatDraftGoesWithItsBundleAndConversation(t *testing.T) {
	r := newChatRig(t)
	task := r.ask(t, true)
	r.data(t, "gym", `{"runs":3}`)
	r.put(t, gymV1, "", "")
	r.put(t, habitsV2, "", "")
	agentSays(t, r.conn, protocol.AgentMessage{Type: "task.end", Task: task, Result: "done"})
	r.h.WaitFor(r.c, "done", decktest.TaskState(task, "done"))
	if s := r.h.API("DELETE", "/api/tasks/"+task, nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete: %d", s)
	}
	u := uiOf(t, r.h, r.id)
	if _, ok := u.Data["gym"]; ok || len(u.Drafts) != 0 {
		t.Fatalf("left: data %v drafts %v", u.Data, u.Drafts)
	}
	if _, ok := u.Data["habits"]; !ok || specOf(u, "habits") != r.saved {
		t.Fatal("a saved screen or its bundle went too")
	}
}

func TestChatDraftIsRefusedOnTheTabBar(t *testing.T) {
	r := newChatRig(t)
	r.ask(t, true)
	r.put(t, gymV1, "", "")
	m := agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.layout", Tabs: append(r.tabs(t), "gym")})
	if acked(t, m, false); !strings.Contains(m.Reason, "preview") {
		t.Fatalf("reason %q", m.Reason)
	}
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "ui.remove", ID: "gym"}), true)
	if u := uiOf(t, r.h, r.id); len(u.Drafts) != 0 {
		t.Fatal("the agent takes back its own preview")
	}
}

// A preview left over from one conversation can be finished in another.
func TestChatDraftMovesToTheNextConversation(t *testing.T) {
	r := newChatRig(t)
	first := r.ask(t, true)
	r.put(t, gymV1, first, "")
	second := r.ask(t, true)
	r.put(t, strings.Replace(gymV1, "Runs", "Laps", 1), second, "")
	if d := uiOf(t, r.h, r.id).Drafts["gym"]; d.Chat != second || !strings.Contains(string(d.Spec), "Laps") {
		t.Fatalf("draft %+v", d)
	}
}

func TestOldChatDraftsAreListedAfterThirtyDays(t *testing.T) {
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, _, err := s.CreateAgent(store.Owner, "A")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartChatDraft(store.Owner, a.ID, "gym", "t1", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.StartDraft(store.Owner, a.ID, "habits"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if got, _ := s.StaleChatDrafts(now.Add(time.Hour).Add(-store.DraftKept).UnixMilli()); len(got) != 0 {
		t.Fatalf("too early: %v", got)
	}
	if got, err := s.StaleChatDrafts(now.Add(store.DraftKept + time.Hour).Add(-store.DraftKept).UnixMilli()); err != nil || len(got) != 1 || got[0][1] != "gym" {
		t.Fatalf("a tab edit's draft stays, a conversation's goes: %v %v", got, err)
	}
}

// A preview can wait for weeks: a routine's newer numbers stay when it is added.
func TestChatDraftKeepsNewerNumbers(t *testing.T) {
	r := newChatRig(t)
	task := r.ask(t, true)
	r.put(t, gymV1, "", "")
	r.data(t, "gym", `{"runs":3}`)
	other := r.ask(t, false)
	time.Sleep(2 * time.Millisecond)
	put := func(v string) {
		t.Helper()
		acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: other, Name: "gym", Data: json.RawMessage(v)}), true)
	}
	put(`{"laps":1}`) // does not fit the preview: its own number stays
	if d := uiOf(t, r.h, r.id).Drafts["gym"].Data["gym"]; d == nil || string(d.Value) != `{"runs":3}` {
		t.Fatalf("the preview's number: %+v", d)
	}
	put(`{"runs":9}`)
	if d := uiOf(t, r.h, r.id).Drafts["gym"]; d.Data["gym"] != nil || d.Chat != task {
		t.Fatalf("the preview shows an old number: %+v", d)
	}
	if s := r.act("gym", "save"); s != http.StatusNoContent {
		t.Fatalf("add: %d", s)
	}
	if v := string(uiOf(t, r.h, r.id).Data["gym"].Value); v != `{"runs":9}` {
		t.Fatalf("adding brought an old number back: %s", v)
	}
}

func TestLiveWriteDropsTheOlderPreview(t *testing.T) {
	r := newChatRig(t)
	r.ask(t, true)
	r.put(t, habitsV2, "", "")
	other := r.ask(t, false)
	r.put(t, strings.Replace(habitsV2, "20 pages", "40 pages", 1), other, "")
	if u := uiOf(t, r.h, r.id); len(u.Drafts) != 0 || !strings.Contains(specOf(u, "habits"), "40 pages") {
		t.Fatalf("drafts %v", u.Drafts)
	}
}

// say is another task's data.put, as a routine's.
func (r chatRig) say(t *testing.T, task, value string) {
	t.Helper()
	time.Sleep(3 * time.Millisecond)
	acked(t, agentWrites(t, r.conn, protocol.AgentMessage{Type: "data.put", Task: task, Name: "gym", Data: json.RawMessage(value)}), true)
	time.Sleep(3 * time.Millisecond)
}

func (r chatRig) live(t *testing.T) string {
	t.Helper()
	return string(uiOf(t, r.h, r.id).Data["gym"].Value)
}

const gymDay = `{"version":1,"id":"gym-day","title":"Day","icon":"star","blocks":[{"type":"stat","label":"Runs","value":{"$data":"gym.runs"}}]}`

// A linked screen's draft holds the bundle too; adding must not bring its old numbers back either.
func TestChatDraftLinkedScreenKeepsNewerNumbers(t *testing.T) {
	r := newChatRig(t)
	r.ask(t, true)
	r.put(t, gymDay, "", "hidden")
	r.put(t, strings.Replace(gymV1, `"label":"Runs"`, `"label":"Runs","link":{"to":"gym-day"}`, 1), "", "")
	r.data(t, "gym", `{"runs":3}`)
	r.say(t, r.ask(t, false), `{"runs":9}`)
	if s := r.act("gym", "save"); s != http.StatusNoContent || r.live(t) != `{"runs":9}` {
		t.Fatalf("add: %d, live %s", s, r.live(t))
	}
}

// Touching only the design after a newer number does not make the draft's old number the newer one.
func TestChatDraftDesignChangeKeepsNewerNumbers(t *testing.T) {
	r := newChatRig(t)
	task := r.ask(t, true)
	r.put(t, gymV1, "", "")
	r.data(t, "gym", `{"runs":3}`)
	r.say(t, r.ask(t, false), `{"runs":9}`)
	r.put(t, strings.Replace(gymV1, "Gym", "Gym 2", 1), task, "")
	if s := r.act("gym", "save"); s != http.StatusNoContent || r.live(t) != `{"runs":9}` {
		t.Fatalf("add: %d, live %s", s, r.live(t))
	}
}

// Another conversation reads the saved numbers, not a preview's, since what it writes goes live.
func TestChatDraftNumbersStayInTheirConversation(t *testing.T) {
	r := newChatRig(t)
	first := r.ask(t, true)
	r.data(t, "gym", `{"runs":1}`)
	r.put(t, gymV1, first, "")
	r.say(t, first, `{"runs":3}`)
	second := r.ask(t, true)
	agentSays(t, r.conn, protocol.AgentMessage{Type: "ui.list", Task: second})
	m := readServer(t, r.conn)
	for m.Type != "ui.state" {
		m = readServer(t, r.conn)
	}
	var st struct {
		Data map[string]struct{ Value json.RawMessage }
	}
	json.Unmarshal(m.UI, &st)
	if got := string(st.Data["gym"].Value); got != `{"runs":1}` {
		t.Fatalf("the second conversation lists %s", got)
	}
}

// A bundle from before the preview, or one anyone else wrote since, stays when the preview goes.
func TestDroppedChatDraftLeavesOthersBundles(t *testing.T) {
	r := newChatRig(t)
	r.data(t, "gym", `{"runs":1}`)
	r.put(t, gymV1, r.ask(t, true), "")
	r.say(t, r.ask(t, false), `{"runs":9}`)
	if s := r.act("gym", "discard"); s != http.StatusNoContent || r.live(t) != `{"runs":9}` {
		t.Fatalf("discard: %d, live %q", s, r.live(t))
	}
}

// The person saved a newer screen themselves: the older preview is gone, not waiting to replace it.
func TestOwnersSaveDropsTheOlderPreview(t *testing.T) {
	r := newChatRig(t)
	r.put(t, habitsV2, r.ask(t, true), "")
	if s := r.h.API("POST", "/api/agents/"+r.id+"/ui/screens", json.RawMessage(strings.Replace(habitsV2, "20 pages", "99 pages", 1)), nil); s != http.StatusOK {
		t.Fatalf("put: %d", s)
	}
	if s := r.act("habits", "save"); s != http.StatusNotFound || !strings.Contains(specOf(uiOf(t, r.h, r.id), "habits"), "99 pages") {
		t.Fatalf("the older preview could still be saved: %d", s)
	}
}

// What a preview cannot do is said, not dropped in silence.
func TestChatDraftSaysWhatItIgnored(t *testing.T) {
	r := newChatRig(t)
	task := r.ask(t, true)
	if m := r.put(t, habitsV2, task, "off"); !strings.Contains(m.Reason, "place was not used") {
		t.Fatalf("place: %q", m.Reason)
	}
}

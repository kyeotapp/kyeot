package server

import (
	"bytes"
	"cmp"
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// A tab edit that asked for a draft (ui.chatDraft) keeps what its agent writes out of the saved screen until the person saves.
// While the screen's chat is open, the agent's put of that screen and of the bundles it reads land in the draft;
// everyone else (the tab itself, other devices, other agents) keeps reading the saved values. The methods expect h.mu.

// draftFenceFor is how long writes from an edit the person stopped are refused, so a late write does not land live.
const draftFenceFor = 15 * time.Second

type draftFence struct {
	screen  string
	task    string
	bundles map[string]bool // read by the saved or draft design, or held in the draft, at the stop
	until   time.Time
}

// DraftView is a draft as the owner's app gets it in ui.drafts: the spec expanded like screens, and bundles by name (null when removed).
type DraftView struct {
	Spec      json.RawMessage           `json:"spec,omitempty"`
	Data      map[string]*store.DataRow `json:"data"`
	Chat      string                    `json:"chat,omitempty"`   // the conversation it was made in (tasks.draft)
	Hidden    bool                      `json:"hidden,omitempty"` // a new screen reached only by a link of another
	UpdatedAt int64                     `json:"updatedAt"`
}

func removedValue(v json.RawMessage) bool { return v == nil || string(v) == "null" }

// openDraft is the screen's draft while a turn that asked for it is at work: the chat is running, not ended and not waiting
// on an approval. Only then does an agent write belong to the edit. A message from the agent does not end the turn.
func (h *hub) openDraft(ownerID, agentID, screenID string) (store.Draft, bool) {
	d, ok, err := h.store.DraftOf(agentID, screenID)
	if err != nil || !ok || !d.Want {
		return store.Draft{}, false
	}
	id := d.Chat
	if id == "" {
		id = h.store.ScreenTaskOf(ownerID, agentID, screenID)
	} else if !h.store.TaskDrafts(id) {
		return store.Draft{}, false
	}
	if id == "" {
		return store.Draft{}, false
	}
	t, err := h.store.Task(id)
	if err != nil || t.State != protocol.TaskRunning {
		return store.Draft{}, false
	}
	return d, true
}

// sensorWrite is a bundle the agent's own sensor writes (sensor.* feature): it never goes to a draft. By name, so a tool write to it is live too.
func (h *hub) sensorWrite(agentID, name string) bool {
	f, ok := sensorFeature[name]
	if !ok {
		return false
	}
	ag, err := h.store.Agent(agentID)
	return err == nil && slices.Contains(ag.Features, f)
}

// draftReads is every bundle the edit is about: those the saved and the draft screen read, and those already in the draft.
func (h *hub) draftReads(agentID string, d store.Draft) map[string]bool {
	parts, _ := h.parts(agentID)
	out := map[string]bool{}
	if screens, err := h.store.Screens(agentID); err == nil {
		if i := slices.IndexFunc(screens, func(r store.ScreenRow) bool { return r.ID == d.ScreenID }); i >= 0 {
			maps.Copy(out, uicatalog.BundlesRead(uicatalog.ExpandStored(screens[i].Spec, parts)))
		}
	}
	if d.Spec != nil {
		maps.Copy(out, uicatalog.BundlesRead(uicatalog.ExpandStored(d.Spec, parts)))
	}
	for name := range d.Data {
		out[name] = true
	}
	return out
}

// draftFor is the screen's open draft when a write from task belongs to its edit. A write naming another task than the
// screen's chat (a routine run) is not part of the edit: ok is false and skipped is true, with the draft it passed by, so it
// goes live with a note. A write without a task cannot be told apart from the edit's own (the Hermes bridge tags none), so it
// still goes to the draft.
func (h *hub) draftFor(ownerID, agentID, screenID, task string) (d store.Draft, ok, skipped bool) {
	d, ok = h.openDraft(ownerID, agentID, screenID)
	if ok && d.Chat != "" { // a conversation's draft takes only what is known to come from it
		ok = h.writeTask(agentID, task) == d.Chat
		return d, ok, false // another writer goes live and need not hear of it
	}
	if !ok || task == "" || task == h.store.ScreenTaskOf(ownerID, agentID, screenID) {
		return d, ok, false
	}
	return d, false, true
}

// draftForData is the open draft a bundle write from task belongs to: the first whose screen reads the bundle and whose edit
// the write is part of. passed is an open draft reading the bundle that the write is not part of.
func (h *hub) draftForData(ownerID, agentID, task, name string) (d store.Draft, ok bool, passed *store.Draft) {
	drafts, err := h.store.Drafts(agentID)
	if err != nil {
		return store.Draft{}, false, nil
	}
	for _, d := range drafts {
		open, ok, skipped := h.draftFor(ownerID, agentID, d.ScreenID, task)
		if !ok && !skipped || !h.draftReads(agentID, open)[name] {
			continue
		}
		if ok {
			return open, true, nil
		}
		if passed == nil {
			passed = &open
		}
	}
	return store.Draft{}, false, passed
}

// fenced refuses a late write of a stopped edit for draftFenceFor: the stopped screen, or a bundle its saved or draft design
// reads. A write naming another task is not refused. Sensor writes never reach here.
func (h *hub) fenced(agentID, task, screenID, bundle string) error {
	if len(h.fences[agentID]) == 0 {
		return nil
	}
	now := time.Now()
	h.fences[agentID] = slices.DeleteFunc(h.fences[agentID], func(f draftFence) bool { return now.After(f.until) })
	for _, f := range h.fences[agentID] {
		if (task == "" || f.task == task) && ((screenID != "" && f.screen == screenID) || (bundle != "" && f.bundles[bundle])) {
			return rejectTo(guideReplies, http.StatusConflict, fencedReason(f, task, now))
		}
	}
	return nil
}

// agentPutScreen is an agent's ui.put: into the draft while the screen's edit is open and the put is part of it, otherwise saved.
func (h *hub) agentPutScreen(ownerID, agentID, task string, raw []byte, place, replace string) (string, string, error) {
	var head struct {
		ID string `json:"id"`
	}
	json.Unmarshal(raw, &head)
	if err := h.fenced(agentID, task, head.ID, ""); err != nil {
		return head.ID, "", err
	}
	d, ok, skipped := h.draftFor(ownerID, agentID, head.ID, task)
	if chat := h.draftChat(agentID, task); chat != "" && (!ok || d.Chat != "") {
		if skipped {
			return head.ID, "", reject(http.StatusConflict, "the person is editing the screen "+head.ID+" in another chat. Ask them to finish that edit first")
		}
		return h.chatPutScreen(ownerID, agentID, chat, head.ID, raw, place, replace)
	}
	if ok {
		if err := checkReplaceCombo(place, replace); err != nil {
			return head.ID, "", err
		}
		note, err := h.draftPutScreen(ownerID, agentID, d, raw, place)
		if err != nil {
			return head.ID, "", err
		}
		return head.ID, joinNotes([]string{draftNote(d.ScreenID), note}), nil
	}
	id, note, err := h.putScreen(ownerID, agentID, raw, place, replace)
	if err == nil && skipped {
		note = joinNotes([]string{liveNote(d.ScreenID, "", d.Spec != nil), note})
	}
	if err == nil {
		err = h.dropOldPreview(agentID, head.ID)
	}
	return id, note, err
}

// dropOldPreview drops a conversation's preview of a screen that was just saved another way: adding it would bring the older one back.
func (h *hub) dropOldPreview(agentID, screenID string) error {
	if old, ok, err := h.store.DraftOf(agentID, screenID); err != nil || !ok || old.Chat == "" {
		return err
	}
	return h.store.DropDraft(agentID, screenID)
}

// chatPutScreen keeps a screen written in a conversation as its draft. The spec is checked before the draft is opened.
func (h *hub) chatPutScreen(ownerID, agentID, chat, id string, raw []byte, place, replace string) (string, string, error) {
	if place != "" && !slices.Contains(protocol.Places, any(place)) {
		return id, "", rejectTo(guidePlace, http.StatusBadRequest, "place 는 tab, off, hidden 중 하나")
	}
	if err := checkReplaceCombo(place, replace); err != nil {
		return id, "", err
	}
	parts, err := h.parts(agentID)
	if err != nil {
		return id, "", err
	}
	if _, _, err := uicatalog.Expand(raw, parts); err != nil {
		return id, "", rejectSpec(http.StatusBadRequest, err)
	}
	d, err := h.startChatDraft(ownerID, agentID, id, chat, place)
	if err != nil {
		return id, "", err
	}
	note, err := h.draftPutScreen(ownerID, agentID, d, raw, "")
	if err != nil {
		return id, "", err
	}
	if err := h.shareDraftData(agentID, id); err != nil {
		return id, "", err
	}
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return id, "", err
	}
	saved, ignored := hasScreen(screens, id), ""
	if replace != "" {
		ignored = "replace was not done: a preview takes no tab away, so tell the person which tab you would drop"
	} else if saved && place != "" {
		ignored = "place was not used: the screen stays where it is"
	}
	h.hint(guideCheckScreen) // the preview note; a warning about a component or the data outranks it
	return id, joinNotes([]string{chatDraftNote(id, saved), ignored, note}), nil
}

func (h *hub) draftPutScreen(ownerID, agentID string, d store.Draft, raw []byte, place string) (string, error) {
	if place != "" && !slices.Contains(protocol.Places, any(place)) {
		return "", rejectTo(guidePlace, http.StatusBadRequest, "place 는 tab, off, hidden 중 하나")
	}
	parts, err := h.parts(agentID)
	if err != nil {
		return "", err
	}
	exp, _, err := uicatalog.Expand(raw, parts)
	if err != nil {
		return "", rejectSpec(http.StatusBadRequest, err)
	}
	prev := []byte(d.Spec)
	if prev == nil {
		saved, err := h.store.Screens(agentID)
		if err != nil {
			return "", err
		}
		prev = savedSpec(saved, d.ScreenID)
	}
	exp = uicatalog.ExpandCosts(exp, parts) // the notes number blocks as the agent reads them
	raw, iconNote := uicatalog.FitIcon(uicatalog.FoldCosts(uicatalog.KeepTemplate(raw, prev)))
	var spec bytes.Buffer
	if err := json.Compact(&spec, raw); err != nil {
		return "", reject(http.StatusBadRequest, "invalid json")
	}
	if err := h.store.SetDraftSpec(agentID, d.ScreenID, spec.Bytes()); err != nil {
		return "", err
	}
	d.Spec = spec.Bytes()
	notes := append([]string{iconNote}, uicatalog.Warnings(exp)...)
	if c := uicatalog.WarnedComponent(exp); c != "" {
		h.hint(uicatalog.ComponentTopic(c))
	}
	if place != "" {
		notes = append(notes, "place is kept as it is while the person edits this screen")
	}
	screens := h.draftScreens(agentID, d)
	data, _ := h.draftData(agentID, d)
	for _, name := range slices.Sorted(maps.Keys(data)) {
		n, _ := splitWarnings(screens.DataWarnings(name, data[name].Value))
		n = slices.DeleteFunc(n, func(s string) bool { return !strings.HasPrefix(s, d.ScreenID+" 탭: ") })
		h.hintIf(guideData, n...)
		notes = append(notes, n...)
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return strings.Join(slices.DeleteFunc(notes, func(s string) bool { return s == "" }), " / "), nil
}

// draftScreens is the agent's screens, parts expanded, with the edited one as the draft has it.
func (h *hub) draftScreens(agentID string, d store.Draft) uicatalog.Screens {
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return nil
	}
	parts, _ := h.parts(agentID)
	specs := make([]json.RawMessage, len(screens))
	if d.Spec != nil && !hasScreen(screens, d.ScreenID) {
		specs = append(specs, uicatalog.ExpandStored(d.Spec, parts))
	}
	for i, s := range screens {
		if s.ID == d.ScreenID && d.Spec != nil {
			s.Spec = d.Spec
		}
		specs[i] = uicatalog.ExpandStored(s.Spec, parts)
	}
	return uicatalog.ParseScreens(specs)
}

// draftData is the saved bundles with the draft's on top, as the agent may see them; a bundle the draft removed is gone.
func (h *hub) draftData(agentID string, d store.Draft) (map[string]store.DataRow, error) {
	data, err := h.store.DataForAgent(agentID)
	if err != nil {
		return nil, err
	}
	for name, v := range d.Data {
		if removedValue(v) {
			delete(data, name)
		} else {
			data[name] = store.DataRow{Value: v, UpdatedAt: d.UpdatedAt}
		}
	}
	return data, nil
}

// agentPutData is an agent's data.put: into the open draft whose screen reads the bundle and whose edit the put is part of, otherwise saved.
func (h *hub) agentPutData(ownerID, agentID, task, name string, raw json.RawMessage) (string, error) {
	if h.sensorWrite(agentID, name) {
		return h.putData(ownerID, agentID, name, raw)
	}
	if err := h.fenced(agentID, task, "", name); err != nil {
		return "", err
	}
	d, ok, passed := h.draftForData(ownerID, agentID, task, name)
	if !ok {
		before, err := h.store.DataRaw(agentID)
		if err != nil {
			return "", err
		}
		chat := h.draftChat(agentID, task)
		if _, had := before[name]; had && h.store.DataBorn(agentID, name) != chat {
			chat = ""
		}
		note, err := h.putData(ownerID, agentID, name, raw)
		if err != nil {
			return "", err
		}
		if err := h.store.SetDataBorn(agentID, name, chat); err != nil {
			return "", err
		}
		named := h.bundleNameNote(agentID, name)
		h.hintIf(guideData, named)
		return joinNotes([]string{passedNote(passed, name), note, named}), nil
	}
	switch {
	case name == "deck":
		return "", reject(http.StatusBadRequest, "deck 은 덱 값 이름이라 묶음 이름으로 쓸 수 없다")
	case !uicatalog.ValidBundleName(name):
		return "", reject(http.StatusBadRequest, "묶음 이름은 소문자, 숫자, - 로 32자 이하")
	}
	var value bytes.Buffer
	if err := json.Compact(&value, raw); err != nil {
		return "", reject(http.StatusBadRequest, "invalid json")
	}
	if value.Len() > uicatalog.MaxDataBytes() {
		return "", reject(http.StatusBadRequest, "묶음은 "+strconv.Itoa(uicatalog.MaxDataBytes())+"바이트까지")
	}
	have, err := h.draftData(agentID, d)
	if err != nil {
		return "", err
	}
	if _, ok := have[name]; !ok && len(have) >= uicatalog.MaxDataBundles() {
		return "", reject(http.StatusBadRequest, "묶음은 "+strconv.Itoa(uicatalog.MaxDataBundles())+"개까지")
	}
	marks, err := h.store.Marks(agentID)
	if err != nil {
		return "", err
	}
	saved, err := h.store.DataRaw(agentID)
	if err != nil {
		return "", err
	}
	stored := d.Data[name]
	if removedValue(stored) {
		stored = saved[name].Value
	}
	own, ownNote, err := h.agentsOwn(agentID, name, stored, value.Bytes())
	if err != nil {
		return "", err
	}
	next, kept, err := keepMoved(own, marks[name], d.Data[name], saved[name].Value)
	if err != nil {
		return "", err
	}
	if err := h.setDraftData(agentID, d, name, next); err != nil {
		return "", err
	}
	notes, _ := splitWarnings(h.draftScreens(agentID, d).DataWarnings(name, next))
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	told := slices.Concat(kept, []string{overruledNote(store.ApplyMarks(have[name].Value, marks[name]), own, marks[name]), ownNote}, notes)
	h.hintIf(guideData, told...)
	return joinNotes(slices.Concat([]string{h.dataDraftNote(d)}, told)), nil
}

// agentRemoveData is an agent's data.remove, recorded in the open draft like a put.
func (h *hub) agentRemoveData(ownerID, agentID, task, name string) (string, error) {
	if h.sensorWrite(agentID, name) {
		return "", h.removeData(ownerID, agentID, name)
	}
	if err := h.fenced(agentID, task, "", name); err != nil {
		return "", err
	}
	d, ok, passed := h.draftForData(ownerID, agentID, task, name)
	if !ok {
		return passedNote(passed, name), h.removeData(ownerID, agentID, name)
	}
	have, err := h.draftData(agentID, d)
	if err != nil {
		return "", err
	}
	if _, ok := have[name]; !ok {
		return "", reject(http.StatusNotFound, "없는 묶음 "+name)
	}
	if err := h.setDraftData(agentID, d, name, nil); err != nil {
		return "", err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return h.dataDraftNote(d), nil
}

func (h *hub) dataDraftNote(d store.Draft) string {
	if d.Chat != "" {
		return "kept with the preview of the screen " + d.ScreenID + ": live once the person adds or saves it"
	}
	return draftNote(d.ScreenID)
}

// agentRemoveScreen refuses to remove a screen the person is editing; the person removes it from the tab menu.
func (h *hub) agentRemoveScreen(ownerID, agentID, task, screenID string) error {
	if err := h.fenced(agentID, task, screenID, ""); err != nil {
		return err
	}
	if slices.Contains(h.store.Locked(agentID), screenID) {
		return reject(http.StatusConflict, "the person locked the screen "+screenID+" against removal. Trying again does not help; only they can unlock it in the app")
	}
	if screens, err := h.store.Screens(agentID); err != nil {
		return err
	} else if d, ok, _ := h.store.DraftOf(agentID, screenID); ok && d.Chat != "" && !hasScreen(screens, screenID) { // its own preview, never added
		if err := h.dropChatDraft(agentID, d); err != nil {
			return err
		}
		h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
		return nil
	}
	if _, ok := h.openDraft(ownerID, agentID, screenID); ok {
		return reject(http.StatusConflict, "the person is editing the screen "+screenID+"; it cannot be removed now. Try again after they save or discard the edit")
	}
	return h.removeScreen(ownerID, agentID, screenID)
}

// withOpenDrafts shows an agent its open drafts in ui.list, so it edits on top of what it already changed.
// A list from another task gets the saved values: its writes go live, so a draft it read would go live with them.
func (h *hub) withOpenDrafts(ownerID, agentID, task string, state *uiState) {
	drafts, err := h.store.Drafts(agentID)
	if err != nil {
		return
	}
	users, _ := h.store.UserRows(agentID)
	marks, _ := h.store.Marks(agentID) // drafts show the owner's marks too, so the agent writes on top of them
	chat, saved := h.draftChat(agentID, task), maps.Clone(state.Data)
	for _, d := range drafts {
		if d.Chat != "" { // any conversation that drafts may go on with what another left waiting
			if chat == "" {
				continue
			}
			h.freshen(agentID, &d)
			if d.Chat != chat { // its bundle writes go live until it puts the screen: it must not write over saved values with unsaved ones
				maps.DeleteFunc(d.Data, func(name string, _ json.RawMessage) bool { _, ok := saved[name]; return ok })
			}
		} else if _, ok, _ := h.draftFor(ownerID, agentID, d.ScreenID, task); !ok {
			continue
		}
		if d.Spec != nil && !hasScreen(state.Screens, d.ScreenID) {
			state.Screens = append(slices.Clone(state.Screens), store.ScreenRow{ID: d.ScreenID, Spec: d.Spec, UpdatedAt: d.UpdatedAt})
		}
		if i := slices.IndexFunc(state.Screens, func(r store.ScreenRow) bool { return r.ID == d.ScreenID }); i >= 0 && d.Spec != nil {
			state.Screens = slices.Clone(state.Screens)
			state.Screens[i].Spec = d.Spec
		}
		for name, v := range d.Data {
			if removedValue(v) {
				delete(state.Data, name)
			} else {
				state.Data[name] = store.DataRow{Value: store.ApplyUserRows(store.ApplyMarks(v, marks[name]), store.ForAgent(users[name])), UpdatedAt: d.At[name]}
			}
		}
	}
}

// draftViews is the owner's drafts for the app, specs expanded.
func (h *hub) draftViews(agentID string) (map[string]DraftView, error) {
	drafts, err := h.store.Drafts(agentID)
	if err != nil || len(drafts) == 0 {
		return nil, err
	}
	parts, err := h.parts(agentID)
	if err != nil {
		return nil, err
	}
	marks, err := h.store.Marks(agentID)
	if err != nil {
		return nil, err
	}
	users, err := h.store.UserRows(agentID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]DraftView, len(drafts))
	for _, d := range drafts {
		h.freshen(agentID, &d)
		v := DraftView{Data: map[string]*store.DataRow{}, UpdatedAt: d.UpdatedAt, Chat: d.Chat, Hidden: d.Place == "hidden"}
		if d.Spec != nil {
			v.Spec = uicatalog.ExpandStored(d.Spec, parts)
		}
		for name, raw := range d.Data {
			if removedValue(raw) {
				v.Data[name] = nil
			} else {
				v.Data[name] = &store.DataRow{Value: store.ApplyUserRows(store.ApplyMarks(raw, marks[name]), users[name]), UpdatedAt: d.At[name]}
			}
		}
		out[d.ScreenID] = v
	}
	return out, nil
}

// stopDraft cancels the screen's open chat and fences off its late writes, with or without a draft.
func (h *hub) stopDraft(ownerID, agentID, screenID string) error {
	id := h.store.ScreenTaskOf(ownerID, agentID, screenID)
	if id == "" {
		return nil
	}
	t, err := h.store.Task(id)
	if err != nil || protocol.TaskFinished(t.State) {
		return nil // nothing running to stop, so nothing late to fence
	}
	d, ok, _ := h.store.DraftOf(agentID, screenID)
	if !ok {
		d = store.Draft{ScreenID: screenID}
	}
	h.fences[agentID] = append(h.fences[agentID], draftFence{screen: screenID, task: id, bundles: h.draftReads(agentID, d), until: time.Now().Add(draftFenceFor)})
	return h.cancelTask(ownerID, agentID, id)
}

// screenWorks is whether the screen's chat task is open on the server.
func (h *hub) screenWorks(ownerID, agentID, screenID string) bool {
	id := h.store.ScreenTaskOf(ownerID, agentID, screenID)
	if id == "" {
		return false
	}
	t, err := h.store.Task(id)
	return err == nil && !protocol.TaskFinished(t.State)
}

// SaveDraft applies the screen's draft and drops it. With stop, the chat is cancelled first.
// What the person saves wins: a bundle another writer changed since the edit began is replaced by the draft's.
func (h *hub) SaveDraft(ownerID, agentID, screenID string, stop bool) error {
	return h.ownedUI(ownerID, agentID, func() error {
		d, ok, err := h.store.DraftOf(agentID, screenID)
		if err != nil {
			return err
		}
		if ok && d.Chat != "" {
			return h.saveChatDraft(ownerID, agentID, d)
		}
		if stop || h.screenWorks(ownerID, agentID, screenID) { // the app may not know yet that the turn runs again
			if err := h.stopDraft(ownerID, agentID, screenID); err != nil {
				return err
			}
		}
		if !ok {
			return reject(http.StatusNotFound, "no draft for "+screenID)
		}
		screens, err := h.store.Screens(agentID)
		if err != nil {
			return err
		}
		if !hasScreen(screens, screenID) {
			h.store.DropDraft(agentID, screenID)
			return reject(http.StatusNotFound, "없는 화면 "+screenID)
		}
		if err := h.applyDraft(agentID, d, screens); err != nil {
			return err
		}
		return h.draftsSaved(ownerID, agentID)
	})
}

// saveChatDraft adds or updates the screen a conversation made, with the new screens it links to. The conversation goes on.
func (h *hub) saveChatDraft(ownerID, agentID string, d store.Draft) error {
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return err
	}
	h.freshen(agentID, &d)
	if d.Spec == nil {
		return reject(http.StatusNotFound, "no draft for "+d.ScreenID)
	}
	all := h.newWith(agentID, d, screens)
	have, err := h.store.DataRaw(agentID)
	if err != nil {
		return err
	}
	parts, err := h.parts(agentID)
	if err != nil {
		return err
	}
	fresh := 0
	for i, x := range all { // everything that can refuse comes first, so a linked screen is not saved alone
		h.freshen(agentID, &x)
		all[i] = x
		if _, _, err := uicatalog.Expand(x.Spec, parts); err != nil {
			return reject(http.StatusConflict, "draft.stale: the draft no longer expands: "+err.Error())
		}
		for name, v := range x.Data {
			if !removedValue(v) {
				have[name] = store.DataRow{}
			}
		}
		if !hasScreen(screens, x.ScreenID) {
			fresh++
		}
	}
	if len(screens)+fresh > uicatalog.MaxScreens() {
		return reject(http.StatusBadRequest, "화면은 "+strconv.Itoa(uicatalog.MaxScreens())+"개까지")
	}
	if len(have) > uicatalog.MaxDataBundles() {
		return reject(http.StatusBadRequest, "묶음은 "+strconv.Itoa(uicatalog.MaxDataBundles())+"개까지")
	}
	for _, x := range all {
		if err := h.applyDraft(agentID, x, screens); err != nil {
			return err
		}
		if !hasScreen(screens, x.ScreenID) {
			place := cmp.Or(x.Place, "off")
			if x.ScreenID == d.ScreenID {
				place = "tab"
			}
			if _, err := h.placeScreen(agentID, x.ScreenID, place, "", false); err != nil {
				return err
			}
		}
	}
	if err := h.draftsSaved(ownerID, agentID); err != nil {
		return err
	}
	how := "changed"
	if !hasScreen(screens, d.ScreenID) {
		how = "made"
	}
	s := turnScreen{ID: d.ScreenID, How: how, Draft: "saved"}
	json.Unmarshal(d.Spec, &s)
	if err := h.record(ownerID, d.Chat, "server", protocol.EventScreen, s); err != nil {
		log.Printf("task %s saved screen %s: %v", d.Chat, d.ScreenID, err)
	}
	return nil
}

func (h *hub) draftsSaved(ownerID, agentID string) error {
	h.recheckData(agentID)
	if err := h.seeRows(ownerID, agentID); err != nil {
		return err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// applyDraft checks one draft against what is saved now and saves it.
func (h *hub) applyDraft(agentID string, d store.Draft, screens []store.ScreenRow) error {
	parts, err := h.parts(agentID)
	if err != nil {
		return err
	}
	if d.Spec != nil {
		if _, _, err := uicatalog.Expand(d.Spec, parts); err != nil {
			return reject(http.StatusConflict, "draft.stale: the draft no longer expands: "+err.Error())
		}
	}
	after, err := h.draftData(agentID, d)
	if err != nil {
		return err
	}
	if len(after) > uicatalog.MaxDataBundles() {
		return reject(http.StatusBadRequest, "묶음은 "+strconv.Itoa(uicatalog.MaxDataBundles())+"개까지")
	}
	spec := d.Spec
	if bytes.Equal(spec, savedSpec(screens, d.ScreenID)) {
		spec = nil
	}
	marks, err := h.store.Marks(agentID)
	if err != nil {
		return err
	}
	saved, err := h.store.DataRaw(agentID)
	if err != nil {
		return err
	}
	for name, v := range d.Data { // rows moved since the draft was written
		if !removedValue(v) {
			d.Data[name], _ = store.KeepMoved(saved[name].Value, v, marks[name])
		}
	}
	return h.store.ApplyDraft(agentID, d.ScreenID, spec, d.Data)
}

// DiscardDraft drops the screen's draft. With stop, the chat is cancelled first. With ifEmpty, a draft holding a change stays.
// Without a draft it does nothing.
func (h *hub) DiscardDraft(ownerID, agentID, screenID string, stop, ifEmpty bool) error {
	return h.ownedUI(ownerID, agentID, func() error {
		if d, ok, err := h.store.DraftOf(agentID, screenID); err == nil && ok && d.Chat != "" {
			if ifEmpty && (d.Spec != nil || len(d.Data) > 0) {
				return nil
			}
			if err := h.dropChatDraft(agentID, d); err != nil {
				return err
			}
			h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
			return nil
		}
		if stop || h.screenWorks(ownerID, agentID, screenID) { // the app may not know yet that the turn runs again
			if err := h.stopDraft(ownerID, agentID, screenID); err != nil {
				return err
			}
		}
		if _, ok, err := h.store.DraftOf(agentID, screenID); err != nil || !ok {
			return err
		}
		drop := h.store.DropDraft
		if ifEmpty {
			drop = h.store.DropEmptyDraft
		}
		if err := drop(agentID, screenID); err != nil {
			return err
		}
		h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
		return nil
	})
}

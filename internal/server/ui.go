package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

type uiState struct {
	Screens []store.ScreenRow        `json:"screens"`
	Tabs    []string                 `json:"tabs"`
	Hidden  []string                 `json:"hidden"`
	Locked  []string                 `json:"locked"`
	Data    map[string]store.DataRow `json:"data"`
	Parts   []store.ScreenRow        `json:"parts"`            // raw assembly parts
	Order   []string                 `json:"order"`            // off-tab order
	Pick    map[string][]string      `json:"pickHidden"`       // hidden pick choices by pick slot
	Pinned  []string                 `json:"pinned"`           // off-tab screens drawn first, in pin order
	Home    *store.HomeLayout        `json:"home"`             // the home the person arranged, null when never
	Drafts  map[string]DraftView     `json:"drafts,omitempty"` // unsaved tab edits by screen id (ui.chatDraft), owner only
}

// The lowercase methods below expect the caller to hold h.mu.

// ui holds screens and tab layout. For an agent with neither a spec nor a layout, the first-tab (FirstTabs) template is filled in first.
func (h *hub) ui(agentID string) (uiState, error) {
	_, set, err := h.store.Tabs(agentID)
	if err != nil {
		return uiState{}, err
	}
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return uiState{}, err
	}
	if !set && len(screens) == 0 {
		ids := []string{}
		for _, s := range uicatalog.Starters() {
			if !slices.Contains(uicatalog.FirstTabs(), s.ID) {
				continue
			}
			if _, err := h.store.PutScreen(agentID, s.ID, s.Raw); err != nil {
				return uiState{}, err
			}
			ids = append(ids, s.ID)
		}
		if err := h.store.SetTabs(agentID, ids); err != nil {
			return uiState{}, err
		}
	}
	tabs, _, err := h.store.Tabs(agentID)
	if err != nil {
		return uiState{}, err
	}
	if screens, err = h.store.Screens(agentID); err != nil {
		return uiState{}, err
	}
	data, err := h.store.Data(agentID)
	if err != nil {
		return uiState{}, err
	}
	h.withSensors(agentID, data)
	parts, err := h.store.Parts(agentID)
	if err != nil {
		return uiState{}, err
	}
	order := slices.DeleteFunc(h.store.OffOrder(agentID), func(id string) bool { return !hasScreen(screens, id) })
	pinned := slices.DeleteFunc(h.store.PinnedScreens(agentID), func(id string) bool { return !hasScreen(screens, id) })
	home, err := h.store.Home(agentID)
	if err != nil {
		return uiState{}, err
	}
	return uiState{screens, tabs, h.store.Hidden(agentID), h.store.Locked(agentID), data, parts, order, h.store.PickHidden(agentID), pinned, homeOf(home, screens), nil}, nil
}

// parts maps an agent's assembly parts by id. Stored parts have already been validated.
func (h *hub) parts(agentID string) (map[string]uicatalog.Part, error) {
	rows, err := h.store.Parts(agentID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]uicatalog.Part, len(rows))
	for _, r := range rows {
		if p, err := uicatalog.ValidatePart(r.Spec); err == nil {
			out[r.ID] = p
		}
	}
	return out, nil
}

// expanded is the screen to give the app, with use expanded into assembly parts and costs left as stored.
func (h *hub) expanded(agentID string, screens []store.ScreenRow) ([]store.ScreenRow, error) {
	parts, err := h.parts(agentID)
	if err != nil || len(parts) == 0 {
		return screens, err
	}
	out := slices.Clone(screens)
	for i := range out {
		out[i].Spec = uicatalog.ExpandStored(out[i].Spec, parts)
	}
	return out, nil
}

// partUsers maps each assembly part id to the ids of screens that use it.
func partUsers(screens []store.ScreenRow) map[string][]string {
	out := map[string][]string{}
	for _, s := range screens {
		for _, id := range uicatalog.Uses(s.Spec) {
			out[id] = append(out[id], s.ID)
		}
	}
	return out
}

// savedSpec is the saved spec of screen id, or nil.
func savedSpec(rows []store.ScreenRow, id string) []byte {
	if i := slices.IndexFunc(rows, func(r store.ScreenRow) bool { return r.ID == id }); i >= 0 {
		return rows[i].Spec
	}
	return nil
}

func hasScreen(rows []store.ScreenRow, id string) bool {
	return slices.ContainsFunc(rows, func(r store.ScreenRow) bool { return r.ID == id })
}

// preparedScreen is a spec ready to store, with what to tell the agent about it.
type preparedScreen struct {
	ID     string // also set when the spec was refused, if it could be read
	Spec   []byte
	Notes  []string // a changed icon, then warnings; an empty one says nothing
	Warned string   // the component a warning is about
}

// prepareScreen is the one way from what an agent wrote to what is stored, for a saved screen and a draft alike: check, keep the template mark
// of the spec before it (prev gives that by id, nil for none), fold the cost blocks, fit the icon, compact.
func (h *hub) prepareScreen(agentID string, raw []byte, prev func(id string) ([]byte, error)) (preparedScreen, error) {
	var out preparedScreen
	parts, err := h.parts(agentID)
	if err != nil {
		return out, err
	}
	exp, s, err := uicatalog.Expand(raw, parts)
	out.ID = s.ID
	if err != nil {
		return out, rejectSpec(http.StatusBadRequest, err)
	}
	before, err := prev(s.ID)
	if err != nil {
		return out, err
	}
	raw, iconNote := uicatalog.FitIcon(uicatalog.FoldCosts(uicatalog.KeepTemplate(raw, before)))
	var spec bytes.Buffer
	if err := json.Compact(&spec, raw); err != nil {
		return out, reject(http.StatusBadRequest, "invalid json")
	}
	exp = uicatalog.ExpandCosts(exp, parts) // the notes number blocks as the agent reads them
	out.Spec = spec.Bytes()
	out.Notes = append([]string{iconNote}, uicatalog.Warnings(exp)...)
	out.Warned = uicatalog.WarnedComponent(exp)
	return out, nil
}

// putScreen validates and stacks a new revision. A newly created screen goes at the end of the layout if a tab slot is free.
// putScreen stores the spec and positions it by place. note is not a rejection but something to report (tabs full, placed off-tab).
func (h *hub) putScreen(ownerID, agentID string, raw []byte, place, replace string) (id, note string, err error) {
	if place != "" && !slices.Contains(protocol.Places, any(place)) {
		return "", "", rejectTo(guidePlace, http.StatusBadRequest, "place 는 tab, off, hidden 중 하나")
	}
	if err := checkReplaceCombo(place, replace); err != nil {
		return "", "", err
	}
	var screens []store.ScreenRow
	s, err := h.prepareScreen(agentID, raw, func(id string) ([]byte, error) {
		screens, err = h.store.Screens(agentID)
		return savedSpec(screens, id), err
	})
	if err != nil {
		return s.ID, "", err
	}
	existed := hasScreen(screens, s.ID)
	if !existed && len(screens) >= uicatalog.MaxScreens() {
		return s.ID, "", reject(http.StatusBadRequest, "화면은 "+strconv.Itoa(uicatalog.MaxScreens())+"개까지")
	}
	if err := h.checkReplace(agentID, s.ID, replace); err != nil {
		return s.ID, "", err
	}
	if _, err := h.store.PutScreen(agentID, s.ID, s.Spec); err != nil {
		return s.ID, "", err
	}
	if note, err = h.placeScreen(agentID, s.ID, place, replace, existed); err != nil {
		return s.ID, "", err
	}
	// Saved. Report changed icons and values that will look different in the app along with ok
	dataNotes := h.recheckData(agentID)
	if err := h.seeRows(ownerID, agentID); err != nil {
		return s.ID, "", err
	}
	dataNotes = slices.DeleteFunc(dataNotes, func(n string) bool { return !strings.HasPrefix(n, s.ID+" 탭: ") })
	h.hintIf(guideData, dataNotes...)
	if s.Warned != "" {
		h.hint(uicatalog.ComponentTopic(s.Warned))
	}
	notes := slices.Concat([]string{note}, s.Notes, dataNotes)
	note = strings.Join(slices.DeleteFunc(notes, func(s string) bool { return s == "" }), " / ")
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return s.ID, note, nil
}

func checkReplaceCombo(place, replace string) error {
	if replace != "" && place != "tab" {
		return rejectTo(guidePlace, http.StatusBadRequest, "replace 는 place=tab 과 같이 쓴다")
	}
	return nil
}

// checkReplace refuses, before anything is saved, a replace that would have to swap a tab that isn't there.
func (h *hub) checkReplace(agentID, id, replace string) error {
	if replace == "" {
		return nil
	}
	tabs, _, err := h.store.Tabs(agentID)
	if err != nil {
		return err
	}
	if slices.Contains(tabs, id) || len(tabs) < uicatalog.MaxVisibleTabs() || slices.Contains(tabs, replace) {
		return nil
	}
	return rejectTo(guidePlace, http.StatusBadRequest, "replace 의 "+replace+" 는 지금 탭이 아니다. "+h.tabsNow(agentID))
}

// tabsFull tells the agent what is in the tabs and how to swap one out.
func (h *hub) tabsFull(agentID string) string {
	return "탭이 다 차서 탭 밖에 두었다. " + h.tabsNow(agentID) + ". 하나를 빼고 넣으려면 place=tab&replace=<뺄 id> 로 다시 올린다(뺀 화면은 지우지 않고 탭 밖으로 간다)"
}

// tabsNow lists the current tabs as id(title).
func (h *hub) tabsNow(agentID string) string {
	tabs, _, _ := h.store.Tabs(agentID)
	screens, _ := h.store.Screens(agentID)
	names := make([]string, len(tabs))
	for i, id := range tabs {
		names[i] = id
		var head struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(savedSpec(screens, id), &head) == nil && head.Title != "" && head.Title != id {
			names[i] += "(" + head.Title + ")"
		}
	}
	return "지금 탭: " + strings.Join(names, ", ")
}

// placeScreen puts a screen in one of: tab bar, off-tab, hidden.
// If place is empty, only a new screen goes at the end of the tabs when a slot is free. An existing screen keeps its place (so a rename alone doesn't make it jump).
// With place tab and full tabs, replace (a current tab) moves off the tabs and the screen takes its slot.
func (h *hub) placeScreen(agentID, id, place, replace string, existed bool) (string, error) {
	tabs, _, err := h.store.Tabs(agentID)
	if err != nil {
		return "", err
	}
	inTabs := slices.Contains(tabs, id)
	room := len(tabs) < uicatalog.MaxVisibleTabs()
	without := slices.DeleteFunc(slices.Clone(tabs), func(x string) bool { return x == id })
	full := func() (string, error) {
		h.hint(guidePlace)
		return h.tabsFull(agentID), nil
	}
	switch place {
	case "":
		if existed || inTabs {
			return "", nil
		}
		if !room {
			return full()
		}
		return "", h.store.SetTabs(agentID, append(tabs, id))
	case "tab":
		if err := h.unhide(agentID, id); err != nil || inTabs {
			return "", err
		}
		if !room && replace != "" {
			at := slices.Index(tabs, replace)
			if at < 0 {
				return full()
			}
			next := slices.Clone(tabs)
			next[at] = id
			if err := h.store.SetTabs(agentID, next); err != nil {
				return "", err
			}
			h.hint(guidePlace)
			return replace + " 를 탭 밖으로 옮기고 그 자리에 넣었다. 사용자에게 그대로 알린다", nil
		}
		if !room {
			return full()
		}
		return "", h.store.SetTabs(agentID, append(tabs, id))
	case "off":
		if inTabs {
			if err := h.store.SetTabs(agentID, without); err != nil {
				return "", err
			}
		}
		return "", h.unhide(agentID, id)
	case "hidden":
		if inTabs {
			if err := h.store.SetTabs(agentID, without); err != nil {
				return "", err
			}
		}
		if hidden := h.store.Hidden(agentID); !slices.Contains(hidden, id) {
			return "", h.store.SetHidden(agentID, append(hidden, id))
		}
	}
	return "", nil
}

// agentSetTabs is an agent's ui.layout: reorder or fill free slots, never drop a current tab.
func (h *hub) agentSetTabs(ownerID, agentID string, tabs []string) error {
	now, _, err := h.store.Tabs(agentID)
	if err != nil {
		return err
	}
	if screens, err := h.store.Screens(agentID); err == nil {
		for _, id := range tabs {
			if d, ok, _ := h.store.DraftOf(agentID, id); ok && d.Chat != "" && !hasScreen(screens, id) {
				return reject(http.StatusConflict, "the screen "+id+" is a preview the person has not added yet. They put it on the tab bar themselves; there is nothing to do here")
			}
		}
	}
	var dropped []string
	for _, id := range now {
		if !slices.Contains(tabs, id) {
			dropped = append(dropped, id)
		}
	}
	if len(dropped) > 0 {
		return rejectTo(guidePlace, http.StatusBadRequest, "탭 목록에서 "+strings.Join(dropped, ", ")+" 가 빠진다. 에이전트는 ui.layout 으로 탭을 뺄 수 없다. 순서만 바꾸거나 빈칸에 더하고, 바꿔 넣으려면 ui.put 을 place=tab&replace=<뺄 id> 로 올린다. "+h.tabsNow(agentID))
	}
	return h.setTabs(ownerID, agentID, tabs)
}

func (h *hub) setTabs(ownerID, agentID string, tabs []string) error {
	if len(tabs) > uicatalog.MaxVisibleTabs() {
		return reject(http.StatusBadRequest, "탭은 "+strconv.Itoa(uicatalog.MaxVisibleTabs())+"개까지")
	}
	have, err := h.store.Screens(agentID)
	if err != nil {
		return err
	}
	if err := checkScreenIDs(have, tabs); err != nil {
		return err
	}
	if err := h.store.SetTabs(agentID, tabs); err != nil {
		return err
	}
	if err := h.unhide(agentID, tabs...); err != nil {
		return err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// setHidden replaces the whole list of hidden screens. A screen in the tab bar can't be hidden.
func (h *hub) setHidden(ownerID, agentID string, ids []string) error {
	have, err := h.store.Screens(agentID)
	if err != nil {
		return err
	}
	tabs, _, err := h.store.Tabs(agentID)
	if err != nil {
		return err
	}
	for i, id := range ids {
		if !hasScreen(have, id) {
			return reject(http.StatusBadRequest, "없는 화면 "+id)
		}
		if slices.Contains(ids[:i], id) {
			return reject(http.StatusBadRequest, "같은 화면이 두 번 "+id)
		}
		if slices.Contains(tabs, id) {
			return reject(http.StatusBadRequest, "탭 막대에 있는 화면 "+id)
		}
	}
	if err := h.store.SetHidden(agentID, ids); err != nil {
		return err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// setOffOrder replaces the whole off-tab screen order. An empty list returns to server order.
func (h *hub) setOffOrder(ownerID, agentID string, ids []string) error {
	return h.setScreenList(ownerID, agentID, ids, h.store.SetOffOrder)
}

// setPinned replaces the whole list of pinned screens. The off-tab order stays, so unpinning puts a screen back where it was.
func (h *hub) setPinned(ownerID, agentID string, ids []string) error {
	return h.setScreenList(ownerID, agentID, ids, h.store.SetPinnedScreens)
}

// setLocked replaces the whole list of locked screens. A locked screen can't be deleted by the user or the agent.
func (h *hub) setLocked(ownerID, agentID string, ids []string) error {
	return h.setScreenList(ownerID, agentID, ids, h.store.SetLocked)
}

// screenLists are the per-screen on/off lists a device can turn one screen at a time.
var screenLists = map[string]struct {
	get func(*store.Store, string) []string
	set func(*store.Store, string, []string) error
}{
	"locked": {(*store.Store).Locked, (*store.Store).SetLocked},
	"pinned": {(*store.Store).PinnedScreens, (*store.Store).SetPinnedScreens},
	"hidden": {(*store.Store).Hidden, (*store.Store).SetHidden},
}

// toggleScreen turns one screen on or off in the locked, pinned or hidden list.
// The list is read here under the hub lock, so a device holding an old copy can't drop what another device set.
// Turning on what is on, or off what is off, changes nothing and tells no one.
func (h *hub) toggleScreen(ownerID, agentID, list, id string, on bool) error {
	l, ok := screenLists[list]
	if !ok {
		return reject(http.StatusNotFound, "no list "+list)
	}
	now := l.get(h.store, agentID)
	if slices.Contains(now, id) == on {
		return nil
	}
	next := slices.DeleteFunc(slices.Clone(now), func(x string) bool { return x == id })
	if on {
		have, err := h.store.Screens(agentID)
		if err != nil {
			return err
		}
		if !hasScreen(have, id) {
			return reject(http.StatusBadRequest, "없는 화면 "+id)
		}
		if list == "hidden" {
			tabs, _, err := h.store.Tabs(agentID)
			if err != nil {
				return err
			}
			if slices.Contains(tabs, id) {
				return reject(http.StatusBadRequest, "탭 막대에 있는 화면 "+id)
			}
		}
		next = append(next, id)
	}
	if err := l.set(h.store, agentID, next); err != nil {
		return err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// Limits for one pick slot's hidden list.
const (
	maxPickSlotLen = 200
	maxPickKeys    = 300
	maxPickKeyLen  = 200
)

// Limits for an arranged home, above what the catalog lets one agent have (screens, blocks).
const (
	maxHomeEntries  = 60
	maxHomeCards    = 61 // per screen: every block and the lead value
	maxHomeBlockLen = 400
)

var homeSections = []string{"rooms", "latest"}

// homeOf leaves out screens that are gone.
func homeOf(l *store.HomeLayout, screens []store.ScreenRow) *store.HomeLayout {
	if l == nil {
		return nil
	}
	out := &store.HomeLayout{Entries: []store.HomeEntry{}, Removed: []string{}}
	for _, e := range l.Entries {
		if e.Section != "" || hasScreen(screens, e.Screen) {
			out.Entries = append(out.Entries, e)
		}
	}
	for _, id := range l.Removed {
		if hasScreen(screens, id) {
			out.Removed = append(out.Removed, id)
		}
	}
	return out
}

// homeSize: empty lets the app choose.
func homeSize(s string) bool { return s == "" || s == "half" || s == "wide" }

func checkHome(l *store.HomeLayout) error {
	bad := func(format string, a ...any) error { return reject(http.StatusBadRequest, fmt.Sprintf(format, a...)) }
	if len(l.Entries) > maxHomeEntries || len(l.Removed) > maxHomeEntries {
		return bad("at most %d entries and %d removed screens", maxHomeEntries, maxHomeEntries)
	}
	placed := map[string]bool{}
	for _, e := range l.Entries {
		if (e.Screen == "") == (e.Section == "") {
			return bad("an entry is a screen or a section")
		}
		if e.Section != "" && (!slices.Contains(homeSections, e.Section) || len(e.Cards) > 0) {
			return bad("a section is rooms or latest, without cards")
		}
		if !homeSize(e.Size) {
			return bad("a section's size is half or wide")
		}
		if e.Screen != "" && e.Size != "" {
			return bad("a screen has the size on its cards")
		}
		if e.Screen != "" && (len(e.Cards) == 0 || len(e.Cards) > maxHomeCards) {
			return bad("a screen has 1 to %d cards", maxHomeCards)
		}
		key := e.Section + "/" + e.Screen
		if placed[key] {
			return bad("twice on the home: %s%s", e.Section, e.Screen)
		}
		placed[key] = true
		blocks := map[string]bool{}
		for _, c := range e.Cards {
			switch {
			case len(c.Block) > maxHomeBlockLen:
				return bad("block is at most %d bytes", maxHomeBlockLen)
			case !homeSize(c.Size):
				return bad("size is half or wide")
			case blocks[c.Block]:
				return bad("the same card twice on %s", e.Screen)
			}
			blocks[c.Block] = true
		}
	}
	for _, id := range l.Removed {
		if id == "" || placed["/"+id] {
			return bad("removed lists screens that are not on the home")
		}
	}
	return nil
}

// setHome replaces the whole home. A screen deleted meanwhile on another device is no error: homeOf leaves it out.
func (h *hub) setHome(ownerID, agentID string, l *store.HomeLayout) error {
	if l != nil {
		if err := checkHome(l); err != nil {
			return err
		}
	}
	if err := h.store.SetHome(agentID, l); err != nil {
		return err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// setPickHidden saves the agent's choice keys under the lock held by ownedUI.
// An import only fills a slot that no device has saved yet.
func (h *hub) setPickHidden(ownerID, agentID, slot string, keys []string, importOnly bool) error {
	if slot == "" || len(slot) > maxPickSlotLen {
		return reject(http.StatusBadRequest, "slot must be 1 to 200 bytes")
	}
	if len(keys) > maxPickKeys {
		return reject(http.StatusBadRequest, "too many hidden keys")
	}
	for i, k := range keys {
		if k == "" || len(k) > maxPickKeyLen {
			return reject(http.StatusBadRequest, "a hidden key must be 1 to 200 bytes")
		}
		if slices.Contains(keys[:i], k) {
			return reject(http.StatusBadRequest, "same key twice "+k)
		}
	}
	if importOnly {
		if _, exists := h.store.PickHidden(agentID)[slot]; exists {
			return nil
		}
	}
	if err := h.store.SetPickHidden(agentID, slot, keys); err != nil {
		return err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// setScreenList replaces one whole per-agent screen list and tells the screens.
func (h *hub) setScreenList(ownerID, agentID string, ids []string, save func(agentID string, ids []string) error) error {
	have, err := h.store.Screens(agentID)
	if err != nil {
		return err
	}
	if err := checkScreenIDs(have, ids); err != nil {
		return err
	}
	if err := save(agentID, ids); err != nil {
		return err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// checkScreenIDs rejects ids that are not the agent's screens or appear twice.
func checkScreenIDs(have []store.ScreenRow, ids []string) error {
	for i, id := range ids {
		if !hasScreen(have, id) {
			return reject(http.StatusBadRequest, "없는 화면 "+id)
		}
		if slices.Contains(ids[:i], id) {
			return reject(http.StatusBadRequest, "같은 화면이 두 번 "+id)
		}
	}
	return nil
}

// unhide removes ids from the hidden list. A screen placed in a tab or deleted does not stay hidden.
func (h *hub) unhide(agentID string, ids ...string) error {
	hidden := h.store.Hidden(agentID)
	kept := slices.DeleteFunc(slices.Clone(hidden), func(id string) bool { return slices.Contains(ids, id) })
	if len(kept) == len(hidden) {
		return nil
	}
	return h.store.SetHidden(agentID, kept)
}

func (h *hub) removeScreen(ownerID, agentID, screenID string) error {
	have, err := h.store.Screens(agentID)
	if err != nil {
		return err
	}
	if !hasScreen(have, screenID) {
		return reject(http.StatusNotFound, "없는 화면 "+screenID)
	}
	if slices.Contains(h.store.Locked(agentID), screenID) {
		return reject(http.StatusConflict, "잠긴 화면이라 지울 수 없어요 "+screenID)
	}
	if err := h.store.RemoveScreen(agentID, screenID); err != nil {
		return err
	}
	if err := h.dropScreenChat(ownerID, agentID, screenID); err != nil {
		return err
	}
	if err := h.store.DropDraft(agentID, screenID); err != nil {
		return err
	}
	h.recheckData(agentID)
	tabs, _, err := h.store.Tabs(agentID)
	if err != nil {
		return err
	}
	if err := h.store.SetTabs(agentID, slices.DeleteFunc(tabs, func(id string) bool { return id == screenID })); err != nil {
		return err
	}
	if err := h.unhide(agentID, screenID); err != nil {
		return err
	}
	if order := h.store.OffOrder(agentID); slices.Contains(order, screenID) {
		if err := h.store.SetOffOrder(agentID, slices.DeleteFunc(order, func(id string) bool { return id == screenID })); err != nil {
			return err
		}
	}
	if pinned := h.store.PinnedScreens(agentID); slices.Contains(pinned, screenID) {
		if err := h.store.SetPinnedScreens(agentID, slices.DeleteFunc(pinned, func(id string) bool { return id == screenID })); err != nil {
			return err
		}
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// putData validates a bundle and replaces it whole. deck is blocked because it is where the app computes deck values.
// note marks a place that will be empty in the app: saved, but its shape differs from the spec's slot.
func (h *hub) putData(ownerID, agentID, name string, raw json.RawMessage) (note string, err error) {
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
	have, err := h.store.DataRaw(agentID)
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
	own, ownNote, err := h.agentsOwn(agentID, name, have[name].Value, value.Bytes())
	if err != nil {
		return "", err
	}
	// Notes the server added to ui.list are out by now, so sending them back does not fill the bundle.
	if len(own) > uicatalog.MaxDataBytes() {
		return "", reject(http.StatusBadRequest, "묶음은 "+strconv.Itoa(uicatalog.MaxDataBytes())+"바이트까지")
	}
	next, kept, err := keepMoved(own, marks[name], have[name].Value)
	if err != nil {
		return "", err
	}
	notes, warnings, err := h.dataWarnings(agentID, name, next)
	if err != nil {
		return "", err
	}
	if err := h.store.PutData(agentID, name, next, warnings); err != nil {
		return "", err
	}
	if err := h.seeRows(ownerID, agentID); err != nil {
		return "", err
	}
	before := store.ApplyMarks(have[name].Value, marks[name])
	if err := h.store.SettleMarks(agentID, name, before, next, marks[name]); err != nil {
		return "", err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	note = joinNotes(slices.Concat(kept, []string{overruledNote(before, own, marks[name]), ownNote}, notes))
	h.hintIf(guideData, note)
	return note, nil
}

// overruledNote tells the agent which rows it tried to move back that stay where the user moved them. Empty when none.
// It reads the agent's own value, before keepMoved: a row put back for it is not one it moved.
func overruledNote(before, value json.RawMessage, marks []store.Mark) string {
	rows := store.Overruled(before, value, marks)
	if len(rows) == 0 {
		return ""
	}
	if len(rows) > 5 {
		rows = append(rows[:5], "외 "+strconv.Itoa(len(rows)-5)+"개")
	}
	return "사용자가 옮긴 줄이라 그대로 뒀다: " + strings.Join(rows, ", ") + ". 사용자가 앱에서 옮기거나 되돌린다"
}

// keepMoved puts back rows the user moved since the agent last read them, from each stored copy in turn, and says so in a note for the agent.
// Past the size limit the put is refused, so neither the rows nor the stored bundle is lost.
func keepMoved(value json.RawMessage, marks []store.Mark, stored ...json.RawMessage) (json.RawMessage, []string, error) {
	n := 0
	for _, s := range stored {
		var k int
		value, k = store.KeepMoved(s, value, marks)
		n += k
	}
	if n == 0 {
		return value, nil, nil
	}
	if len(value) > uicatalog.MaxDataBytes() {
		return nil, nil, reject(http.StatusBadRequest, "사용자가 옮긴 줄을 더하면 묶음이 "+strconv.Itoa(uicatalog.MaxDataBytes())+"바이트를 넘는다. ui.list 로 다시 읽고 줄여서 올린다")
	}
	return value, []string{"사용자가 옮긴 줄 " + strconv.Itoa(n) + "개가 빠져 있어 그대로 남겼다. 올리기 직전에 ui.list 로 다시 읽는다"}, nil
}

// dataWarnings checks one bundle against all of the agent's screens. notes go to the agent;
// shown, stored for the app, leaves out list items that only lack their key (the app draws those empty).
func (h *hub) dataWarnings(agentID, name string, value []byte) (notes []string, shown []protocol.DataWarning, err error) {
	screens, err := h.parsedScreens(agentID)
	if err != nil || screens == nil {
		return nil, nil, err
	}
	notes, shown = splitWarnings(screens.DataWarnings(name, value))
	return notes, shown, nil
}

// parsedScreens is the agent's screens, parts expanded, parsed once. nil without error if the specs can't be read.
func (h *hub) parsedScreens(agentID string) (uicatalog.Screens, error) {
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return nil, nil // if the spec can't be read, save without a warning
	}
	if screens, err = h.expanded(agentID, screens); err != nil {
		return nil, err
	}
	specs := make([]json.RawMessage, len(screens))
	for i, s := range screens {
		specs[i] = s.Spec
	}
	return uicatalog.ParseScreens(specs), nil
}

func splitWarnings(ws []uicatalog.DataWarning) (notes []string, shown []protocol.DataWarning) {
	for _, w := range ws {
		notes = append(notes, w.String())
		if d := (protocol.DataWarning{Path: w.Path, Reason: w.Reason}); !w.AgentOnly && !slices.Contains(shown, d) {
			shown = append(shown, d)
		}
	}
	return notes, shown
}

// recheckData recomputes every bundle's stored warnings after the screens change and returns the notes for the agent.
// The change is already saved, so a failure here is logged and does not fail it.
func (h *hub) recheckData(agentID string) []string {
	notes, err := h.recheck(agentID)
	if err != nil {
		log.Printf("recheck data warnings for %s: %v", agentID, err)
	}
	return notes
}

func (h *hub) recheck(agentID string) ([]string, error) {
	rows, err := h.store.DataForAgent(agentID) // the notes quote values back to the agent
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	screens, err := h.parsedScreens(agentID)
	if err != nil {
		return nil, err
	}
	var notes []string
	for _, name := range slices.Sorted(maps.Keys(rows)) {
		n, shown := splitWarnings(screens.DataWarnings(name, rows[name].Value))
		notes = append(notes, n...)
		if !slices.Equal(shown, rows[name].Warnings) {
			if err := h.store.SetDataWarnings(agentID, name, shown); err != nil {
				return notes, err
			}
		}
	}
	return notes, nil
}

func (h *hub) removeData(ownerID, agentID, name string) error {
	have, err := h.store.DataRaw(agentID)
	if err != nil {
		return err
	}
	if _, ok := have[name]; !ok {
		return reject(http.StatusNotFound, "없는 묶음 "+name)
	}
	if err := h.store.RemoveData(agentID, name); err != nil {
		return err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// putPart validates an assembly part and stacks a new revision. Accepted only if the screens that use it still expand with the new revision.
func (h *hub) putPart(ownerID, agentID string, raw []byte) (string, error) {
	p, err := uicatalog.ValidatePart(raw)
	if err != nil {
		return p.ID, rejectSpec(http.StatusBadRequest, err)
	}
	var spec bytes.Buffer
	if err := json.Compact(&spec, raw); err != nil {
		return p.ID, reject(http.StatusBadRequest, "invalid json")
	}
	parts, err := h.parts(agentID)
	if err != nil {
		return p.ID, err
	}
	if _, ok := parts[p.ID]; !ok && len(parts) >= uicatalog.MaxParts() {
		return p.ID, reject(http.StatusBadRequest, "조립 부품은 "+strconv.Itoa(uicatalog.MaxParts())+"개까지")
	}
	parts[p.ID] = p
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return p.ID, err
	}
	for _, sid := range partUsers(screens)[p.ID] {
		i := slices.IndexFunc(screens, func(r store.ScreenRow) bool { return r.ID == sid })
		if _, _, err := uicatalog.Expand(screens[i].Spec, parts); err != nil {
			return p.ID, reject(http.StatusBadRequest, "이 판으로는 화면 "+sid+" 가 안 펼쳐진다: "+err.Error())
		}
	}
	if _, err := h.store.PutPart(agentID, p.ID, spec.Bytes()); err != nil {
		return p.ID, err
	}
	if err := h.seeRows(ownerID, agentID); err != nil {
		return p.ID, err
	}
	h.recheckData(agentID)
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return p.ID, nil
}

// removePart deletes only when no screen uses it.
func (h *hub) removePart(ownerID, agentID, partID string) error {
	parts, err := h.store.Parts(agentID)
	if err != nil {
		return err
	}
	if !hasScreen(parts, partID) {
		return reject(http.StatusNotFound, "없는 조립 부품 "+partID)
	}
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return err
	}
	if users := partUsers(screens)[partID]; len(users) > 0 {
		return reject(http.StatusConflict, "쓰는 화면이 있어 지울 수 없다: "+strings.Join(users, ", ")+". 화면을 먼저 지우거나 use 를 뺀다")
	}
	if err := h.store.RemovePart(agentID, partID); err != nil {
		return err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return nil
}

// agentUI handles ui.* and data.*. ui.list is answered with ui.state, the rest with ui.ack, and a rejection carries its reason.
func (h *hub) agentUI(a store.AgentAuth, msg protocol.AgentMessage) error {
	var state uiState
	var err error
	if !strings.HasPrefix(msg.Type, "data.") && !strings.HasPrefix(msg.Type, "note.") { // bundles don't depend on templates
		if state, err = h.ui(a.ID); err != nil {
			return err
		}
	}
	if msg.Type == "ui.list" {
		if state.Data, err = h.store.DataWith(a.ID, h.rowsShown(a.OwnerID, a.ID)); err != nil {
			return err
		}
		h.withSensors(a.ID, state.Data)
		h.withOpenDrafts(a.OwnerID, a.ID, msg.Task, &state)
		parts, err := h.parts(a.ID)
		if err != nil {
			return err
		}
		for i := range state.Screens {
			state.Screens[i].Spec = uicatalog.ExpandCosts(state.Screens[i].Spec, parts)
		}
		raw, err := json.Marshal(state)
		if err != nil {
			return err
		}
		if err := h.store.MarksSeen(a.ID, state.Data); err != nil {
			return err
		}
		h.toAgent(a.ID, protocol.ServerMessage{Type: "ui.state", UI: raw})
		return nil
	}
	var id, note string
	var body json.RawMessage
	h.ackHint = ""
	drafted := false // the write goes to the draft of an open tab edit: nothing saved to link to
	switch msg.Type {
	case "ui.put", "ui.revert", "ui.template":
		d, ok, _ := h.draftFor(a.OwnerID, a.ID, writeTarget(msg), msg.Task)
		drafted = ok && d.Chat == ""
	}
	switch msg.Type {
	case "ui.versions":
		id = msg.ID
		body, err = h.versionSummaries(a.ID, msg.ID)
	case "ui.view":
		id = msg.ID
		body, err = h.viewScreen(a.OwnerID, a.ID, msg.Task, msg.ID)
	case "ui.revert":
		id = msg.ID
		note, err = h.revertScreen(a.OwnerID, a.ID, msg.ID, msg.To, true, msg.Task)
	case "ui.put":
		id, note, err = h.agentPutScreen(a.OwnerID, a.ID, msg.Task, msg.Screen, msg.Place, msg.Replace)
		if err == nil {
			blank, refresh := h.screenBlankNotes(a.OwnerID, a.ID, msg.Task, msg.Screen), h.refreshNotes(a.ID, msg.Screen)
			h.hintIf(guideData, blank...)
			h.hintIf(guideRefresh, refresh...)
			note = joinNotes(slices.Concat([]string{note}, blank, refresh))
		}
	case "ui.template":
		id, note, err = h.agentPlaceTemplate(a.OwnerID, a.ID, msg.Task, msg.ID, msg.Place, msg.Replace, msg.Lang)
	case "ui.remove":
		id, err = msg.ID, h.agentRemoveScreen(a.OwnerID, a.ID, msg.Task, msg.ID)
	case "ui.layout":
		err = h.agentSetTabs(a.OwnerID, a.ID, msg.Tabs)
	case "ui.part.put":
		id, err = h.putPart(a.OwnerID, a.ID, msg.Part)
	case "ui.part.remove":
		id, err = msg.ID, h.removePart(a.OwnerID, a.ID, msg.ID)
	case "data.put":
		id = msg.Name
		note, err = h.agentPutData(a.OwnerID, a.ID, msg.Task, msg.Name, msg.Data)
	case "note.add":
		id, note, err = h.agentAddNote(a, msg.Name, msg.Text)
	case "note.find":
		if err = h.notesForOwner(a.OwnerID, a.ID); err != nil {
			break
		}
		if msg.Ref != "" {
			body, err = h.agentReadNote(a.ID, msg.Task, msg.Ref)
		} else {
			body, err = h.agentFindNotes(a.ID, msg.Text)
		}
	case "data.remove":
		id = msg.Name
		note, err = h.agentRemoveData(a.OwnerID, a.ID, msg.Task, msg.Name)
	}
	ok := err == nil
	ack := protocol.ServerMessage{Type: "ui.ack", ID: id, OK: &ok, Reason: note, Req: msg.Req, UI: body}
	switch {
	case err != nil:
		ack.Reason, ack.Guide = err.Error(), guideForRejection(msg.Type, err)
	case note != "":
		ack.Guide = h.ackHint
	}
	if ok && !drafted {
		h.recordTurnScreens(a, msg, id, state.Screens)
	}
	h.toAgent(a.ID, ack)
	return nil
}

// writeTarget is the screen id a ui.put, ui.revert or ui.template names.
func writeTarget(msg protocol.AgentMessage) string {
	if msg.Type != "ui.put" {
		return msg.ID
	}
	var head struct {
		ID string `json:"id"`
	}
	json.Unmarshal(msg.Screen, &head)
	return head.ID
}

// ownedUI takes the lock, checks ownership, and runs f with the template already filled in.
func (h *hub) ownedUI(ownerID, agentID string, f func() error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.store.AgentOwnedBy(agentID, ownerID) {
		return reject(http.StatusNotFound, "agent not found")
	}
	if _, err := h.ui(agentID); err != nil {
		return err
	}
	return f()
}

func (h *hub) UI(ownerID, agentID string) (uiState, error) {
	h.freshenSensors()
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.store.AgentOwnedBy(agentID, ownerID) {
		return uiState{}, reject(http.StatusNotFound, "agent not found")
	}
	state, err := h.ui(agentID)
	if err != nil {
		return state, err
	}
	if state.Drafts, err = h.draftViews(agentID); err != nil {
		return state, err
	}
	if err := h.withMoved(agentID, state.Data); err != nil {
		return state, err
	}
	state.Screens, err = h.expanded(agentID, state.Screens)
	return state, err
}

// withMoved tells the app where each row the owner moved goes back to when its mark is forgotten, so it can offer that undo
// (saved back to picks) without the agent. Only the owner gets it: the agent reads its bundles with the marks laid over.
func (h *hub) withMoved(agentID string, data map[string]store.DataRow) error {
	marks, err := h.store.Marks(agentID)
	if err != nil || len(marks) == 0 {
		return err
	}
	raw, err := h.store.DataRaw(agentID)
	if err != nil {
		return err
	}
	for name, ms := range marks {
		row, ok := data[name]
		if !ok || row.Sensor {
			continue
		}
		if moved := store.MovedFrom(raw[name].Value, ms); len(moved) > 0 {
			row.Moved = moved
			data[name] = row
		}
	}
	return nil
}

// PartRow is an assembly part as the owner sees it. UsedBy is the ids of screens using it.
type PartRow struct {
	store.ScreenRow
	UsedBy []string `json:"usedBy"`
}

func (h *hub) Parts(ownerID, agentID string) (rows []PartRow, err error) {
	err = h.ownedUI(ownerID, agentID, func() error {
		parts, err := h.store.Parts(agentID)
		if err != nil {
			return err
		}
		screens, err := h.store.Screens(agentID)
		if err != nil {
			return err
		}
		users := partUsers(screens)
		rows = make([]PartRow, len(parts))
		for i, p := range parts {
			rows[i] = PartRow{p, append([]string{}, users[p.ID]...)}
		}
		return nil
	})
	return rows, err
}

func (h *hub) RemovePart(ownerID, agentID, partID string) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.removePart(ownerID, agentID, partID) })
}

func (h *hub) PartVersions(ownerID, agentID, partID string) (rows []store.ScreenRow, err error) {
	err = h.ownedUI(ownerID, agentID, func() error {
		rows, err = h.store.PartVersions(agentID, partID)
		return err
	})
	return rows, err
}

// RevertPart re-uploads that revision's content as a new revision.
func (h *hub) RevertPart(ownerID, agentID, partID string, version int) error {
	return h.ownedUI(ownerID, agentID, func() error {
		rows, err := h.store.PartVersions(agentID, partID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Version == version {
				_, err := h.putPart(ownerID, agentID, r.Spec)
				return err
			}
		}
		return reject(http.StatusNotFound, "없는 판")
	})
}

// PartPreview is the blocks expanded with example values.
func (h *hub) PartPreview(ownerID, agentID, partID string) (blocks []json.RawMessage, err error) {
	err = h.ownedUI(ownerID, agentID, func() error {
		parts, err := h.parts(agentID)
		if err != nil {
			return err
		}
		p, ok := parts[partID]
		if !ok {
			return reject(http.StatusNotFound, "없는 조립 부품 "+partID)
		}
		blocks = p.Preview()
		return nil
	})
	return blocks, err
}

func (h *hub) PutScreen(ownerID, agentID string, raw []byte, place string) (note string, err error) {
	err = h.ownedUI(ownerID, agentID, func() error {
		var id string
		if id, note, err = h.putScreen(ownerID, agentID, raw, place, ""); err != nil {
			return err
		}
		return h.dropOldPreview(agentID, id)
	})
	return note, err
}

func (h *hub) RemoveScreen(ownerID, agentID, screenID string) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.removeScreen(ownerID, agentID, screenID) })
}

func (h *hub) SetTabs(ownerID, agentID string, tabs []string) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.setTabs(ownerID, agentID, tabs) })
}

func (h *hub) SetHidden(ownerID, agentID string, ids []string) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.setHidden(ownerID, agentID, ids) })
}

func (h *hub) SetOffOrder(ownerID, agentID string, ids []string) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.setOffOrder(ownerID, agentID, ids) })
}

func (h *hub) SetPickHidden(ownerID, agentID, slot string, keys []string, importOnly bool) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.setPickHidden(ownerID, agentID, slot, keys, importOnly) })
}

func (h *hub) SetHome(ownerID, agentID string, l *store.HomeLayout) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.setHome(ownerID, agentID, l) })
}

func (h *hub) SetPinned(ownerID, agentID string, ids []string) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.setPinned(ownerID, agentID, ids) })
}

func (h *hub) SetLocked(ownerID, agentID string, ids []string) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.setLocked(ownerID, agentID, ids) })
}

func (h *hub) ToggleScreen(ownerID, agentID, list, id string, on bool) error {
	return h.ownedUI(ownerID, agentID, func() error { return h.toggleScreen(ownerID, agentID, list, id, on) })
}

func (h *hub) RemoveData(ownerID, agentID, name string) error {
	return h.ownedUI(ownerID, agentID, func() error {
		users, err := h.store.UserRows(agentID)
		if err != nil {
			return err
		}
		if len(users[name]) == 0 {
			return h.removeData(ownerID, agentID, name)
		}
		// The owner deletes the whole bundle: what they typed into it goes too. An agent's data.remove keeps it.
		if err := h.cancelDigests(ownerID, agentID, name, "", ""); err != nil {
			return err
		}
		if err := h.store.DropUserRows(agentID, name); err != nil {
			return err
		}
		if err := h.store.RemoveData(agentID, name); err != nil {
			return err
		}
		h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
		return nil
	})
}

func (h *hub) ScreenVersions(ownerID, agentID, screenID string) (rows []store.ScreenRow, err error) {
	err = h.ownedUI(ownerID, agentID, func() error {
		rows, err = h.store.ScreenVersions(agentID, screenID)
		return err
	})
	return rows, err
}

// RevertScreen re-uploads that revision's content as a new revision.
func (h *hub) RevertScreen(ownerID, agentID, screenID string, version int) error {
	return h.ownedUI(ownerID, agentID, func() error {
		if _, err := h.revertScreen(ownerID, agentID, screenID, version, false, ""); err != nil {
			return err
		}
		return h.dropOldPreview(agentID, screenID)
	})
}

// revertScreen runs under the hub lock. Lookups key on agentID, so another agent's screen has no versions here.
// An agent's revert of a screen being edited goes to the draft, like its put.
func (h *hub) revertScreen(ownerID, agentID, screenID string, version int, agent bool, task string) (string, error) {
	rows, err := h.store.ScreenVersions(agentID, screenID)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", reject(http.StatusNotFound, "no such screen "+screenID)
	}
	for _, r := range rows {
		if r.Version == version {
			var note string
			var err error
			drafted := false
			if agent {
				_, note, err = h.agentPutScreen(ownerID, agentID, task, r.Spec, "", "")
				_, drafted, _ = h.draftFor(ownerID, agentID, screenID, task)
			} else {
				_, note, err = h.putScreen(ownerID, agentID, r.Spec, "", "")
			}
			if err != nil {
				return "", err
			}
			done := fmt.Sprintf("restored version %d as version %d", version, rows[0].Version+1)
			if drafted {
				done = fmt.Sprintf("version %d is restored in the draft only, no new version yet", version)
			}
			if agent {
				blank := h.screenBlankNotes(ownerID, agentID, task, r.Spec)
				h.hintIf(guideData, blank...)
				note = joinNotes(append([]string{note}, blank...))
			}
			if note != "" {
				done += "; " + note
			}
			return done, nil
		}
	}
	return "", reject(http.StatusNotFound, fmt.Sprintf("no version %d of %s; only the latest %d versions can be restored", version, screenID, versionsKept))
}

const versionsKept = 20 // store.ScreenVersions LIMIT

type versionSummary struct {
	Version   int    `json:"version"`
	CreatedAt int64  `json:"createdAt"`
	Current   bool   `json:"current,omitempty"`
	Summary   string `json:"summary"`
}

// versionSummaries answers ui.versions with one-line summaries instead of full specs.
func (h *hub) versionSummaries(agentID, screenID string) (json.RawMessage, error) {
	rows, err := h.store.ScreenVersions(agentID, screenID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, reject(http.StatusNotFound, "no such screen "+screenID)
	}
	parts, err := h.parts(agentID)
	if err != nil {
		return nil, err
	}
	out := make([]versionSummary, len(rows))
	for i, r := range rows {
		out[i] = versionSummary{r.Version, r.UpdatedAt, i == 0, specSummary(uicatalog.ExpandCosts(r.Spec, parts))}
	}
	return json.Marshal(map[string]any{"versions": out})
}

// specSummary reads like `"Habits" · 3 blocks: stat, heatmap, list`.
func specSummary(raw json.RawMessage) string {
	var spec struct {
		Title  string `json:"title"`
		Blocks []struct {
			Type string `json:"type"`
			Part string `json:"part"`
		} `json:"blocks"`
	}
	json.Unmarshal(raw, &spec)
	kinds := make([]string, 0, 6)
	for i, b := range spec.Blocks {
		if i == 6 {
			kinds = append(kinds, fmt.Sprintf("+%d", len(spec.Blocks)-6))
			break
		}
		k := b.Type
		if b.Type == "use" && b.Part != "" {
			k = "use:" + b.Part
		}
		kinds = append(kinds, k)
	}
	return fmt.Sprintf("%q · %d blocks: %s", spec.Title, len(spec.Blocks), strings.Join(kinds, ", "))
}

// SetMark moves one row of a bundle between sibling lists, or drops it, for the owner; to nil forgets the mark.
// It returns the mark it replaced, so an undo can put that back.
func (h *hub) SetMark(ownerID, agentID, name, key string, to *string, among []string) (prev *store.Mark, err error) {
	switch {
	case !uicatalog.ValidBundleName(name):
		return nil, reject(http.StatusBadRequest, "묶음 이름은 소문자, 숫자, - 로 32자 이하")
	case key == "" || len(key) > store.MaxMarkKey:
		return nil, reject(http.StatusBadRequest, "key 는 1~"+strconv.Itoa(store.MaxMarkKey)+"자")
	}
	var m *store.Mark
	if to != nil {
		if len(among) == 0 || len(among) > 8 {
			return nil, reject(http.StatusBadRequest, "among 은 목록 이름 1~8개")
		}
		if len(*to) > 64 || slices.ContainsFunc(among, func(l string) bool { return l == "" || len(l) > 64 }) {
			return nil, reject(http.StatusBadRequest, "목록 이름은 1~64자")
		}
		m = &store.Mark{Key: key, To: *to, Among: among}
	}
	err = h.ownedUI(ownerID, agentID, func() error {
		have, err := h.store.DataRaw(agentID)
		if err != nil {
			return err
		}
		if _, ok := have[name]; !ok {
			return reject(http.StatusNotFound, "없는 묶음 "+name)
		}
		if prev, err = h.store.SetMark(ownerID, agentID, name, key, m); err != nil {
			return err
		}
		h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
		return nil
	})
	return prev, err
}

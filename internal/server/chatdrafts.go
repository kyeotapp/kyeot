package server

import (
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// A screen the agent makes or changes in a conversation whose app shows drafts (tasks.draft) waits in the same ui_drafts row a tab
// edit uses, with the conversation in Chat. A new screen has no saved version and no tab until the person adds it. The methods expect h.mu.

// draftChat is the conversation at work whose screen writes wait in a draft, "" when the write cannot be told to come from one.
func (h *hub) draftChat(agentID, named string) string {
	id := h.writeTask(agentID, named)
	if id == "" || !h.store.TaskDrafts(id) || h.store.ScreenOfTask(id) != "" {
		return ""
	}
	if t, err := h.store.Task(id); err != nil || t.State != protocol.TaskRunning {
		return ""
	}
	return id
}

// startChatDraft opens the screen's draft for chat, taking over one another conversation or a closed tab edit left.
func (h *hub) startChatDraft(ownerID, agentID, screenID, chat, place string) (store.Draft, error) {
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return store.Draft{}, err
	}
	if !hasScreen(screens, screenID) && len(screens) >= uicatalog.MaxScreens() {
		return store.Draft{}, reject(http.StatusBadRequest, "화면은 "+strconv.Itoa(uicatalog.MaxScreens())+"개까지")
	}
	if err := h.store.StartChatDraft(ownerID, agentID, screenID, chat, place); err != nil {
		return store.Draft{}, err
	}
	d, _, err := h.store.DraftOf(agentID, screenID)
	return d, err
}

func chatDraftNote(screen string, saved bool) string {
	if saved {
		return "kept as a preview: the saved screen " + screen + " is unchanged until the person presses save under your answer. Do not say it is changed; say it is ready to look at"
	}
	return "kept as a preview, not on the tab bar and not saved yet: the person sees " + screen + " under your answer and adds it themselves. Do not say it was added; say it is ready to look at"
}

// setDraftData keeps a bundle with d and with every other preview of its conversation that reads it: each is looked at and added by itself.
func (h *hub) setDraftData(agentID string, d store.Draft, name string, value json.RawMessage) error {
	if err := h.store.SetDraftData(agentID, d.ScreenID, name, value, 0); err != nil || d.Chat == "" {
		return err
	}
	drafts, err := h.store.Drafts(agentID)
	if err != nil {
		return err
	}
	for _, x := range drafts {
		if x.Chat == d.Chat && x.ScreenID != d.ScreenID && h.draftReads(agentID, x)[name] {
			if err := h.store.SetDraftData(agentID, x.ScreenID, name, value, 0); err != nil {
				return err
			}
		}
	}
	return nil
}

// shareDraftData gives a screen just put the bundles it reads that the conversation's other previews already hold.
func (h *hub) shareDraftData(agentID, screenID string) error {
	drafts, err := h.store.Drafts(agentID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(drafts, func(d store.Draft) bool { return d.ScreenID == screenID })
	if i < 0 {
		return nil
	}
	d := drafts[i]
	reads := h.draftReads(agentID, d)
	for _, x := range drafts {
		if x.Chat != d.Chat || x.ScreenID == screenID {
			continue
		}
		h.freshen(agentID, &x)
		for name, v := range x.Data {
			if _, has := d.Data[name]; has || !reads[name] {
				continue
			}
			if err := h.store.SetDraftData(agentID, screenID, name, v, x.At[name]); err != nil {
				return err
			}
			d.Data[name] = v
		}
	}
	return nil
}

// newWith is the draft's screen and the unsaved screens of the same conversation its links lead to, the linked ones first.
func (h *hub) newWith(agentID string, d store.Draft, screens []store.ScreenRow) []store.Draft {
	out, seen := []store.Draft{d}, map[string]bool{d.ScreenID: true}
	for i := 0; i < len(out) && d.Chat != ""; i++ {
		for _, to := range uicatalog.LinkTargets(out[i].Spec) {
			if seen[to] || hasScreen(screens, to) {
				continue
			}
			seen[to] = true
			if x, ok, err := h.store.DraftOf(agentID, to); err == nil && ok && x.Chat == d.Chat && x.Spec != nil {
				out = append(out, x)
			}
		}
	}
	slices.Reverse(out)
	return out
}

// dropChatDraft drops a conversation's draft, and of a new screen the saved bundles that conversation alone wrote and nothing else reads.
func (h *hub) dropChatDraft(agentID string, d store.Draft) error {
	if err := h.store.DropDraft(agentID, d.ScreenID); err != nil {
		return err
	}
	screens, err := h.store.Screens(agentID)
	if err != nil || d.Spec == nil || hasScreen(screens, d.ScreenID) {
		return err
	}
	parts, _ := h.parts(agentID)
	named, _ := h.bundleNames(agentID)
	left, err := h.store.Drafts(agentID)
	if err != nil {
		return err
	}
	for name := range uicatalog.BundlesNamed(uicatalog.ExpandStored(d.Spec, parts)) {
		waited := slices.ContainsFunc(left, func(x store.Draft) bool { return h.draftReads(agentID, x)[name] })
		if d.Chat != "" && h.store.DataBorn(agentID, name) == d.Chat && !named[name] && !waited && !h.sensorWrite(agentID, name) {
			if err := h.store.RemoveData(agentID, name); err != nil {
				return err
			}
		}
	}
	return nil
}

// dropChatDrafts drops what the conversation left unsaved, before it is deleted.
func (h *hub) dropChatDrafts(agentID, taskID string) error {
	drafts, err := h.store.Drafts(agentID)
	if err != nil {
		return err
	}
	for _, d := range drafts {
		if d.Chat == taskID {
			if err := h.dropChatDraft(agentID, d); err != nil {
				return err
			}
		}
	}
	return nil
}

// sweepDrafts drops conversation drafts nobody added for store.DraftKept.
func (h *hub) sweepDrafts(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	stale, err := h.store.StaleChatDrafts(now.Add(-store.DraftKept).UnixMilli())
	if err != nil {
		log.Printf("old drafts: %v", err)
		return
	}
	for _, x := range stale {
		d, ok, err := h.store.DraftOf(x[0], x[1])
		if err == nil && ok {
			err = h.dropChatDraft(x[0], d)
		}
		if err != nil {
			log.Printf("old draft %s: %v", x[1], err)
		} else {
			h.toClients(x[2], protocol.ClientMessage{Type: "ui", AgentID: x[0]})
		}
	}
}

// freshen drops from a waiting preview the bundles a routine or another conversation has put since, when they fit its screen:
// a preview can wait for weeks, and adding it must not bring old numbers back.
func (h *hub) freshen(agentID string, d *store.Draft) {
	if d.Chat == "" || d.Spec == nil || len(d.Data) == 0 {
		return
	}
	saved, err := h.store.DataRaw(agentID)
	if err != nil {
		return
	}
	parts, _ := h.parts(agentID)
	screen := uicatalog.ParseScreens([]json.RawMessage{uicatalog.ExpandStored(d.Spec, parts)})
	for name, v := range d.Data {
		if row, ok := saved[name]; ok && !removedValue(v) && row.UpdatedAt > d.At[name] && len(screen.DataWarnings(name, row.Value)) == 0 {
			delete(d.Data, name)
		}
	}
}

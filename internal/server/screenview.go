package server

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// viewScreen answers ui.view: the screen as the person would see it now, in words. A waiting preview is told before the saved screen,
// also one another conversation left, since that is what the person looks at. The caller holds h.mu.
func (h *hub) viewScreen(ownerID, agentID, task, id string) (json.RawMessage, error) {
	state, err := h.ui(agentID)
	if err != nil {
		return nil, err
	}
	if state.Data, err = h.store.DataForAgent(agentID); err != nil {
		return nil, err
	}
	h.withSensors(agentID, state.Data)
	h.withOpenDrafts(ownerID, agentID, task, &state)
	data := make(map[string]json.RawMessage, len(state.Data))
	for name, row := range state.Data {
		data[name] = row.Value
	}
	ids := make([]string, 0, len(state.Screens))
	var spec json.RawMessage
	for _, s := range state.Screens {
		if ids = append(ids, s.ID); s.ID == id {
			spec = s.Spec
		}
	}
	drafts, err := h.store.Drafts(agentID)
	if err != nil {
		return nil, err
	}
	preview := false
	for _, d := range drafts {
		if d.Spec != nil && !slices.Contains(ids, d.ScreenID) {
			ids = append(ids, d.ScreenID)
		}
		if d.ScreenID != id || d.Spec == nil && len(d.Data) == 0 {
			continue
		}
		if _, open, _ := h.draftFor(ownerID, agentID, id, task); d.Chat == "" && !open {
			continue // a tab edit is told only to its own chat
		}
		preview = true
		h.freshen(agentID, &d)
		if d.Spec != nil {
			spec = d.Spec
		}
		overlayDraft(data, d)
	}
	if spec == nil {
		return nil, reject(http.StatusNotFound, "no such screen "+id)
	}
	parts, err := h.parts(agentID)
	if err != nil {
		return nil, err
	}
	v := uicatalog.Look(uicatalog.ExpandStored(spec, parts), data, ids)
	if v.State = "saved"; preview {
		v.State = "preview"
	}
	result := "look" // a routine may keep it current
	if slices.ContainsFunc(v.Blocks, func(b uicatalog.BlockView) bool { return b.Type == "refresh" }) {
		result = "fix"
	}
	for _, n := range h.refreshNotes(agentID, spec) {
		v.Tell(uicatalog.Check{Check: "refresh", Result: result, Note: n})
	}
	return json.Marshal(v)
}

func overlayDraft(data map[string]json.RawMessage, d store.Draft) {
	for name, v := range d.Data {
		if removedValue(v) {
			delete(data, name)
		} else {
			data[name] = v
		}
	}
}

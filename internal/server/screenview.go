package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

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
	if state.Data, err = h.store.DataWith(agentID, h.rowsShown(ownerID, agentID)); err != nil {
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
	shown := uicatalog.ExpandCosts(uicatalog.ExpandStored(spec, parts), parts)
	v := uicatalog.Look(shown, data, ids)
	if v.State = "saved"; preview {
		v.State = "preview"
	}
	found := h.refreshTargets(agentID, shown)
	for _, n := range h.refreshNotes(agentID, spec) {
		result := "fix"
		if strings.Contains(n, "그대로 둔다") { // the note itself says when it may stay
			result = "look"
		}
		found = append(found, uicatalog.Check{Check: "refresh", Result: result, Note: n})
	}
	v.Tell(found...)
	return json.Marshal(v)
}

// refreshTargets reports a refresh that waits for a bundle the screen does not read, or runs a routine the agent did not list.
func (h *hub) refreshTargets(agentID string, spec []byte) (out []uicatalog.Check) {
	var s struct {
		Blocks []struct {
			Type, Data, Routine string
			Bundles             []string
		}
	}
	if json.Unmarshal(spec, &s) != nil {
		return nil
	}
	var rep struct {
		Routines []struct{ ID string } `json:"routines"`
	}
	if raw, _ := h.store.Report(agentID); raw != nil {
		json.Unmarshal(raw, &rep)
	}
	learned, _ := h.store.LearnedRoutines(agentID)
	known := map[string]bool{}
	for _, r := range rep.Routines {
		known[r.ID] = true
	}
	for _, r := range learned {
		known[r.ID] = true
	}
	read := uicatalog.BundlesRead(spec)
	for i, b := range s.Blocks {
		if b.Type != "refresh" {
			continue
		}
		at := fmt.Sprintf("blocks[%d]", i)
		for _, name := range append(b.Bundles, b.Data) {
			if name != "" && !read[name] {
				out = append(out, uicatalog.Check{Check: "refresh", Result: "look", At: at, Text: name, Note: "it waits for the bundle " + name + ", which nothing on this screen shows"})
			}
		}
		if b.Routine != "" && len(rep.Routines) > 0 && !known[b.Routine] { // without a list there is nothing to compare with
			out = append(out, uicatalog.Check{Check: "refresh", Result: "look", At: at, Text: b.Routine, Note: "your list of routines has no " + b.Routine + ". If you did not just make it, the button runs nothing"})
		}
	}
	return out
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

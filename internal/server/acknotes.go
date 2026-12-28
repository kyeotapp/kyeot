package server

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// Notes an agent reads in the reason of an accepted ui.* or data.*, and in some refusals. A routine sees only this reply, never the skill.

func draftNote(screen string) string {
	return "saved in the draft, not live: the person is editing the screen " + screen + ", so this shows in the tab only if they save the edit. A write from outside that edit (a routine) should be sent again later"
}

// liveNote: a write from another task than the open edit of screen went live. held is whether the draft holds its own value
// of what was written (bundle, or the screen spec when bundle is empty), which replaces this write if the person saves the edit.
func liveNote(screen, bundle string, held bool) string {
	s := "saved live, not in the draft: the person is editing the screen " + screen + " in another chat and this write is not part of that edit"
	if held {
		what := "screen"
		if bundle != "" {
			what = "bundle " + bundle
		}
		s += ". That edit's draft has its own " + what + ", which replaces this one if the person saves the edit"
	}
	return s
}

// passedNote is liveNote for a bundle write that passed by an open draft, or nothing.
func passedNote(passed *store.Draft, name string) string {
	if passed == nil {
		return ""
	}
	_, held := passed.Data[name]
	return liveNote(passed.ScreenID, name, held)
}

// fencedReason: a write that names the stopped task belongs to the edit; one without a task may be a routine's.
func fencedReason(f draftFence, task string, now time.Time) string {
	why := "the person stopped editing the screen " + f.screen + "; this write is dropped"
	if task != "" {
		return why + ". Do not send it again"
	}
	return fmt.Sprintf("%s. If it was part of that edit, do not send it again; if not (a routine), send it again in %d seconds", why, int(math.Ceil(f.until.Sub(now).Seconds())))
}

// screenBlankNotes: what the spec an agent wrote will draw empty. A bundle it draws that does not exist, bad rows, unknown deck paths.
// Not for ui.template: a template just placed waits for its bundle by design.
func (h *hub) screenBlankNotes(ownerID, agentID, task string, raw []byte) []string {
	parts, err := h.parts(agentID)
	if err != nil {
		return nil
	}
	exp, s, err := uicatalog.Expand(raw, parts)
	if err != nil {
		return nil
	}
	exp = uicatalog.ExpandCosts(exp, parts)
	notes := uicatalog.BlankNotes(exp)
	have, err := h.store.Data(agentID)
	if d, ok, _ := h.draftFor(ownerID, agentID, s.ID, task); ok {
		have, err = h.draftData(agentID, d)
	}
	if err != nil {
		return notes
	}
	named, _ := h.bundleNames(agentID)
	var unread []string // a misspelt path leaves the real bundle unread
	for name := range have {
		if !named[name] {
			unread = append(unread, name)
		}
	}
	drawn := uicatalog.BundlesDrawn(exp)
	var missing, typos []string
	for _, name := range waiting(drawn, have) {
		near := uicatalog.NearName(name, unread)
		if near != "" {
			typos = append(typos, "there is a bundle `"+near+"` no screen reads; is `"+name+"` a typo?")
		}
		if near != "" || drawn[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return notes
	}
	notes = append(notes, "no bundle yet for "+listed(missing)+", so what reads it stays empty until data.put")
	return append(notes, typos...)
}

// bundleNameNote: a saved bundle no screen names, while a screen waits for one spelt almost the same.
// Never points at a bundle that exists: a put there would replace it whole. Any other unread bundle is quiet, since
// agents upload a new tab's bundle before its spec.
func (h *hub) bundleNameNote(agentID, name string) string {
	named, drawn := h.bundleNames(agentID)
	if named[name] {
		return ""
	}
	have, err := h.store.Data(agentID)
	if err != nil {
		return ""
	}
	near := uicatalog.NearName(name, waiting(drawn, have))
	if near == "" {
		return ""
	}
	return "no screen reads the bundle `" + name + "`, but one waits for `" + near + "`, which does not exist yet. If that was meant, upload it under that name"
}

// bundleNames is every bundle the agent's screens and drafts name, and those they draw.
func (h *hub) bundleNames(agentID string) (named, drawn map[string]bool) {
	named, drawn = map[string]bool{}, map[string]bool{}
	parts, err := h.parts(agentID)
	if err != nil {
		return named, drawn
	}
	read := func(raw []byte) {
		exp := uicatalog.ExpandStored(raw, parts)
		maps.Copy(named, uicatalog.BundlesNamed(exp))
		maps.Copy(drawn, uicatalog.BundlesDrawn(exp))
	}
	screens, _ := h.store.Screens(agentID)
	for _, s := range screens {
		read(s.Spec)
	}
	drafts, _ := h.store.Drafts(agentID)
	for _, d := range drafts {
		if d.Spec != nil {
			read(d.Spec)
		}
	}
	return named, drawn
}

// waiting is the drawn bundles not in have. Sensor bundles come from the server or a bridge, not from the agent's own puts.
func waiting(drawn map[string]bool, have map[string]store.DataRow) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(drawn)) {
		_, sensor := sensorFeature[name]
		if _, ok := have[name]; !ok && !sensor {
			out = append(out, name)
		}
	}
	return out
}

const maxListed = 5

func listed(names []string) string {
	more := ""
	if len(names) > maxListed {
		names, more = names[:maxListed], fmt.Sprintf(" and %d more", len(names)-maxListed)
	}
	return "`" + strings.Join(names, "`, `") + "`" + more
}

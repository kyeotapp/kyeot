package server

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// Notes an agent reads in the reason of an accepted ui.* or data.*, and in some refusals. A routine sees only this reply, never the skill.

func addNotes(note string, more ...string) string {
	all := append([]string{note}, more...)
	return strings.Join(slices.DeleteFunc(all, func(s string) bool { return s == "" }), " / ")
}

func draftNote(screen string) string {
	return "saved in the draft, not live: the person is editing the screen " + screen + ", so this shows in the tab only if they save the edit. A write from outside that edit (a routine) should be sent again later"
}

// fencedReason: a write that names the stopped task belongs to the edit; one without a task may be a routine's.
func fencedReason(f draftFence, task string, now time.Time) string {
	why := "the person stopped editing the screen " + f.screen + "; this write is dropped"
	if task != "" {
		return why + ". Do not send it again"
	}
	return fmt.Sprintf("%s. If it was part of that edit, do not send it again; if not (a routine), send it again in %d seconds", why, int(math.Ceil(f.until.Sub(now).Seconds())))
}

// screenBlankNotes: what the accepted spec will draw empty. A bundle it draws that does not exist, bad rows, unknown deck paths.
func (h *hub) screenBlankNotes(ownerID, agentID string, raw []byte) []string {
	parts, err := h.parts(agentID)
	if err != nil {
		return nil
	}
	exp, s, err := uicatalog.Expand(raw, parts)
	if err != nil {
		return nil
	}
	notes := uicatalog.BlankNotes(exp)
	have, err := h.store.Data(agentID)
	if d, ok := h.openDraft(ownerID, agentID, s.ID); ok {
		have, err = h.draftData(agentID, d)
	}
	if err != nil {
		return notes
	}
	names := slices.Collect(maps.Keys(have))
	drawn := uicatalog.BundlesDrawn(exp)
	var missing, typos []string
	for _, name := range waiting(drawn, names) {
		near := uicatalog.NearName(name, names)
		if near != "" {
			typos = append(typos, "there is a bundle `"+near+"`; is `"+name+"` a typo?")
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

// bundleNameNote: a saved bundle no screen names, when that leaves a screen empty or looks like a typo.
// Otherwise it is quiet: agents upload a new tab's bundle before its spec.
func (h *hub) bundleNameNote(agentID, name string) string {
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return ""
	}
	parts, err := h.parts(agentID)
	if err != nil {
		return ""
	}
	named, drawn := map[string]bool{}, map[string]bool{}
	read := func(raw []byte) {
		exp := uicatalog.ExpandStored(raw, parts)
		maps.Copy(named, uicatalog.BundlesNamed(exp))
		for n, shown := range uicatalog.BundlesDrawn(exp) {
			if shown {
				drawn[n] = true
			}
		}
	}
	for _, s := range screens {
		read(s.Spec)
	}
	drafts, _ := h.store.Drafts(agentID)
	for _, d := range drafts {
		if d.Spec != nil {
			read(d.Spec)
		}
	}
	if named[name] {
		return ""
	}
	have, err := h.store.Data(agentID)
	if err != nil {
		return ""
	}
	if near := uicatalog.NearName(name, slices.Collect(maps.Keys(named))); near != "" {
		return "no screen reads the bundle `" + name + "`, but one reads `" + near + "`. If that was meant, upload it under that name"
	}
	if missing := waiting(drawn, slices.Collect(maps.Keys(have))); len(missing) > 0 {
		return "no screen reads the bundle `" + name + "` yet, and screens still wait for " + listed(missing) + ". If it was meant for one of them, upload it under that name"
	}
	return ""
}

// waiting is the drawn bundles not in have. Sensor bundles come from the server or a bridge, not from the agent's own puts.
func waiting(drawn map[string]bool, have []string) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(drawn)) {
		if _, sensor := sensorFeature[name]; !sensor && !slices.Contains(have, name) {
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

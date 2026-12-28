package server

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// placeable are the templates whose parts this server takes.
var placeable = slices.DeleteFunc(slices.Clone(uicatalog.Templates()), func(t uicatalog.Template) bool {
	return t.Needs != "" && !slices.Contains(Features, t.Needs)
})

var servedCatalog = uicatalog.CatalogWith(placeable)

// agentPlaceTemplate is ui.template: it saves a template as the app's addTemplate does, linked screens hidden first,
// then the main screen under a copy id when its id holds a screen from elsewhere. A new main screen goes to the tab bar
// unless place says otherwise. A template already added is not saved again (the person may have edited it); only place applies.
func (h *hub) agentPlaceTemplate(ownerID, agentID, task, tid, place, replace, lang string) (string, string, error) {
	i := slices.IndexFunc(placeable, func(t uicatalog.Template) bool { return t.ID == tid })
	if i < 0 {
		ids := make([]string, len(placeable))
		for j, t := range placeable {
			ids[j] = t.ID
		}
		return tid, "", reject(http.StatusBadRequest, "없는 견본 "+tid+". 있는 견본: "+strings.Join(ids, ", "))
	}
	t := placeable[i]
	if err := checkReplaceCombo(place, replace); err != nil {
		return tid, "", err
	}
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return tid, "", err
	}
	exists := func(id string) bool { return hasScreen(screens, id) }
	if at := slices.IndexFunc(screens, func(r store.ScreenRow) bool { return uicatalog.Origin(r.Spec) == t.ID }); at >= 0 {
		id := screens[at].ID
		if exists(t.ID) && uicatalog.Origin(savedSpec(screens, t.ID)) == t.ID {
			id = t.ID
		}
		return h.placeExisting(ownerID, agentID, task, id, place, replace)
	}
	if !h.sensorsFill(agentID, t) {
		return tid, "", reject(http.StatusBadRequest, "견본 "+tid+" 는 곁 센서가 이 컴퓨터를 잴 때만 채워진다. 지금은 놓아도 비어 있으니 사용자에게 설정에서 센서를 켜거나 kyeot 서버를 올리라고 알린다")
	}
	id := t.ID
	for n := 2; exists(id); n++ {
		id = t.ID + "-" + strconv.Itoa(n)
	}
	saved := t.In(lang)
	need := 1
	for _, x := range saved.Screens {
		if !exists(uicatalog.Origin(x)) {
			need++
		}
	}
	if left := uicatalog.MaxScreens() - len(screens); need > left {
		return tid, "", reject(http.StatusBadRequest, "화면은 "+strconv.Itoa(uicatalog.MaxScreens())+"개까지다. 견본 "+tid+" 를 놓으려면 화면 "+strconv.Itoa(need-left)+"개를 먼저 지운다")
	}
	place = cmp.Or(place, "tab")
	if err := h.checkReplace(agentID, id, replace); err != nil {
		return id, "", err
	}
	for _, x := range append([]string{id}, uicatalog.Origins(saved.Screens)...) {
		if err := h.fenced(agentID, task, x, ""); err != nil {
			return id, "", err
		}
	}
	for _, x := range saved.Screens {
		xid := uicatalog.Origin(x)
		p := "hidden"
		if exists(xid) {
			p = ""
		}
		if _, _, err := h.agentPutScreen(ownerID, agentID, task, uicatalog.Stamped(x, xid, xid), p, ""); err != nil {
			return id, "", err
		}
	}
	return h.agentPutScreen(ownerID, agentID, task, uicatalog.Stamped(uicatalog.FoldCosts(saved.Spec), id, t.ID), place, replace)
}

// placeExisting moves a template screen already added, without a new version. No place leaves it where it is.
func (h *hub) placeExisting(ownerID, agentID, task, id, place, replace string) (string, string, error) {
	note := "견본 화면 " + id + " 가 이미 있어 그대로 두었다(사용자가 고친 내용을 덮지 않는다)"
	if err := h.fenced(agentID, task, id, ""); err != nil {
		return id, "", err
	}
	if err := h.checkReplace(agentID, id, replace); err != nil {
		return id, "", err
	}
	moved, err := h.placeScreen(agentID, id, place, replace, true)
	if err != nil {
		return id, "", err
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
	return id, joinNotes([]string{note, moved}), nil
}

// sensorsFill mirrors the app's shown: a sensor template fills when the server measures and the owner is an admin,
// or when the agent announces every sensor of it and data.refresh.
func (h *hub) sensorsFill(agentID string, t uicatalog.Template) bool {
	if len(t.Sensor) == 0 {
		return true
	}
	server := h.sensorRefresh != nil
	for _, b := range t.Bundles {
		_, on := h.sensorRefresh[b]
		server = server && on
	}
	if owner, err := h.store.AgentOwner(agentID); server && err == nil && h.store.IsAdmin(owner) {
		return true
	}
	ag, err := h.store.Agent(agentID)
	if err != nil {
		return false
	}
	for _, f := range append(slices.Clone(t.Sensor), protocol.FeatureDataRefresh) {
		if !slices.Contains(ag.Features, f) {
			return false
		}
	}
	return true
}

// refreshNotes are the agent-only warnings for a screen whose numbers will not change.
func (h *hub) refreshNotes(agentID string, raw []byte) []string {
	parts, err := h.parts(agentID)
	if err != nil {
		return nil
	}
	exp, _, err := uicatalog.Expand(raw, parts)
	if err != nil {
		return nil
	}
	return uicatalog.RefreshWarnings(uicatalog.ExpandCosts(exp, parts), func(name string) bool { _, ok := sensorFeature[name]; return ok })
}

func joinNotes(notes []string) string {
	return strings.Join(slices.DeleteFunc(notes, func(s string) bool { return s == "" }), " / ")
}

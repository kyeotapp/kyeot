package server

import (
	"encoding/json"
	"log"
	"slices"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

// A screen the agent made or changed is written into the conversation it was made in (event "screen"), so the app can
// link to it under the answer whatever the agent says. Agents send nothing for it. The methods expect h.mu.

// turnScreen is the payload of a "screen" event. How is made, changed, or kept (a template that was already there).
type turnScreen struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Icon   string `json:"icon,omitempty"`
	How    string `json:"how"`
	Draft  string `json:"draft,omitempty"`  // open: waits to be added or saved (tasks.draft); saved: the person did
	Hidden bool   `json:"hidden,omitempty"` // a new screen only another one links to
}

// touchedScreens are the saved screens an accepted ui.* message made or changed, given the screens before it and the acked id.
// sorted is false for a type nobody decided on: a new ui.* or data.* type goes into one of the cases.
func touchedScreens(msg protocol.AgentMessage, id string, before []store.ScreenRow) (ids []string, how string, sorted bool) {
	switch msg.Type {
	case "ui.put", "ui.revert", "ui.template":
		switch {
		case !hasScreen(before, id):
			how = "made"
		case msg.Type == "ui.template":
			how = "kept"
		default:
			how = "changed"
		}
		return []string{id}, how, true
	case "ui.part.put":
		return partUsers(before)[id], "changed", true
	case "ui.remove", "ui.layout", "ui.list", "ui.versions", "ui.view", "ui.part.remove", "data.put", "data.remove", "note.add", "note.find": // no screen made or changed
		return nil, "", true
	}
	return nil, "", false
}

// writeTask is the task an agent's screen write belongs to. A write may name it; most do not (the Hermes bridge tags none),
// so then it is the agent's one running task, or among several the only one with a tool call open. "" when it cannot be told:
// no link is better than one in the wrong conversation. A lone task that called tools this turn but has none open did not make
// the write either (a routine or another session did). A routine writing while its tool is open still cannot be told apart.
func (h *hub) writeTask(agentID, named string) string {
	if named != "" {
		if t, err := h.store.Task(named); err == nil && t.AgentID == agentID {
			return t.ID
		}
		return ""
	}
	open, err := h.store.OpenTasks(agentID)
	if err != nil {
		log.Printf("agent %s open tasks: %v", agentID, err)
		return ""
	}
	open = slices.DeleteFunc(open, func(t store.OwnedTask) bool { return t.State != protocol.TaskRunning })
	if len(open) > 1 {
		open = slices.DeleteFunc(open, func(t store.OwnedTask) bool { return !h.store.ToolOpen(t.ID) })
	}
	if len(open) != 1 || h.store.ToolSeen(open[0].ID) && !h.store.ToolOpen(open[0].ID) {
		return ""
	}
	return open[0].ID
}

// recordTurnScreens writes a "screen" event for each screen the message touched. A failure is logged: the screen itself is saved.
func (h *hub) recordTurnScreens(a store.AgentAuth, msg protocol.AgentMessage, id string, before []store.ScreenRow) {
	ids, how, _ := touchedScreens(msg, id, before)
	if len(ids) == 0 {
		return
	}
	task := h.writeTask(a.ID, msg.Task)
	if task == "" {
		return
	}
	now, err := h.store.Screens(a.ID)
	if err != nil {
		log.Printf("agent %s screens: %v", a.ID, err)
		return
	}
	own := h.store.ScreenOfTask(task) // a tab's own chat is already on that tab
	for _, id := range ids {
		spec := savedSpec(now, id)
		d, drafted, _ := h.store.DraftOf(a.ID, id)
		if drafted = drafted && msg.Type != "ui.part.put" && d.Chat == task && d.Spec != nil; drafted {
			spec = d.Spec
		}
		if id == own || spec == nil {
			continue
		}
		s := turnScreen{ID: id, How: how}
		if drafted {
			s.Draft, s.Hidden = "open", d.Place == "hidden"
		}
		json.Unmarshal(spec, &s)
		if err := h.record(a.OwnerID, task, "agent", protocol.EventScreen, s); err != nil {
			log.Printf("task %s screen %s: %v", task, id, err)
		}
	}
}

// withoutScreens drops "screen" events for a room member reading the owner's task: they cannot open the owner's screens.
func withoutScreens(events []protocol.Event) []protocol.Event {
	return slices.DeleteFunc(events, func(e protocol.Event) bool { return e.Type == protocol.EventScreen })
}

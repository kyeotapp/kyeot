package server

import (
	"errors"
	"log"
	"maps"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

// A task can be finished here while its agent still works on it: the person cancelled and the agent has not stopped yet, or
// someone wrote while a turn ran and the end that closed the task was for the words before. Events alone cannot tell such an end from
// an ordinary one, so these tasks stay "unsettled" for a while and askers counts them as running. Kept in memory: after a restart a
// tool call of the agent marks its task again. The methods expect h.mu.

// unsettledBusy is how long a finished task counts as running after the agent was seen at work in it, unless the agent ends it.
// An agent need not tell that it stopped after a cancel, so this must run out.
const unsettledBusy = 10 * time.Minute

// turnClosed is called when a task finishes. byAgent: the agent ended the turn itself, which settles it if only one message was in it.
func (h *hub) turnClosed(ownerID, taskID string, byAgent bool) {
	if byAgent {
		owner, others, err := h.store.TurnAskers(ownerID, taskID)
		if err != nil {
			log.Printf("task %s turn: %v", taskID, err)
		} else if owner+others <= 1 {
			delete(h.unsettled, taskID)
			return
		}
	}
	h.unsettle(taskID, h.grace)
}

func (h *hub) unsettle(taskID string, d time.Duration) {
	now := time.Now()
	maps.DeleteFunc(h.unsettled, func(_ string, until time.Time) bool { return !now.Before(until) })
	h.unsettled[taskID] = now.Add(d)
}

func (h *hub) isUnsettled(taskID string) bool { return time.Now().Before(h.unsettled[taskID]) }

// heardAfterEnd takes an agent's message for a finished task as a sign that it is still at work in it, or has now stopped.
func (h *hub) heardAfterEnd(taskID string, msg protocol.AgentMessage) {
	switch {
	case msg.Type == "draft", msg.Type == "approval", msg.Type == "tool" && msg.Phase == "started":
		h.unsettle(taskID, unsettledBusy)
	case msg.Type == "task.end" && time.Until(h.unsettled[taskID]) > h.grace: // may be the end of an earlier run, so not at once
		h.unsettle(taskID, h.grace)
	}
}

// unsettledTasks are the agent's finished tasks it may still work on.
func (h *hub) unsettledTasks(agentID string) (tasks []store.OwnedTask, err error) {
	for id := range h.unsettled {
		if !h.isUnsettled(id) {
			continue
		}
		t, err := h.store.Task(id)
		if errors.Is(err, store.ErrNotFound) { // deleted since
			continue
		}
		if err != nil {
			return nil, err
		}
		if t.AgentID == agentID && protocol.TaskFinished(t.State) {
			tasks = append(tasks, t)
		}
	}
	return tasks, nil
}

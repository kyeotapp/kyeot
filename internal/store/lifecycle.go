package store

import (
	"database/sql"
	"errors"
	"log"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// OpenTasks returns the agent's unfinished (running, waiting) tasks; the server closes them when the agent disconnects.
func (s *Store) OpenTasks(agentID string) ([]OwnedTask, error) {
	return s.openTasks(`AND agent_id = ?`, agentID)
}

// AllOpenTasks returns in-progress (running, waiting) tasks of all agents.
func (s *Store) AllOpenTasks() ([]OwnedTask, error) {
	return s.openTasks(``)
}

func (s *Store) openTasks(where string, args ...any) ([]OwnedTask, error) {
	rows, err := s.db.Query(`SELECT `+taskCols+` FROM tasks WHERE state IN (?, ?) `+where+` ORDER BY created_at`,
		append([]any{protocol.TaskRunning, protocol.TaskWaiting}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OwnedTask
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// LastEventID and LastEventSource skip "screen" events: the server writes those, sometimes by guessing the task, so they are no
// sign that the agent answered or is still at work.

// LastEventID is the task's last event number; 0 if none.
func (s *Store) LastEventID(taskID string) int64 {
	var id sql.NullInt64
	logLookup("LastEventID", s.db.QueryRow(`SELECT MAX(id) FROM events WHERE task_id = ? AND type <> 'screen'`, taskID).Scan(&id))
	return id.Int64
}

// LastEventSource is who left the task's last event (user, agent); empty if none.
func (s *Store) LastEventSource(taskID string) string {
	var src sql.NullString
	logLookup("LastEventSource", s.db.QueryRow(`SELECT source FROM events WHERE task_id = ? AND type <> 'screen' ORDER BY id DESC LIMIT 1`, taskID).Scan(&src))
	return src.String
}

// ParkedOnApproval tells whether the task's last event is the agent's approval request, still open: nothing has come since that could have
// put the agent back to work. A waiting state alone does not say so: a message leaves questions and requests without a refusal open.
func (s *Store) ParkedOnApproval(taskID string) bool {
	var n int
	return s.db.QueryRow(`SELECT 1 FROM events e WHERE e.id = ? AND e.type = 'approval' AND NOT `+approvalClosed, s.LastEventID(taskID)).Scan(&n) == nil
}

// UnansweredApprovals counts approvals in the task not yet answered, regardless of task state.
func (s *Store) UnansweredApprovals(taskID string) int {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM events e WHERE e.task_id = ? AND e.type = 'approval'
		AND NOT `+approvalClosed, taskID).Scan(&n)
	return n
}

// TaskApprovals lists the task's approvals not yet closed, regardless of task state.
func (s *Store) TaskApprovals(taskID string) ([]protocol.Event, error) {
	return queryEvents(s.db, `SELECT e.id, e.task_id, e.source, e.type, e.payload, e.created_at FROM events e
		WHERE e.task_id = ? AND e.type = 'approval' AND NOT `+approvalClosed+` ORDER BY e.id`, taskID)
}

// OpenApprovalIDs lists the ids of the task's approvals not yet closed, regardless of task state.
func (s *Store) OpenApprovalIDs(taskID string) ([]string, error) {
	rows, err := s.db.Query(`SELECT json_extract(e.payload, '$.id') FROM events e WHERE e.task_id = ? AND e.type = 'approval'
		AND NOT `+approvalClosed+` ORDER BY e.id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id sql.NullString
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id.String)
	}
	return ids, rows.Err()
}

// ToolOpen is whether the task's current turn has a tool call started and not completed.
func (s *Store) ToolOpen(taskID string) bool {
	var one int
	return s.db.QueryRow(`SELECT 1 FROM events e WHERE e.task_id = ? AND e.type = 'tool' AND json_extract(e.payload, '$.phase') = 'started'
		AND e.id > COALESCE((SELECT max(id) FROM events WHERE task_id = e.task_id AND type IN ('task.end', 'cancel')), 0)
		AND NOT EXISTS (SELECT 1 FROM events d WHERE d.task_id = e.task_id AND d.id > e.id AND d.type = 'tool'
			AND json_extract(d.payload, '$.phase') = 'completed' AND json_extract(d.payload, '$.call') = json_extract(e.payload, '$.call'))
		LIMIT 1`, taskID).Scan(&one) == nil
}

// ToolSeen is whether the task's current turn has any tool call.
func (s *Store) ToolSeen(taskID string) bool {
	var one int
	return s.db.QueryRow(`SELECT 1 FROM events WHERE task_id = ?1 AND type = 'tool'
		AND id > COALESCE((SELECT max(id) FROM events WHERE task_id = ?1 AND type IN ('task.end', 'cancel')), 0) LIMIT 1`, taskID).Scan(&one) == nil
}

// TurnAskers counts whose words the task's current turn answers: the owner's, and those of others (room guests).
// The turn starts at the message that reopened the task (sendMessage), not at task.end: a turn can end without one. Both are 0 for a task nobody wrote in, such as one the agent opened.
func (s *Store) TurnAskers(ownerID, taskID string) (owner, others int, err error) {
	err = s.db.QueryRow(`SELECT count(*) FILTER (WHERE by = ''), count(*) FILTER (WHERE by != '') FROM (
		SELECT COALESCE(json_extract(e.payload, '$.by'), '') AS by FROM events e JOIN tasks t ON t.id = e.task_id AND t.owner_id = ?1
		WHERE e.task_id = ?2 AND e.source = 'user' AND e.type IN ('task.start', 'user_message')
		AND e.id >= COALESCE((SELECT max(id) FROM events WHERE task_id = ?2 AND type = 'user_message' AND json_extract(payload, '$.reopened')), 0))`, ownerID, taskID).Scan(&owner, &others)
	return owner, others, err
}

// SameApprovalPending reports whether an unanswered approval with the same id and content already exists; filters approvals resent on reconnect.
func (s *Store) SameApprovalPending(taskID, id string, payload []byte) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM events e WHERE e.task_id = ? AND e.type = 'approval'
		AND json_extract(e.payload, '$.id') = ? AND e.payload = ? AND NOT `+approvalClosed, taskID, id, string(payload)).Scan(&n)
	return n > 0, err
}

// logLookup logs DB errors of lookups that return an empty value; a missing row is not an error.
func logLookup(what string, err error) {
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("store %s: %v", what, err)
	}
}

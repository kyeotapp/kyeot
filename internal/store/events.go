package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// FirstAgentText returns the task's first agent message and whether the user has already spoken.
func (s *Store) FirstAgentText(taskID string) (text string, userSpoke bool) {
	s.db.QueryRow(`SELECT json_extract(payload, '$.text') FROM events WHERE task_id = ? AND source = 'agent' AND type = 'message' ORDER BY id LIMIT 1`, taskID).Scan(&text)
	var one int
	userSpoke = s.db.QueryRow(`SELECT 1 FROM events WHERE task_id = ? AND source = 'user' LIMIT 1`, taskID).Scan(&one) == nil
	return text, userSpoke
}

// EventText returns an event's kind and text within a task. ok is false if none.
func (s *Store) EventText(taskID string, eventID int64) (typ, text string, ok bool) {
	var t sql.NullString
	err := s.db.QueryRow(`SELECT type, json_extract(payload, '$.text') FROM events WHERE id = ? AND task_id = ?`, eventID, taskID).Scan(&typ, &t)
	return typ, t.String, err == nil
}

// ReactionOn reports whether that reaction is currently on for the message. Reactions accumulate as on/off events and the last one wins.
func (s *Store) ReactionOn(taskID string, target int64, emoji string) bool {
	var on sql.NullBool
	s.db.QueryRow(`SELECT json_extract(payload, '$.on') FROM events
		WHERE task_id = ? AND type = 'reaction' AND json_extract(payload, '$.target') = ? AND json_extract(payload, '$.emoji') = ?
		ORDER BY id DESC LIMIT 1`, taskID, target, emoji).Scan(&on)
	return on.Valid && on.Bool
}

// LastUserEvent is the event number of the user's last message in that conversation; 0 if none.
func (s *Store) LastUserEvent(taskID string) int64 {
	var id int64
	s.db.QueryRow(`SELECT id FROM events WHERE task_id = ? AND type IN ('task.start', 'user_message') ORDER BY id DESC LIMIT 1`, taskID).Scan(&id)
	return id
}

const eventCols = `id, task_id, source, type, payload, created_at`

func scanEvent(row interface{ Scan(...any) error }) (protocol.Event, error) {
	var e protocol.Event
	var payload string
	err := row.Scan(&e.ID, &e.TaskID, &e.Source, &e.Type, &payload, &e.CreatedAt)
	e.Payload = json.RawMessage(payload)
	return e, err
}

func (s *Store) AddEvent(taskID, source, typ string, payload json.RawMessage) (protocol.Event, error) {
	e, _, err := s.AddEventWithState(taskID, source, typ, payload, "")
	return e, err
}

// AddEventWithState records an event and bumps the task time (not for a "screen" link: it is nothing new to read). If state is given, the task state is changed too and returned. One commit.
func (s *Store) AddEventWithState(taskID, source, typ string, payload json.RawMessage, state string) (protocol.Event, protocol.Task, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return protocol.Event{}, protocol.Task{}, err
	}
	defer tx.Rollback()
	t := now()
	res, err := tx.Exec(`INSERT INTO events (task_id, source, type, payload, created_at) VALUES (?, ?, ?, ?, ?)`,
		taskID, source, typ, string(payload), t)
	if err != nil {
		return protocol.Event{}, protocol.Task{}, err
	}
	if state == "" && typ == protocol.EventScreen {
		// no bump
	} else if state == "" {
		_, err = tx.Exec(`UPDATE tasks SET updated_at = ? WHERE id = ?`, t, taskID)
	} else {
		_, err = tx.Exec(`UPDATE tasks SET state = ?, updated_at = ? WHERE id = ?`, state, t, taskID)
	}
	if err != nil {
		return protocol.Event{}, protocol.Task{}, err
	}
	moved := state
	if state == "" && source == "agent" && typ == "message" { // one more answer in a finished conversation
		if err := tx.QueryRow(`SELECT state FROM tasks WHERE id = ? AND state IN ('done', 'failed')`, taskID).Scan(&moved); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return protocol.Event{}, protocol.Task{}, err
		}
	}
	if moved != "" {
		if err := inboxMoved(tx, taskID, moved, t); err != nil {
			return protocol.Event{}, protocol.Task{}, err
		}
	}
	id, _ := res.LastInsertId()
	e, err := scanEvent(tx.QueryRow(`SELECT `+eventCols+` FROM events WHERE id = ?`, id))
	if err != nil {
		return e, protocol.Task{}, err
	}
	var task OwnedTask
	if state != "" {
		if task, err = scanTask(tx.QueryRow(`SELECT `+taskCols+` FROM tasks WHERE id = ?`, taskID)); err != nil {
			return e, task.Task, err
		}
	}
	return e, task.Task, tx.Commit()
}

func queryEvents(db *sql.DB, q string, args ...any) ([]protocol.Event, error) {
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []protocol.Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SearchEvents searches my messages and agent replies, newest first, up to limit. Deleted conversations and unregistered agents are excluded.
func (s *Store) SearchEvents(ownerID, q string, limit int) ([]protocol.Event, error) {
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	return queryEvents(s.rdb, `SELECT e.id, e.task_id, e.source, e.type, e.payload, e.created_at
FROM events e JOIN tasks t ON t.id = e.task_id
WHERE t.owner_id = ? AND t.hidden_at IS NULL AND t.agent_id IN (SELECT id FROM agents WHERE removed_at IS NULL)
  AND e.type IN ('task.start', 'user_message', 'message')
  AND json_extract(e.payload, '$.text') LIKE ? ESCAPE '\'
ORDER BY e.id DESC LIMIT ?`, ownerID, like, limit)
}

func (s *Store) Events(taskID string) ([]protocol.Event, error) {
	return queryEvents(s.rdb, `SELECT `+eventCols+` FROM events WHERE task_id = ? ORDER BY id`, taskID)
}

// PendingApprovals returns approval requests not yet answered in waiting tasks the lists show.
func (s *Store) PendingApprovals(ownerID string) ([]protocol.Event, error) {
	return queryEvents(s.db, pendingApprovalsQuery+` AND t.hidden_at IS NULL`+pendingApprovalsOrder, ownerID)
}

// OpenApprovals is PendingApprovals with hidden tasks too (a screen chat's approval is answered in its sheet).
func (s *Store) OpenApprovals(ownerID string) ([]protocol.Event, error) {
	return queryEvents(s.db, pendingApprovalsQuery+pendingApprovalsOrder, ownerID)
}

const pendingApprovalsQuery = `
SELECT e.id, e.task_id, e.source, e.type, e.payload, e.created_at
FROM events e JOIN tasks t ON t.id = e.task_id
WHERE t.owner_id = ? AND e.type = 'approval' AND t.state = 'waiting'
  AND t.agent_id IN (SELECT id FROM agents WHERE removed_at IS NULL)
  AND NOT ` + approvalClosed

const pendingApprovalsOrder = `
ORDER BY e.id`

// approvalClosed: a later result, newer request or approval.closed with e's id closes e (ids can repeat in a task),
// and so does the end of the turn (task.end, cancel). The app's timeline.ts follows the same rule.
const approvalClosed = `EXISTS (
    SELECT 1 FROM events r
    WHERE r.task_id = e.task_id AND r.id > e.id AND (r.type IN ('task.end', 'cancel')
      OR (r.type IN ('approval_result', 'approval', 'approval.closed')
        AND json_extract(r.payload, '$.id') = json_extract(e.payload, '$.id'))))`

// LastAgentText is the text of the task's last agent message; empty string if none.
func (s *Store) LastAgentText(taskID string) string {
	var text sql.NullString
	logLookup("LastAgentText", s.db.QueryRow(`SELECT json_extract(payload, '$.text') FROM events WHERE task_id = ? AND source = 'agent' AND type = 'message' ORDER BY id DESC LIMIT 1`, taskID).Scan(&text))
	return text.String
}

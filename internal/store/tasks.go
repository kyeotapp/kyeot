package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

// TaskHidden reports whether the task is out of the lists (deleted by the user or started quiet).
func (s *Store) TaskHidden(taskID string) bool {
	var one int
	return s.db.QueryRow(`SELECT 1 FROM tasks WHERE id = ? AND hidden_at IS NOT NULL`, taskID).Scan(&one) == nil
}

// UnhideTask puts a quiet task back in the lists.
func (s *Store) UnhideTask(taskID string) error {
	_, err := s.db.Exec(`UPDATE tasks SET hidden_at = NULL WHERE id = ?`, taskID)
	return err
}

// HideTask removes the conversation from the list. History stays in the DB.
func (s *Store) HideTask(taskID string) error {
	if _, err := s.db.Exec(`UPDATE tasks SET hidden_at = ? WHERE id = ?`, now(), taskID); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM inbox WHERE task_id = ?`, taskID); err != nil {
		return err
	}
	if err := forgetReadMarks(s.db, ReadTask, taskID, ""); err != nil {
		return err
	}
	return forgetListTarget(s.db, ListTasks, taskID, "")
}

const taskCols = `id, agent_id, title, state, created_at, updated_at, owner_id, room_id, routine_id, asked_by, via`

func scanTask(row interface{ Scan(...any) error }, more ...any) (OwnedTask, error) {
	var t OwnedTask
	var via string
	err := row.Scan(append([]any{&t.ID, &t.AgentID, &t.Title, &t.State, &t.CreatedAt, &t.UpdatedAt, &t.OwnerID, &t.RoomID, &t.RoutineID, &t.AskedBy, &via}, more...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if err == nil && via != "" {
		t.Via = new(protocol.TaskVia)
		if json.Unmarshal([]byte(via), t.Via) != nil {
			t.Via = nil
		}
	}
	return t, err
}

// Empty fields of NewTask get defaults: a fresh ID, status running, time now.
type NewTask struct {
	ID, RoomID, RoutineID, RunID, State string
	AskedBy                             string // the room member, if the task was started by a member calling the owner's agent
	At                                  int64
	Hidden                              bool // quiet task: out of every list from the start
	Via                                 *protocol.TaskVia
	Idem                                *IdemClaim // the request's Idempotency-Key, marked done with the task in one transaction
}

func (s *Store) CreateTask(ownerID, agentID, title string, o NewTask) (OwnedTask, error) {
	if o.ID == "" {
		o.ID = uuid.NewString()
	}
	if o.State == "" {
		o.State = protocol.TaskRunning
	}
	if o.At == 0 {
		o.At = now()
	}
	var hidden any
	if o.Hidden {
		hidden = o.At
	}
	via := ""
	if o.Via != nil {
		b, _ := json.Marshal(o.Via)
		via = string(b)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return OwnedTask{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO tasks (id, owner_id, agent_id, title, state, created_at, updated_at, room_id, routine_id, run_id, asked_by, hidden_at, via)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.ID, ownerID, agentID, title, o.State, o.At, o.At, o.RoomID, o.RoutineID, o.RunID, o.AskedBy, hidden, via); err != nil {
		return OwnedTask{}, err
	}
	if err := markIdem(tx, o.Idem); err != nil {
		return OwnedTask{}, err
	}
	if err := tx.Commit(); err != nil {
		return OwnedTask{}, err
	}
	return s.Task(o.ID)
}

func (s *Store) RoutineRunExists(agentID, routineID, runID string) bool {
	var one int
	return s.db.QueryRow(`SELECT 1 FROM tasks WHERE agent_id = ? AND routine_id = ? AND run_id = ? AND run_id != ''`, agentID, routineID, runID).Scan(&one) == nil
}

// CreateRoutineRun inserts a routine run post and its first message in one transaction.
func (s *Store) CreateRoutineRun(ownerID, agentID, title string, o NewTask, payload json.RawMessage) (OwnedTask, protocol.Event, error) {
	o.ID = cmpOr(o.ID, uuid.NewString())
	tx, err := s.db.Begin()
	if err != nil {
		return OwnedTask{}, protocol.Event{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO tasks (id, owner_id, agent_id, title, state, created_at, updated_at, room_id, routine_id, run_id, asked_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.ID, ownerID, agentID, title, o.State, o.At, o.At, o.RoomID, o.RoutineID, o.RunID, o.AskedBy); err != nil {
		return OwnedTask{}, protocol.Event{}, err
	}
	t := now()
	res, err := tx.Exec(`INSERT INTO events (task_id, source, type, payload, created_at) VALUES (?, 'agent', 'message', ?, ?)`, o.ID, string(payload), t)
	if err != nil {
		return OwnedTask{}, protocol.Event{}, err
	}
	if _, err := tx.Exec(`UPDATE tasks SET updated_at = ? WHERE id = ?`, t, o.ID); err != nil {
		return OwnedTask{}, protocol.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return OwnedTask{}, protocol.Event{}, err
	}
	id, _ := res.LastInsertId()
	e, err := scanEvent(s.db.QueryRow(`SELECT `+eventCols+` FROM events WHERE id = ?`, id))
	if err != nil {
		return OwnedTask{}, e, err
	}
	task, err := s.Task(o.ID)
	return task, e, err
}

func cmpOr(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

// Room feed: tasks posted directly to the room plus runs of routines registered to the room. Args: owner, room id, room agent, room id.
const roomFeed = `owner_id = ? AND hidden_at IS NULL AND (room_id = ? OR (agent_id = ? AND routine_id != '' AND routine_id IN (SELECT routine_id FROM room_routines WHERE room_id = ?)))`

// liveRoom excludes rooms of unregistered agents and revoked users.
const liveRoom = `agent_id IN (SELECT id FROM agents WHERE removed_at IS NULL)
	AND owner_id NOT IN (SELECT id FROM owners WHERE revoked_at IS NOT NULL)`

func (s *Store) Task(id string) (OwnedTask, error) {
	return scanTask(s.db.QueryRow(`SELECT `+taskCols+` FROM tasks WHERE id = ?`, id))
}

func (s *Store) Tasks(ownerID, agentID string) ([]protocol.Task, error) {
	q := `SELECT ` + taskCols + ` FROM tasks WHERE owner_id = ? AND hidden_at IS NULL AND agent_id IN (SELECT id FROM agents WHERE removed_at IS NULL)`
	args := []any{ownerID}
	if agentID != "" {
		q += ` AND agent_id = ?`
		args = append(args, agentID)
	}
	rows, err := s.rdb.Query(q+` ORDER BY updated_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []protocol.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t.Task)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	prefs, err := s.listPrefMap(ownerID, ListTasks)
	if err != nil {
		return nil, err
	}
	for i := range out {
		p := prefs[out[i].ID]
		out[i].Pinned, out[i].GroupID = p.Pinned, p.GroupID
	}
	return out, nil
}

// Who set the title: first message (auto), agent (agent), user (user)
const (
	TitleAuto  = "auto"
	TitleAgent = "agent"
	TitleUser  = "user"
)

// SetTaskTitle changes the title and reports whether it changed. An agent cannot overwrite a user-set title, and deleted conversations are not changed.
func (s *Store) SetTaskTitle(id, title, source string) (bool, error) {
	q := `UPDATE tasks SET title = ?, title_source = ? WHERE id = ? AND hidden_at IS NULL AND (title != ? OR title_source != ?)`
	if source != TitleUser {
		q += ` AND title_source != 'user'`
	}
	res, err := s.db.Exec(q, title, source, id, title, source)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// TitleSource is who set the title; empty string if the conversation does not exist.
func (s *Store) TitleSource(id string) string {
	var src string
	s.db.QueryRow(`SELECT title_source FROM tasks WHERE id = ?`, id).Scan(&src)
	return src
}

func (s *Store) SetTaskState(id, state string) (protocol.Task, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return protocol.Task{}, err
	}
	defer tx.Rollback()
	at := now()
	if _, err := tx.Exec(`UPDATE tasks SET state = ?, updated_at = ? WHERE id = ?`, state, at, id); err != nil {
		return protocol.Task{}, err
	}
	if err := inboxMoved(tx, id, state, at); err != nil {
		return protocol.Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return protocol.Task{}, err
	}
	t, err := s.Task(id)
	return t.Task, err
}

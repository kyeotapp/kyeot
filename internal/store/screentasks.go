package store

import (
	"database/sql"
	"errors"
)

// ScreenTask is the conversation tied to one agent screen (ui.chat).
type ScreenTask struct {
	ScreenID string
	TaskID   string
}

// ScreenTaskOf is the conversation tied to the screen, or "" if there is none yet.
func (s *Store) ScreenTaskOf(ownerID, agentID, screenID string) string {
	var id string
	s.db.QueryRow(`SELECT task_id FROM screen_tasks WHERE owner_id = ? AND agent_id = ? AND screen_id = ?`, ownerID, agentID, screenID).Scan(&id)
	return id
}

// ScreenOfTask is the screen the conversation is tied to, or "" for an ordinary conversation.
func (s *Store) ScreenOfTask(taskID string) string {
	var id string
	s.db.QueryRow(`SELECT screen_id FROM screen_tasks WHERE task_id = ?`, taskID).Scan(&id)
	return id
}

// ScreenTasks lists the agent's screen conversations.
func (s *Store) ScreenTasks(ownerID, agentID string) ([]ScreenTask, error) {
	rows, err := s.db.Query(`SELECT screen_id, task_id FROM screen_tasks WHERE owner_id = ? AND agent_id = ? ORDER BY created_at`, ownerID, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScreenTask{}
	for rows.Next() {
		var t ScreenTask
		if err := rows.Scan(&t.ScreenID, &t.TaskID); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TieScreenTask ties a task to the screen.
func (s *Store) TieScreenTask(ownerID, agentID, screenID, taskID string) error {
	_, err := s.db.Exec(`INSERT INTO screen_tasks (owner_id, agent_id, screen_id, task_id, created_at) VALUES (?, ?, ?, ?, ?)`, ownerID, agentID, screenID, taskID, now())
	return err
}

// DeleteScreenTask deletes the screen's conversation with its events. Returns the task id ("" if none) and its attachment ids.
func (s *Store) DeleteScreenTask(ownerID, agentID, screenID string) (task string, files []string, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRow(`SELECT task_id FROM screen_tasks WHERE owner_id = ? AND agent_id = ? AND screen_id = ?`, ownerID, agentID, screenID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	rows, err := tx.Query(`SELECT id FROM uploads WHERE task_id = ?`, id)
	if err != nil {
		return "", nil, err
	}
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			rows.Close()
			return "", nil, err
		}
		files = append(files, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", nil, err
	}
	for _, q := range []string{
		`DELETE FROM screen_tasks WHERE task_id = ?`,
		`DELETE FROM uploads WHERE task_id = ?`,
		`DELETE FROM events WHERE task_id = ?`,
		`DELETE FROM note_grants WHERE task_id = ?`,
		`DELETE FROM list_prefs WHERE kind = '` + ListTasks + `' AND target_id = ?`,
		`DELETE FROM read_marks WHERE kind = '` + ReadTask + `' AND target_id = ?`,
		`DELETE FROM tasks WHERE id = ?`,
	} {
		if _, err := tx.Exec(q, id); err != nil {
			return "", nil, err
		}
	}
	return id, files, tx.Commit()
}

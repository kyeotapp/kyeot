package store

import (
	"database/sql"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// InboxKeep is how long an answer stays in the inbox after it was read or removed. Unread ones stay.
const InboxKeep = 30 * 24 * time.Hour

// InboxSeen says a person has seen a conversation up to At (its updatedAt).
type InboxSeen struct {
	ID string `json:"id"`
	At int64  `json:"at"`
}

// inboxTask: conversations whose answers go to the inbox. Room posts, routine runs and hidden tasks do not.
const inboxTask = `t.room_id = '' AND t.routine_id = '' AND t.hidden_at IS NULL`

// lastSpoke is up to where a conversation counts as seen at least: the person's own last event.
// The millisecond before it: an agent can answer within the same one, a person cannot.
const lastSpoke = `coalesce((SELECT max(created_at) - 1 FROM events WHERE task_id = t.id AND source = 'user'), 0)`

// inboxAnswer puts the task's answer at time ?2 in its owner's inbox as unread, also when it had been removed.
const inboxAnswer = `INSERT INTO inbox (owner_id, task_id, at, seen_at)
	SELECT t.owner_id, t.id, ?2, min(` + lastSpoke + `, ?2 - 1) FROM tasks t WHERE t.id = ?1 AND ` + inboxTask + `
	ON CONFLICT (owner_id, task_id) DO UPDATE SET at = excluded.at, seen_at = min(max(seen_at, excluded.seen_at), excluded.at - 1), removed = 0`

// inboxStopped: the person stopped the conversation, so everything before is seen.
const inboxStopped = `UPDATE inbox SET read_at = CASE WHEN at > seen_at THEN ?2 ELSE read_at END, seen_at = max(seen_at, ?2) WHERE task_id = ?1`

// inboxReopened: it runs again, so everything before the person's last words is seen. An approval that expired also gets here, without words.
const inboxReopened = `UPDATE inbox SET read_at = CASE WHEN inbox.at > seen_at AND inbox.at <= s.spoke THEN ?2 ELSE read_at END, seen_at = max(seen_at, s.spoke)
	FROM (SELECT t.id, ` + lastSpoke + ` AS spoke FROM tasks t WHERE t.id = ?1) s WHERE inbox.task_id = s.id`

// inboxBackfill gives the conversations finished before this table existed a row, as unread: the phones know which were read and report it.
// Only on the way to inboxSince: later a missing row means it was read long ago.
const inboxSince = 27
const inboxBackfill = `INSERT OR IGNORE INTO inbox (owner_id, task_id, at, seen_at)
	SELECT t.owner_id, t.id, t.updated_at, min(` + lastSpoke + `, t.updated_at - 1) FROM tasks t
	WHERE t.state IN ('done', 'failed') AND t.updated_at > ? AND ` + inboxTask

// inboxMoved keeps the inbox in step with a task state change, in the same transaction.
func inboxMoved(tx dbtx, taskID, state string, at int64) error {
	q := inboxStopped
	switch state {
	case protocol.TaskRunning:
		q = inboxReopened
	case protocol.TaskDone, protocol.TaskFailed:
		q = inboxAnswer
	case protocol.TaskWaiting: // approvals have their own list
		return nil
	}
	_, err := tx.Exec(q, taskID, at)
	return err
}

// InboxHolds reports whether the conversation is in its owner's inbox.
func (s *Store) InboxHolds(taskID string) bool {
	var one int
	return s.db.QueryRow(`SELECT 1 FROM inbox WHERE task_id = ?`, taskID).Scan(&one) == nil
}

const inboxList = `SELECT t.id, t.agent_id, t.title, t.state, i.at, i.at > i.seen_at,
	CASE WHEN i.at > i.seen_at THEN (SELECT count(*) FROM events e WHERE e.task_id = t.id AND e.type = 'message' AND e.source = 'agent' AND e.created_at > i.seen_at) ELSE 0 END
	FROM inbox i JOIN tasks t ON t.id = i.task_id
	WHERE i.owner_id = ? AND i.at > 0 AND i.removed = 0 AND ` + inboxTask + ` AND t.agent_id IN (SELECT id FROM agents WHERE removed_at IS NULL)`

// Inbox is every unread answer (only on the first page, before zero) and one page of read ones, both newest first.
func (s *Store) Inbox(ownerID string, before InboxSeen, limit int) (protocol.Inbox, error) {
	box := protocol.Inbox{Unread: []protocol.InboxItem{}, Read: []protocol.InboxItem{}}
	tx, err := s.rdb.Begin() // both lists from one moment
	if err != nil {
		return box, err
	}
	defer tx.Rollback()
	const newest = ` ORDER BY i.at DESC, t.id DESC`
	if before.At == 0 {
		if box.Unread, err = inboxItems(tx, inboxList+` AND i.at > i.seen_at`+newest, ownerID); err != nil {
			return box, err
		}
		box.Read, err = inboxItems(tx, inboxList+` AND i.at <= i.seen_at`+newest+` LIMIT ?`, ownerID, limit+1)
	} else {
		box.Read, err = inboxItems(tx, inboxList+` AND i.at <= i.seen_at AND (i.at, t.id) < (?, ?)`+newest+` LIMIT ?`, ownerID, before.At, before.ID, limit+1)
	}
	if len(box.Read) > limit {
		box.Read, box.More = box.Read[:limit], true
	}
	return box, err
}

func inboxItems(tx *sql.Tx, q string, args ...any) ([]protocol.InboxItem, error) {
	rows, err := tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []protocol.InboxItem{}
	for rows.Next() {
		var i protocol.InboxItem
		if err := rows.Scan(&i.ID, &i.AgentID, &i.Title, &i.State, &i.At, &i.Unread, &i.Count); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// ReadInbox marks that person's conversations seen up to each At and reports whether anything changed. An answer after At stays unread.
// A read row keeps its first read time. A running conversation without a row gets one, so what was seen of it is not counted later.
func (s *Store) ReadInbox(ownerID string, items []InboxSeen) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	t, changed := now(), false
	for _, i := range items {
		res, err := tx.Exec(`INSERT INTO inbox (owner_id, task_id, at, seen_at, read_at)
			SELECT t.owner_id, t.id, 0, ?3, ?4 FROM tasks t WHERE t.id = ?2 AND t.owner_id = ?1 AND `+inboxTask+`
			ON CONFLICT (owner_id, task_id) DO UPDATE SET seen_at = excluded.seen_at, read_at = excluded.read_at
				WHERE excluded.seen_at > seen_at AND (at = 0 OR at > seen_at)`, ownerID, i.ID, i.At, t)
		if err != nil {
			return false, err
		}
		n, _ := res.RowsAffected()
		changed = changed || n > 0
	}
	return changed, tx.Commit()
}

// RemoveInbox takes the conversation out of that person's inbox unless an answer came after at. The conversation itself stays.
func (s *Store) RemoveInbox(ownerID, taskID string, at int64) (bool, error) {
	t := now()
	res, err := s.db.Exec(`UPDATE inbox SET removed = 1, read_at = ?1, seen_at = max(seen_at, at)
		WHERE owner_id = ?2 AND task_id = ?3 AND removed = 0 AND at > 0 AND at <= ?4`, t, ownerID, taskID, at)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// PurgeInbox forgets answers read or removed before cut. The conversations stay.
func (s *Store) PurgeInbox(cut int64) error {
	_, err := s.db.Exec(`DELETE FROM inbox WHERE at <= seen_at AND read_at < ?`, cut)
	return err
}

package store

import (
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// ReadMarkKeep is how long a conversation's read mark stays, longer while it waits for an approval. Room marks stay as long as the room.
const ReadMarkKeep = 30 * 24 * time.Hour

const (
	ReadRoom = "room"
	ReadTask = "task"
)

func ReadKindOK(kind string) bool { return kind == ReadRoom || kind == ReadTask }

// ReadMarks is how far a person has seen each room and conversation (unix ms).
type ReadMarks struct {
	Rooms map[string]int64 `json:"rooms"`
	Tasks map[string]int64 `json:"tasks"`
}

// readTargets is everything person ?1 may mark: own rooms, joined rooms, own conversations. Reading and writing both go through it.
// since counts as seen without a mark: when the room was made or joined.
const readTargets = `SELECT '` + ReadRoom + `' AS kind, id, created_at AS since FROM rooms WHERE owner_id = ?1 AND ` + liveRoom + `
	UNION ALL SELECT '` + ReadRoom + `', room_id, joined_at FROM room_members WHERE owner_id = ?1 AND room_id IN (SELECT id FROM rooms WHERE ` + liveRoom + `)
	UNION ALL SELECT '` + ReadTask + `', id, 0 FROM tasks WHERE owner_id = ?1 AND hidden_at IS NULL AND agent_id IN (SELECT id FROM agents WHERE removed_at IS NULL)`

// waitingTasks keep their marks: they stay unread in the app until seen, however old.
const waitingTasks = `(SELECT id FROM tasks WHERE state = '` + protocol.TaskWaiting + `')`

// ReadMarks lists every room that person sees and the conversations they marked.
func (s *Store) ReadMarks(ownerID string) (ReadMarks, error) {
	out := ReadMarks{Rooms: map[string]int64{}, Tasks: map[string]int64{}}
	rows, err := s.rdb.Query(`SELECT t.kind, t.id, max(t.since, coalesce(m.seen_at, 0)) FROM (`+readTargets+`) t
		LEFT JOIN read_marks m ON m.owner_id = ?1 AND m.kind = t.kind AND m.target_id = t.id
		WHERE t.kind = '`+ReadRoom+`' OR m.seen_at IS NOT NULL`, ownerID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, id string
		var at int64
		if err := rows.Scan(&kind, &id, &at); err != nil {
			return out, err
		}
		if kind == ReadRoom {
			out.Rooms[id] = at
		} else {
			out.Tasks[id] = at
		}
	}
	return out, rows.Err()
}

// MarkRead keeps the later time of each mark and returns the ones that moved. Times ahead of the server's clock become now.
// Targets that person may not mark, and conversation marks already past ReadMarkKeep, are skipped without an error.
func (s *Store) MarkRead(ownerID string, items []protocol.ReadMark) ([]protocol.ReadMark, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t := now()
	cut := t - ReadMarkKeep.Milliseconds()
	var moved []protocol.ReadMark
	for _, i := range items {
		i.At = min(i.At, t)
		res, err := tx.Exec(`INSERT INTO read_marks (owner_id, kind, target_id, seen_at)
			SELECT ?1, t.kind, t.id, ?4 FROM (`+readTargets+`) t WHERE t.kind = ?2 AND t.id = ?3 AND ?4 > t.since
				AND (t.kind = '`+ReadRoom+`' OR ?4 >= ?5 OR t.id IN `+waitingTasks+`)
			ON CONFLICT (owner_id, kind, target_id) DO UPDATE SET seen_at = excluded.seen_at WHERE excluded.seen_at > seen_at`,
			ownerID, i.Kind, i.ID, i.At, cut)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			moved = append(moved, i)
		}
	}
	return moved, tx.Commit()
}

// PurgeReadMarks forgets conversation marks older than cut, except of waiting ones.
func (s *Store) PurgeReadMarks(cut int64) error {
	_, err := s.db.Exec(`DELETE FROM read_marks WHERE kind = '`+ReadTask+`' AND seen_at < ? AND target_id NOT IN `+waitingTasks, cut)
	return err
}

// forgetReadMarks removes everyone's marks of a target that is gone; only that person's if owner is given.
func forgetReadMarks(db dbtx, kind, id, owner string) error {
	_, err := db.Exec(`DELETE FROM read_marks WHERE kind = ?1 AND target_id = ?2 AND (?3 = '' OR owner_id = ?3)`, kind, id, owner)
	return err
}

package store

import (
	"encoding/json"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// RemovedKeep is how long an unlinked agent stays restorable before PurgeRemovedAgents deletes it.
const RemovedKeep = 30 * 24 * time.Hour

// RemovedAgent is an unlinked agent still inside RemovedKeep.
type RemovedAgent struct {
	protocol.Agent
	RemovedAt int64 `json:"removedAt"`
	PurgeAt   int64 `json:"purgeAt"`
	Tasks     int   `json:"tasks"` // the owner's conversations with it
}

const liveOwner = `owner_id IN (SELECT id FROM owners WHERE revoked_at IS NULL)`

// RemovedAgents lists that owner's unlinked agents, newest first. A revoked owner has none.
func (s *Store) RemovedAgents(ownerID string) ([]RemovedAgent, error) {
	rows, err := s.db.Query(`SELECT `+agentCols+`, removed_at,
		(SELECT COUNT(*) FROM tasks t WHERE t.agent_id = agents.id AND t.owner_id = agents.owner_id AND t.hidden_at IS NULL)
		FROM agents WHERE owner_id = ? AND removed_at IS NOT NULL AND `+liveOwner+` ORDER BY removed_at DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RemovedAgent{}
	for rows.Next() {
		var r RemovedAgent
		var info, features string
		if err := rows.Scan(&r.ID, &r.Name, &r.State, &r.LastSeen, &r.Avatar, &info, &features, &r.RemovedAt, &r.Tasks); err != nil {
			return nil, err
		}
		if features != "" {
			json.Unmarshal([]byte(features), &r.Features)
		}
		if info != "" {
			var i protocol.AgentInfo
			if json.Unmarshal([]byte(info), &i) == nil {
				r.Info = &i
			}
		}
		r.PurgeAt = r.RemovedAt + RemovedKeep.Milliseconds()
		out = append(out, r)
	}
	return out, rows.Err()
}

// RemovedAgentOwnedBy reports whether the agent is that owner's unlinked agent and the owner is not revoked.
func (s *Store) RemovedAgentOwnedBy(agentID, ownerID string) bool {
	var one int
	return s.db.QueryRow(`SELECT 1 FROM agents WHERE id = ? AND owner_id = ? AND removed_at IS NOT NULL AND `+liveOwner, agentID, ownerID).Scan(&one) == nil
}

// PurgedAgents is what PurgeRemovedAgents deleted that the caller must clean up after commit.
type PurgedAgents struct {
	Agents  []string
	Uploads []string // attachments to delete from disk
}

// PurgeRemovedAgents deletes agents unlinked before the cutoff (unix ms) with their tasks, rooms, screens, data and routines.
func (s *Store) PurgeRemovedAgents(before int64) (PurgedAgents, error) {
	return s.purgeAgents(`SELECT id FROM agents WHERE removed_at IS NOT NULL AND removed_at < ?`, before)
}

// PurgeRemovedAgent deletes that owner's unlinked agent now, the same way PurgeRemovedAgents does. ErrNotFound if it is not one.
func (s *Store) PurgeRemovedAgent(ownerID, agentID string) (PurgedAgents, error) {
	p, err := s.purgeAgents(`SELECT id FROM agents WHERE id = ? AND owner_id = ? AND removed_at IS NOT NULL AND `+liveOwner, agentID, ownerID)
	if err == nil && len(p.Agents) == 0 {
		return p, ErrNotFound
	}
	return p, err
}

// purgeAgents deletes the agents the query picks, inside one transaction so a restore cannot slip in between.
func (s *Store) purgeAgents(pick string, args ...any) (PurgedAgents, error) {
	var p PurgedAgents
	tx, err := s.db.Begin()
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(pick, args...)
	if err != nil {
		return p, err
	}
	ids, err := scanStrings(rows)
	if err != nil || len(ids) == 0 {
		return p, err
	}
	for _, id := range ids {
		up, err := tx.Query(`SELECT id FROM uploads WHERE task_id IN `+agentTasks+` OR room_message_id IN `+agentTalk, id)
		if err != nil {
			return p, err
		}
		files, err := scanStrings(up)
		if err != nil {
			return p, err
		}
		p.Uploads = append(p.Uploads, files...)
		for _, q := range purgeAgent {
			if _, err := tx.Exec(q, id); err != nil {
				return p, err
			}
		}
		p.Agents = append(p.Agents, id)
	}
	return p, tx.Commit()
}

const (
	agentRooms = `(SELECT id FROM rooms WHERE agent_id = ?1)`
	agentTasks = `(SELECT id FROM tasks WHERE agent_id = ?1 OR room_id IN ` + agentRooms + `)`
	agentTalk  = `(SELECT id FROM room_messages WHERE room_id IN ` + agentRooms + `)`
)

// purgeAgent deletes one agent (?1) and everything hanging off it, in an order where the subqueries still find their rows.
var purgeAgent = []string{
	`DELETE FROM screen_tasks WHERE agent_id = ?1`,
	`DELETE FROM uploads WHERE task_id IN ` + agentTasks + ` OR room_message_id IN ` + agentTalk,
	`DELETE FROM room_message_reactions WHERE message_id IN ` + agentTalk,
	`DELETE FROM events WHERE task_id IN ` + agentTasks,
	`DELETE FROM note_grants WHERE agent_id = ?1 OR task_id IN ` + agentTasks,
	`DELETE FROM list_prefs WHERE (kind = '` + ListTasks + `' AND target_id IN ` + agentTasks + `) OR (kind = '` + ListRooms + `' AND target_id IN ` + agentRooms + `)`,
	`DELETE FROM inbox WHERE task_id IN ` + agentTasks,
	`DELETE FROM read_marks WHERE (kind = '` + ReadTask + `' AND target_id IN ` + agentTasks + `) OR (kind = '` + ReadRoom + `' AND target_id IN ` + agentRooms + `)`,
	`DELETE FROM tasks WHERE id IN ` + agentTasks,
	`DELETE FROM room_members WHERE room_id IN ` + agentRooms,
	`DELETE FROM room_reports WHERE room_id IN ` + agentRooms,
	`DELETE FROM room_messages WHERE room_id IN ` + agentRooms,
	`DELETE FROM room_routines WHERE room_id IN ` + agentRooms,
	`DELETE FROM rooms WHERE agent_id = ?1`,
	`DELETE FROM ui_screens WHERE agent_id = ?1`,
	`DELETE FROM ui_parts WHERE agent_id = ?1`,
	`DELETE FROM ui_layouts WHERE agent_id = ?1`,
	`DELETE FROM ui_data WHERE agent_id = ?1`,
	`DELETE FROM list_marks WHERE agent_id = ?1`,
	`DELETE FROM user_rows WHERE agent_id = ?1`,
	`DELETE FROM note_digests WHERE agent_id = ?1`,
	`DELETE FROM note_lists WHERE agent_id = ?1`,
	`DELETE FROM ui_drafts WHERE agent_id = ?1`,
	`DELETE FROM agent_routines WHERE agent_id = ?1`,
	`DELETE FROM routine_history WHERE agent_id = ?1`,
	`DELETE FROM push_mutes WHERE agent_id = ?1`,
	`DELETE FROM agents WHERE id = ?1`,
}

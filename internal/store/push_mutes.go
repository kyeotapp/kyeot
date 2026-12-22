package store

import (
	"slices"
	"strings"
	"time"
)

// Push mute kinds: what a person can turn off per agent.
const (
	MuteAnswer   = "answer"   // task.done, task.failed
	MuteApproval = "approval" // approval
	MuteRoutine  = "routine"  // routine, routine.failed
)

var MuteKinds = []string{MuteAnswer, MuteApproval, MuteRoutine}

// PushMute is one person's push choice for one agent. Off silences the agent whatever Kinds holds, so turning it back on restores the kinds.
type PushMute struct {
	Off   bool     `json:"off"`
	Kinds []string `json:"kinds"`
}

// PushMutes is that person's choices by agent id, only for agents they can still mute. Agents with every push on are absent.
func (s *Store) PushMutes(ownerID string) (map[string]PushMute, error) {
	rows, err := s.db.Query(`SELECT agent_id, off, kinds FROM push_mutes WHERE owner_id = ?1 AND agent_id IN (`+mutable+`)`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]PushMute{}
	for rows.Next() {
		var id, kinds string
		var m PushMute
		if err := rows.Scan(&id, &m.Off, &kinds); err != nil {
			return nil, err
		}
		m.Kinds = splitKinds(kinds)
		out[id] = m
	}
	return out, rows.Err()
}

// SetPushMute stores the choice; all on removes the row. Kinds must be from MuteKinds (the caller checks).
func (s *Store) SetPushMute(ownerID, agentID string, m PushMute) error {
	kinds := slices.Clone(m.Kinds)
	slices.Sort(kinds)
	kinds = slices.Compact(kinds)
	if !m.Off && len(kinds) == 0 {
		_, err := s.db.Exec(`DELETE FROM push_mutes WHERE owner_id = ? AND agent_id = ?`, ownerID, agentID)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO push_mutes (owner_id, agent_id, off, kinds, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (owner_id, agent_id) DO UPDATE SET off = excluded.off, kinds = excluded.kinds, updated_at = excluded.updated_at`,
		ownerID, agentID, m.Off, strings.Join(kinds, ","), time.Now().UnixMilli())
	return err
}

// PushMuted reports whether that person turned off this kind (a MuteKinds value) from that agent. Errors count as not muted, so a push is never lost to a read failure.
func (s *Store) PushMuted(ownerID, agentID, kind string) bool {
	var off bool
	var kinds string
	if err := s.db.QueryRow(`SELECT off, kinds FROM push_mutes WHERE owner_id = ? AND agent_id = ?`, ownerID, agentID).Scan(&off, &kinds); err != nil {
		return false
	}
	return off || slices.Contains(splitKinds(kinds), kind)
}

// CanMuteAgent: the person's own live agent, or the agent of a room they are a member of.
func (s *Store) CanMuteAgent(ownerID, agentID string) bool {
	var one int
	err := s.db.QueryRow(`SELECT 1 WHERE ?2 IN (`+mutable+`)`, ownerID, agentID).Scan(&one)
	return err == nil
}

// mutable lists the agents person ?1 may mute: own live agents and live agents of rooms they are a member of.
const mutable = `SELECT id FROM agents WHERE owner_id = ?1 AND removed_at IS NULL
	UNION SELECT r.agent_id FROM rooms r JOIN room_members m ON m.room_id = r.id JOIN agents a ON a.id = r.agent_id AND a.removed_at IS NULL WHERE m.owner_id = ?1`

func splitKinds(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

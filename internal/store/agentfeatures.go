package store

import (
	"encoding/json"
	"slices"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// AddAgentFeatures adds inferred features; true if changed. A learned feature is never removed.
func (s *Store) AddAgentFeatures(agentID string, feats ...string) (changed bool, agent protocol.Agent, err error) {
	agent, err = s.Agent(agentID)
	if err != nil {
		return false, agent, err
	}
	next := slices.Clone(agent.Features)
	for _, f := range feats {
		if f != "" && !slices.Contains(next, f) {
			next = append(next, f)
		}
	}
	if len(next) == len(agent.Features) {
		return false, agent, nil
	}
	slices.Sort(next)
	b, _ := json.Marshal(next)
	if _, err := s.db.Exec(`UPDATE agents SET features = ? WHERE id = ?`, string(b), agentID); err != nil {
		return false, agent, err
	}
	agent.Features = next
	return true, agent, nil
}

// LearnedRoutine is a routine learned from routine.run; used to attach routines of agents that send no report to a room.
type LearnedRoutine struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	LastRunAt int64  `json:"lastRunAt"`
}

func (s *Store) LearnRoutine(agentID, routineID, name string, at int64) error {
	if name == "" {
		name = routineID
	}
	_, err := s.db.Exec(`INSERT INTO agent_routines (agent_id, routine_id, name, last_run_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(agent_id, routine_id) DO UPDATE SET name = excluded.name, last_run_at = max(last_run_at, excluded.last_run_at)`,
		agentID, routineID, name, at)
	return err
}

// RoutineOutcome remembers whether the routine's latest run failed; true if this run turned it from working (or never run) to failing.
// A run older than the remembered one changes nothing. The routine must be learned first.
func (s *Store) RoutineOutcome(agentID, routineID string, at int64, failed bool) (startedFailing bool, err error) {
	at = min(at, now()) // an agent clock ahead of ours must not block later runs
	var failing bool
	var last int64
	if err := s.db.QueryRow(`SELECT failing, outcome_at FROM agent_routines WHERE agent_id = ? AND routine_id = ?`, agentID, routineID).Scan(&failing, &last); err != nil {
		return false, err
	}
	if at < last {
		return false, nil
	}
	_, err = s.db.Exec(`UPDATE agent_routines SET failing = ?, outcome_at = ? WHERE agent_id = ? AND routine_id = ?`, failed, at, agentID, routineID)
	return failed && !failing, err
}

// LearnedRoutines returns routines, most recently run first.
func (s *Store) LearnedRoutines(agentID string) ([]LearnedRoutine, error) {
	rows, err := s.db.Query(`SELECT routine_id, name, last_run_at FROM agent_routines WHERE agent_id = ? ORDER BY last_run_at DESC, routine_id`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LearnedRoutine{}
	for rows.Next() {
		var r LearnedRoutine
		if err := rows.Scan(&r.ID, &r.Name, &r.LastRunAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

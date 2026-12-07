package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/kyeotapp/kyeot/internal/protocol"
)

func (s *Store) CreateAgent(ownerID, name string) (protocol.Agent, string, error) {
	buf := make([]byte, 32)
	rand.Read(buf)
	token := base64.RawURLEncoding.EncodeToString(buf)
	id := uuid.NewString()
	_, err := s.db.Exec(`INSERT INTO agents (id, owner_id, name, token_hash, created_at, avatar) VALUES (?, ?, ?, ?, ?, ?)`,
		id, ownerID, name, hashToken(token), now(), NewAgentAvatar(id))
	if err != nil {
		return protocol.Agent{}, "", err
	}
	agent, err := s.Agent(id)
	return agent, token, err
}

func (s *Store) SetAvatar(agentID, avatar string) (protocol.Agent, error) {
	if _, err := s.db.Exec(`UPDATE agents SET avatar = ? WHERE id = ?`, avatar, agentID); err != nil {
		return protocol.Agent{}, err
	}
	return s.Agent(agentID)
}

func (s *Store) RenameAgent(agentID, name string) (protocol.Agent, error) {
	if _, err := s.db.Exec(`UPDATE agents SET name = ? WHERE id = ? AND removed_at IS NULL`, name, agentID); err != nil {
		return protocol.Agent{}, err
	}
	return s.Agent(agentID)
}

// UnlinkAgent unregisters the connection: invalidates the token and removes it from the list. Conversation history stays in the DB.
func (s *Store) UnlinkAgent(agentID string) error {
	_, err := s.db.Exec(`UPDATE agents SET removed_at = ?, state = 'offline', token_hash = 'unlinked:' || id WHERE id = ?`, now(), agentID)
	return err
}

// RestoreAgent brings an unlinked agent of that owner back with a new token. ErrNotFound if it is not that owner's unlinked agent or the owner is revoked.
func (s *Store) RestoreAgent(ownerID, agentID string) (string, error) {
	buf := make([]byte, 32)
	rand.Read(buf)
	token := base64.RawURLEncoding.EncodeToString(buf)
	res, err := s.db.Exec(`UPDATE agents SET removed_at = NULL, state = 'offline', token_hash = ?
		WHERE id = ? AND owner_id = ? AND removed_at IS NOT NULL AND `+liveOwner, hashToken(token), agentID, ownerID)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return token, nil
}

// AgentRemoved reports whether the agent was unregistered. ErrNotFound if the id does not exist.
func (s *Store) AgentRemoved(id string) (bool, error) {
	var removed sql.NullInt64
	err := s.db.QueryRow(`SELECT removed_at FROM agents WHERE id = ?`, id).Scan(&removed)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return removed.Valid, err
}

// RotateToken gives a live agent a new token. The old token is invalid immediately.
func (s *Store) RotateToken(id string) (string, error) {
	buf := make([]byte, 32)
	rand.Read(buf)
	token := base64.RawURLEncoding.EncodeToString(buf)
	res, err := s.db.Exec(`UPDATE agents SET token_hash = ? WHERE id = ? AND removed_at IS NULL`, hashToken(token), id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return token, nil
}

func (s *Store) AgentByToken(token string) (AgentAuth, error) {
	var a AgentAuth
	err := s.db.QueryRow(`SELECT a.id, a.owner_id FROM agents a JOIN owners o ON o.id = a.owner_id
		WHERE a.token_hash = ? AND a.removed_at IS NULL AND o.revoked_at IS NULL`, hashToken(token)).Scan(&a.ID, &a.OwnerID)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

const agentCols = `id, name, state, last_seen, avatar, info, features`

func scanAgent(row interface{ Scan(...any) error }) (protocol.Agent, error) {
	var a protocol.Agent
	var info, features string
	err := row.Scan(&a.ID, &a.Name, &a.State, &a.LastSeen, &a.Avatar, &info, &features)
	if err == nil && features != "" {
		json.Unmarshal([]byte(features), &a.Features)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err == nil && info != "" {
		var i protocol.AgentInfo
		if json.Unmarshal([]byte(info), &i) == nil {
			a.Info = &i
		}
	}
	return a, err
}

// SetAgentInfo stores the kind and model the agent announced in hello.
func (s *Store) SetAgentInfo(agentID string, info protocol.AgentInfo) (protocol.Agent, error) {
	b, err := json.Marshal(info)
	if err != nil {
		return protocol.Agent{}, err
	}
	if _, err := s.db.Exec(`UPDATE agents SET info = json_patch(?, json_object('modelAuth', json_extract(NULLIF(info, ''), '$.modelAuth'))) WHERE id = ?`, string(b), agentID); err != nil {
		return protocol.Agent{}, err
	}
	return s.Agent(agentID)
}

func (s *Store) Agent(id string) (protocol.Agent, error) {
	return scanAgent(s.db.QueryRow(`SELECT `+agentCols+` FROM agents WHERE id = ?`, id))
}

// AgentCount is the number of that person's non-unregistered agents.
func (s *Store) AgentCount(ownerID string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM agents WHERE owner_id = ? AND removed_at IS NULL`, ownerID).Scan(&n)
	return n, err
}

func (s *Store) Agents(ownerID string) ([]protocol.Agent, error) {
	rows, err := s.db.Query(`SELECT `+agentCols+` FROM agents WHERE owner_id = ? AND removed_at IS NULL ORDER BY created_at`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []protocol.Agent{}
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AgentOwner is the person who attached the agent. Error if the agent is unregistered.
func (s *Store) AgentOwner(agentID string) (string, error) {
	var owner string
	err := s.db.QueryRow(`SELECT owner_id FROM agents WHERE id = ? AND removed_at IS NULL`, agentID).Scan(&owner)
	return owner, err
}

func (s *Store) AgentOwnedBy(agentID, ownerID string) bool {
	var one int
	return s.db.QueryRow(`SELECT 1 FROM agents WHERE id = ? AND owner_id = ? AND removed_at IS NULL`, agentID, ownerID).Scan(&one) == nil
}

// MarkAgentsOffline sets all agents to disconnected. Called at server start; live connections reattach and become idle.
func (s *Store) MarkAgentsOffline() error {
	_, err := s.db.Exec(`UPDATE agents SET state = ?`, protocol.AgentOffline)
	return err
}

func (s *Store) SetAgentState(id, state string) (protocol.Agent, error) {
	if _, err := s.db.Exec(`UPDATE agents SET state = ?, last_seen = ? WHERE id = ?`, state, now(), id); err != nil {
		return protocol.Agent{}, err
	}
	return s.Agent(id)
}

func (s *Store) SaveReport(agentID string, report json.RawMessage) error {
	_, err := s.db.Exec(`UPDATE agents SET report = ?, report_at = ? WHERE id = ?`, string(report), now(), agentID)
	return err
}

func (s *Store) Report(agentID string) (json.RawMessage, int64) {
	var raw sql.NullString
	var at sql.NullInt64
	s.db.QueryRow(`SELECT report, report_at FROM agents WHERE id = ?`, agentID).Scan(&raw, &at)
	if !raw.Valid {
		return nil, 0
	}
	return json.RawMessage(raw.String), at.Int64
}

func (s *Store) SetModelAuth(agentID, ownerID, state string) error {
	_, err := s.db.Exec(`UPDATE agents SET info = json_set(COALESCE(NULLIF(info, ''), '{}'), '$.modelAuth', ?)
		WHERE id = ? AND owner_id = ? AND removed_at IS NULL
		AND json_extract(COALESCE(NULLIF(info, ''), '{}'), '$.modelAuth') IS NOT ?`, state, agentID, ownerID, state)
	return err
}

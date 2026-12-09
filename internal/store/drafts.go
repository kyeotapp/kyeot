package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// Draft is what a tab edit (ui.chatDraft) has changed but not saved: the screen's new spec and bundles by name.
// Spec is nil while the screen itself is unchanged. A nil bundle value means the edit removed it.
type Draft struct {
	ScreenID  string                     `json:"screen"`
	Spec      json.RawMessage            `json:"spec,omitempty"`
	Data      map[string]json.RawMessage `json:"data"`
	UpdatedAt int64                      `json:"updatedAt"`
}

// StartDraft makes an empty draft for the screen unless it has one.
func (s *Store) StartDraft(ownerID, agentID, screenID string) error {
	t := now()
	_, err := s.db.Exec(`INSERT OR IGNORE INTO ui_drafts (owner_id, agent_id, screen_id, data, created_at, updated_at) VALUES (?, ?, ?, '{}', ?, ?)`, ownerID, agentID, screenID, t, t)
	return err
}

// DraftOf is the screen's draft. ok is false when it has none.
func (s *Store) DraftOf(agentID, screenID string) (d Draft, ok bool, err error) {
	var spec sql.NullString
	var data string
	err = s.db.QueryRow(`SELECT spec, data, updated_at FROM ui_drafts WHERE agent_id = ? AND screen_id = ?`, agentID, screenID).Scan(&spec, &data, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, false, nil
	}
	if err != nil {
		return Draft{}, false, err
	}
	d.ScreenID = screenID
	if spec.Valid {
		d.Spec = json.RawMessage(spec.String)
	}
	if err := json.Unmarshal([]byte(data), &d.Data); err != nil || d.Data == nil {
		d.Data = map[string]json.RawMessage{}
	}
	return d, true, nil
}

// Drafts lists the agent's drafts.
func (s *Store) Drafts(agentID string) ([]Draft, error) {
	rows, err := s.db.Query(`SELECT screen_id FROM ui_drafts WHERE agent_id = ? ORDER BY created_at`, agentID)
	if err != nil {
		return nil, err
	}
	ids, err := scanStrings(rows)
	if err != nil {
		return nil, err
	}
	out := make([]Draft, 0, len(ids))
	for _, id := range ids {
		d, ok, err := s.DraftOf(agentID, id)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, d)
		}
	}
	return out, nil
}

// SetDraftSpec replaces the draft's screen spec.
func (s *Store) SetDraftSpec(agentID, screenID string, spec json.RawMessage) error {
	_, err := s.db.Exec(`UPDATE ui_drafts SET spec = ?, updated_at = ? WHERE agent_id = ? AND screen_id = ?`, string(spec), now(), agentID, screenID)
	return err
}

// SetDraftData replaces one bundle in the draft. A nil value records its removal.
func (s *Store) SetDraftData(agentID, screenID, name string, value json.RawMessage) error {
	d, ok, err := s.DraftOf(agentID, screenID)
	if err != nil || !ok {
		return err
	}
	if value == nil {
		value = json.RawMessage("null")
	}
	d.Data[name] = value
	raw, err := json.Marshal(d.Data)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE ui_drafts SET data = ?, updated_at = ? WHERE agent_id = ? AND screen_id = ?`, string(raw), now(), agentID, screenID)
	return err
}

// DropDraft deletes the screen's draft.
func (s *Store) DropDraft(agentID, screenID string) error {
	_, err := s.db.Exec(`DELETE FROM ui_drafts WHERE agent_id = ? AND screen_id = ?`, agentID, screenID)
	return err
}

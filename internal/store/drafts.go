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
	Want      bool                       `json:"-"` // the screen's latest chat turn asked for a draft
	Spec      json.RawMessage            `json:"spec,omitempty"`
	Data      map[string]json.RawMessage `json:"data"`
	UpdatedAt int64                      `json:"updatedAt"`
}

// StartDraft makes an empty draft for the screen unless it has one, and marks that this turn wants it.
func (s *Store) StartDraft(ownerID, agentID, screenID string) error {
	t := now()
	_, err := s.db.Exec(`INSERT INTO ui_drafts (owner_id, agent_id, screen_id, data, want, created_at, updated_at) VALUES (?, ?, ?, '{}', 1, ?, ?)
		ON CONFLICT(agent_id, screen_id) DO UPDATE SET want = 1`, ownerID, agentID, screenID, t, t)
	return err
}

// SkipDraft marks that the screen's latest turn did not ask for a draft (an app without ui.chatDraft), so its writes are saved.
func (s *Store) SkipDraft(agentID, screenID string) error {
	_, err := s.db.Exec(`UPDATE ui_drafts SET want = 0 WHERE agent_id = ? AND screen_id = ?`, agentID, screenID)
	return err
}

// DropEmptyDraft deletes the screen's draft only while it holds nothing.
func (s *Store) DropEmptyDraft(agentID, screenID string) error {
	_, err := s.db.Exec(`DELETE FROM ui_drafts WHERE agent_id = ? AND screen_id = ? AND spec IS NULL AND data = '{}'`, agentID, screenID)
	return err
}

// ApplyDraft saves the draft in one transaction: the screen's new version when spec is set, each bundle (nil removes it), and drops the draft.
func (s *Store) ApplyDraft(agentID, screenID string, spec json.RawMessage, data map[string]json.RawMessage) (err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()
	t := now()
	if spec != nil {
		if _, err = tx.Exec(`INSERT INTO ui_screens (agent_id, screen_id, version, spec, created_at)
			SELECT ?, ?, COALESCE(MAX(version), 0) + 1, ?, ? FROM ui_screens WHERE agent_id = ? AND screen_id = ?`, agentID, screenID, string(spec), t, agentID, screenID); err != nil {
			return err
		}
	}
	for name, v := range data {
		if v == nil || string(v) == "null" {
			if _, err = tx.Exec(`DELETE FROM list_marks WHERE agent_id = ? AND bundle = ?`, agentID, name); err == nil {
				_, err = tx.Exec(`DELETE FROM ui_data WHERE agent_id = ? AND name = ?`, agentID, name)
			}
		} else {
			_, err = tx.Exec(`INSERT INTO ui_data (agent_id, name, value, updated_at, warnings) VALUES (?, ?, ?, ?, '[]')
				ON CONFLICT(agent_id, name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at, warnings = '[]'`, agentID, name, string(v), t)
		}
		if err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`DELETE FROM ui_drafts WHERE agent_id = ? AND screen_id = ?`, agentID, screenID); err != nil {
		return err
	}
	return tx.Commit()
}

// DraftOf is the screen's draft. ok is false when it has none.
func (s *Store) DraftOf(agentID, screenID string) (d Draft, ok bool, err error) {
	var spec sql.NullString
	var data string
	err = s.db.QueryRow(`SELECT spec, data, want, updated_at FROM ui_drafts WHERE agent_id = ? AND screen_id = ?`, agentID, screenID).Scan(&spec, &data, &d.Want, &d.UpdatedAt)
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

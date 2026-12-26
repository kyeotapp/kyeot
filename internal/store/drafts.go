package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Draft is what a tab edit (ui.chatDraft) or a conversation (tasks.draft) has changed but not saved: the screen's new spec and bundles by name.
// Spec is nil while the screen itself is unchanged. A nil bundle value means the edit removed it.
type Draft struct {
	ScreenID  string                     `json:"screen"`
	Want      bool                       `json:"-"` // the screen's latest chat turn asked for a draft
	Spec      json.RawMessage            `json:"spec,omitempty"`
	Data      map[string]json.RawMessage `json:"data"`
	At        map[string]int64           `json:"-"` // when each bundle was written, whatever else changed in the draft since
	UpdatedAt int64                      `json:"updatedAt"`
	Chat      string                     `json:"-"` // the conversation writing it, "" for the screen's own chat (a tab edit)
	Place     string                     `json:"-"` // where the agent wants a new screen: tab, off, hidden or ""
}

// StartDraft makes an empty draft for the screen unless it has one, and marks that this turn wants it.
func (s *Store) StartDraft(ownerID, agentID, screenID string) error {
	t := now()
	_, err := s.db.Exec(`INSERT INTO ui_drafts (owner_id, agent_id, screen_id, data, want, created_at, updated_at) VALUES (?, ?, ?, '{}', 1, ?, ?)
		ON CONFLICT(agent_id, screen_id) DO UPDATE SET want = 1, chat = ''`, ownerID, agentID, screenID, t, t)
	return err
}

// StartChatDraft makes a draft written by the conversation chat, or hands the screen's draft over to it. An empty place keeps the one it had.
func (s *Store) StartChatDraft(ownerID, agentID, screenID, chat, place string) error {
	t := now()
	_, err := s.db.Exec(`INSERT INTO ui_drafts (owner_id, agent_id, screen_id, data, want, created_at, updated_at, chat, place) VALUES (?, ?, ?, '{}', 1, ?, ?, ?, ?)
		ON CONFLICT(agent_id, screen_id) DO UPDATE SET want = 1, chat = excluded.chat, place = CASE excluded.place WHEN '' THEN place ELSE excluded.place END`,
		ownerID, agentID, screenID, t, t, chat, place)
	return err
}

// SetTaskDrafts records whether the owner's latest message in the conversation came from an app that shows drafts in it (tasks.draft).
func (s *Store) SetTaskDrafts(ownerID, taskID string, on bool) error {
	_, err := s.db.Exec(`UPDATE tasks SET drafts = ? WHERE id = ? AND owner_id = ?`, on, taskID, ownerID)
	return err
}

func (s *Store) TaskDrafts(taskID string) bool {
	var on bool
	s.db.QueryRow(`SELECT drafts FROM tasks WHERE id = ?`, taskID).Scan(&on)
	return on
}

// DraftKept is how long a conversation's draft waits to be added after its last change.
const DraftKept = 30 * 24 * time.Hour

// StaleChatDrafts lists conversation drafts last changed before ms, as agent, screen and owner ids.
func (s *Store) StaleChatDrafts(ms int64) (out [][3]string, err error) {
	rows, err := s.db.Query(`SELECT agent_id, screen_id, owner_id FROM ui_drafts WHERE chat != '' AND updated_at < ?`, ms)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d [3]string
		if err := rows.Scan(&d[0], &d[1], &d[2]); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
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
	var data, at string
	err = s.db.QueryRow(`SELECT spec, data, data_at, want, updated_at, chat, place FROM ui_drafts WHERE agent_id = ? AND screen_id = ?`, agentID, screenID).Scan(&spec, &data, &at, &d.Want, &d.UpdatedAt, &d.Chat, &d.Place)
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
	if err := json.Unmarshal([]byte(at), &d.At); err != nil || d.At == nil {
		d.At = map[string]int64{}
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

// SetDraftData replaces one bundle in the draft, written at the given time (0 is now). A nil value records its removal.
func (s *Store) SetDraftData(agentID, screenID, name string, value json.RawMessage, at int64) error {
	d, ok, err := s.DraftOf(agentID, screenID)
	if err != nil || !ok {
		return err
	}
	if value == nil {
		value = json.RawMessage("null")
	}
	if at == 0 {
		at = now()
	}
	d.Data[name], d.At[name] = value, at
	raw, err := json.Marshal(d.Data)
	if err != nil {
		return err
	}
	times, err := json.Marshal(d.At)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE ui_drafts SET data = ?, data_at = ?, updated_at = ? WHERE agent_id = ? AND screen_id = ?`, string(raw), string(times), now(), agentID, screenID)
	return err
}

// SetDataBorn records the conversation a saved bundle was first put in, "" once anyone else writes it.
func (s *Store) SetDataBorn(agentID, name, chat string) error {
	_, err := s.db.Exec(`UPDATE ui_data SET born_in = ? WHERE agent_id = ? AND name = ? AND born_in != ?`, chat, agentID, name, chat)
	return err
}

// DataBorn is the conversation only which has written the bundle, or "".
func (s *Store) DataBorn(agentID, name string) (chat string) {
	s.db.QueryRow(`SELECT born_in FROM ui_data WHERE agent_id = ? AND name = ?`, agentID, name).Scan(&chat)
	return chat
}

// DropDraft deletes the screen's draft.
func (s *Store) DropDraft(agentID, screenID string) error {
	_, err := s.db.Exec(`DELETE FROM ui_drafts WHERE agent_id = ? AND screen_id = ?`, agentID, screenID)
	return err
}

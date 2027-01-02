package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"slices"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

type ScreenRow struct {
	ID        string          `json:"id"`
	Version   int             `json:"version"`
	Spec      json.RawMessage `json:"spec"`
	UpdatedAt int64           `json:"updatedAt"`
	CreatedAt int64           `json:"createdAt,omitempty"` // screens only: when it was made, or put again after a deletion; 0 when unknown
}

// PutScreen stacks a new version and returns its number. A previously deleted screen comes back.
func (s *Store) PutScreen(agentID, screenID string, spec json.RawMessage) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	v, err := addVersion(tx, agentID, screenID, spec, now())
	if err != nil {
		return 0, err
	}
	return v, tx.Commit()
}

// addVersion is the only insert into ui_screens. A screen that was not there, new or deleted before, starts with no place on the home.
func addVersion(tx *sql.Tx, agentID, screenID string, spec json.RawMessage, at int64) (int, error) {
	var last, live int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(version), 0), COUNT(CASE WHEN removed = 0 THEN 1 END) FROM ui_screens WHERE agent_id = ? AND screen_id = ?`, agentID, screenID).Scan(&last, &live); err != nil {
		return 0, err
	}
	if live == 0 {
		if err := forgetHome(tx, agentID, screenID); err != nil {
			return 0, err
		}
	}
	_, err := tx.Exec(`INSERT INTO ui_screens (agent_id, screen_id, version, spec, created_at) VALUES (?, ?, ?, ?, ?)`, agentID, screenID, last+1, string(spec), at)
	return last + 1, err
}

// forgetHome drops what the arranged home still says about a deleted screen: its cards, or that it was kept off.
func forgetHome(tx *sql.Tx, agentID, screenID string) error {
	l, err := readHome(tx, agentID)
	if err != nil || l == nil {
		return err
	}
	before := len(l.Entries) + len(l.Removed)
	l.Entries = slices.DeleteFunc(l.Entries, func(e HomeEntry) bool { return e.Screen == screenID })
	l.Removed = slices.DeleteFunc(l.Removed, func(id string) bool { return id == screenID })
	if len(l.Entries)+len(l.Removed) == before {
		return nil
	}
	raw, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE ui_layouts SET home = ?, updated_at = ? WHERE agent_id = ?`, string(raw), now(), agentID)
	return err
}

func (s *Store) RemoveScreen(agentID, screenID string) error {
	_, err := s.db.Exec(`UPDATE ui_screens SET removed = 1 WHERE agent_id = ? AND screen_id = ?`, agentID, screenID)
	return err
}

// Screens returns the latest version of each non-deleted screen. CreatedAt is the time of its first version since the last deletion,
// and stays 0 when earlier versions are missing.
func (s *Store) Screens(agentID string) ([]ScreenRow, error) {
	return scanScreens(s.db.Query(`SELECT screen_id, version, spec, created_at,
		(SELECT CASE WHEN COUNT(*) = u.version THEN MIN(CASE WHEN removed = 0 THEN created_at END) ELSE 0 END
			FROM ui_screens WHERE agent_id = u.agent_id AND screen_id = u.screen_id)
		FROM ui_screens u
		WHERE agent_id = ? AND removed = 0 AND version = (SELECT MAX(version) FROM ui_screens WHERE agent_id = u.agent_id AND screen_id = u.screen_id)
		ORDER BY created_at`, agentID))
}

// ScreenTitle is the title of the screen's latest version, or empty when it is gone or unknown.
func (s *Store) ScreenTitle(agentID, screenID string) string {
	var title sql.NullString
	s.db.QueryRow(`SELECT json_extract(spec, '$.title') FROM ui_screens WHERE agent_id = ? AND screen_id = ? AND removed = 0 ORDER BY version DESC LIMIT 1`, agentID, screenID).Scan(&title)
	return title.String
}

func (s *Store) ScreenVersions(agentID, screenID string) ([]ScreenRow, error) {
	return scanScreens(s.db.Query(`SELECT screen_id, version, spec, created_at, 0 FROM ui_screens WHERE agent_id = ? AND screen_id = ? ORDER BY version DESC LIMIT 20`, agentID, screenID))
}

func scanScreens(rows *sql.Rows, err error) ([]ScreenRow, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScreenRow{}
	for rows.Next() {
		var r ScreenRow
		var spec string
		if err := rows.Scan(&r.ID, &r.Version, &spec, &r.UpdatedAt, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.Spec = json.RawMessage(spec)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Tabs returns the tab layout and whether it was ever set.
func (s *Store) Tabs(agentID string) ([]string, bool, error) {
	var raw string
	err := s.db.QueryRow(`SELECT tabs FROM ui_layouts WHERE agent_id = ?`, agentID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return []string{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	tabs := []string{}
	json.Unmarshal([]byte(raw), &tabs)
	return tabs, true, nil
}

// Hidden returns screens hidden from both the tab bar and home. Not deleted.
func (s *Store) Hidden(agentID string) []string { return s.layoutList(agentID, "hidden") }

func (s *Store) SetHidden(agentID string, ids []string) error {
	return s.setLayoutList(agentID, "hidden", ids)
}

// Locked returns screens locked against deletion.
func (s *Store) Locked(agentID string) []string { return s.layoutList(agentID, "locked") }

func (s *Store) SetLocked(agentID string, ids []string) error {
	return s.setLayoutList(agentID, "locked", ids)
}

// PinnedScreens lists screens drawn first outside the tabs, in pin order. OffOrder is left as it was.
func (s *Store) PinnedScreens(agentID string) []string { return s.layoutList(agentID, "pinned") }

func (s *Store) SetPinnedScreens(agentID string, ids []string) error {
	return s.setLayoutList(agentID, "pinned", ids)
}

// OffOrder is the order of screens outside the tabs. Screens not listed go last in the app.
func (s *Store) OffOrder(agentID string) []string { return s.layoutList(agentID, "off_order") }

func (s *Store) SetOffOrder(agentID string, ids []string) error {
	return s.setLayoutList(agentID, "off_order", ids)
}

// MaxPickSlots is how many pick lists keep hidden choices per agent. The least recently changed drops first.
const MaxPickSlots = 60

// PickSlot is one pick list's hidden choice keys.
type PickSlot struct {
	Slot   string   `json:"slot"`
	Hidden []string `json:"hidden"`
}

// PickHidden returns hidden pick choices by pick slot.
func (s *Store) PickHidden(agentID string) map[string][]string {
	out := map[string][]string{}
	for _, p := range s.pickSlots(agentID) {
		out[p.Slot] = p.Hidden
	}
	return out
}

func (s *Store) pickSlots(agentID string) []PickSlot {
	var raw string
	list := []PickSlot{}
	if s.db.QueryRow(`SELECT pick_hidden FROM ui_layouts WHERE agent_id = ?`, agentID).Scan(&raw) == nil {
		json.Unmarshal([]byte(raw), &list)
	}
	return list
}

// SetPickHidden replaces one slot's hidden keys. An empty list stays as a slot, so "all shown again" differs from "never hidden"; a changed slot moves to the end.
func (s *Store) SetPickHidden(agentID, slot string, keys []string) error {
	list := append(slices.DeleteFunc(s.pickSlots(agentID), func(p PickSlot) bool { return p.Slot == slot }), PickSlot{slot, keys})
	if len(list) > MaxPickSlots {
		list = list[len(list)-MaxPickSlots:]
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO ui_layouts (agent_id, tabs, pick_hidden, updated_at) VALUES (?, '[]', ?, ?)
		ON CONFLICT(agent_id) DO UPDATE SET pick_hidden = excluded.pick_hidden, updated_at = excluded.updated_at`, agentID, string(raw), now())
	return err
}

// HomeCard is one card on the app's home: a screen's lead value, or one block of it.
type HomeCard struct {
	Block string `json:"block,omitempty"` // the app's name for a block; empty is the screen's lead value
	Size  string `json:"size,omitempty"`  // half, wide; empty lets the app choose
}

// HomeEntry is one place in the home's order: a screen with its cards, or a section the app draws itself.
type HomeEntry struct {
	Screen  string     `json:"screen,omitempty"`
	Section string     `json:"section,omitempty"` // rooms, latest
	Cards   []HomeCard `json:"cards,omitempty"`
	Size    string     `json:"size,omitempty"` // of a section, as in HomeCard; a screen has it on its cards
}

// HomeLayout is the home from top to bottom. A screen in neither list came later: the app puts it up by itself.
type HomeLayout struct {
	Entries []HomeEntry `json:"entries"`
	Removed []string    `json:"removed"` // screens the person keeps off the home
}

// Home is the home the person arranged. nil: never arranged, the app draws its own order; an arranged empty home stays empty.
func (s *Store) Home(agentID string) (*HomeLayout, error) { return readHome(s.db, agentID) }

func readHome(q dbtx, agentID string) (*HomeLayout, error) {
	var raw string
	err := q.QueryRow(`SELECT home FROM ui_layouts WHERE agent_id = ?`, agentID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && raw == "") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var l HomeLayout
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		log.Printf("home layout of %s is unreadable, using the app's order: %v", agentID, err) // the agent's screens still open
		return nil, nil
	}
	return &l, nil
}

// SetHome replaces the whole arrangement. nil goes back to the app's own order.
func (s *Store) SetHome(agentID string, l *HomeLayout) error {
	raw := []byte{}
	if l != nil {
		var err error
		if raw, err = json.Marshal(l); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(`INSERT INTO ui_layouts (agent_id, tabs, home, updated_at) VALUES (?, '[]', ?, ?)
		ON CONFLICT(agent_id) DO UPDATE SET home = excluded.home, updated_at = excluded.updated_at`, agentID, string(raw), now())
	return err
}

// col is one of hidden, locked, off_order, pinned. Callers pass only fixed literals.
func (s *Store) layoutList(agentID, col string) []string {
	var raw string
	ids := []string{}
	if s.db.QueryRow(`SELECT `+col+` FROM ui_layouts WHERE agent_id = ?`, agentID).Scan(&raw) == nil {
		json.Unmarshal([]byte(raw), &ids)
	}
	return ids
}

func (s *Store) setLayoutList(agentID, col string, ids []string) error {
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO ui_layouts (agent_id, tabs, `+col+`, updated_at) VALUES (?, '[]', ?, ?)
		ON CONFLICT(agent_id) DO UPDATE SET `+col+` = excluded.`+col+`, updated_at = excluded.updated_at`, agentID, string(raw), now())
	return err
}

func (s *Store) SetTabs(agentID string, tabs []string) error {
	raw, err := json.Marshal(tabs)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO ui_layouts (agent_id, tabs, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(agent_id) DO UPDATE SET tabs = excluded.tabs, updated_at = excluded.updated_at`, agentID, string(raw), now())
	return err
}

type DataRow struct {
	Value     json.RawMessage        `json:"value"`
	UpdatedAt int64                  `json:"updatedAt"`
	Warnings  []protocol.DataWarning `json:"warnings,omitempty"`
	Sensor    bool                   `json:"sensor,omitempty"` // measured by the server, not the agent's
	Moved     map[string]string      `json:"moved,omitempty"`  // owner's view only: row key of a row the owner moved -> the list the agent's bundle still holds it in (MovedFrom)
	Notes     map[string]NoteList    `json:"notes,omitempty"`  // what the owner set for the notes lists in it
}

// PutData replaces the whole bundle. Warnings are replaced too (cleared if none).
func (s *Store) PutData(agentID, name string, value json.RawMessage, warnings []protocol.DataWarning) error {
	w, err := json.Marshal(warnings)
	if err != nil || warnings == nil {
		w = []byte("[]")
	}
	_, err = s.db.Exec(`INSERT INTO ui_data (agent_id, name, value, updated_at, warnings) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(agent_id, name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at, warnings = excluded.warnings`, agentID, name, string(value), now(), string(w))
	return err
}

// SetDataWarnings replaces only a bundle's warnings; the value and its update time stay.
func (s *Store) SetDataWarnings(agentID, name string, warnings []protocol.DataWarning) error {
	w, err := json.Marshal(warnings)
	if err != nil || warnings == nil {
		w = []byte("[]")
	}
	_, err = s.db.Exec(`UPDATE ui_data SET warnings = ? WHERE agent_id = ? AND name = ?`, string(w), agentID, name)
	return err
}

func (s *Store) RemoveData(agentID, name string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM list_marks WHERE agent_id = ? AND bundle = ?`, agentID, name); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM ui_data WHERE agent_id = ? AND name = ?`, agentID, name); err != nil {
		return err
	}
	return tx.Commit()
}

// Data returns all of the agent's bundles with the owner's list marks and rows laid over; an empty map if none.
// A bundle the agent has not put yet, or removed, is there when the owner has rows in it.
func (s *Store) Data(agentID string) (map[string]DataRow, error) {
	return s.DataWith(agentID, func(rows []UserRow) []UserRow { return rows })
}

// DataForAgent is Data without the owner's own writing (ForAgent).
func (s *Store) DataForAgent(agentID string) (map[string]DataRow, error) {
	return s.DataWith(agentID, ForAgent)
}

// DataWith is Data with only the rows pick keeps.
func (s *Store) DataWith(agentID string, pick func([]UserRow) []UserRow) (map[string]DataRow, error) {
	marks, err := s.Marks(agentID)
	if err != nil {
		return nil, err
	}
	out, err := s.DataRaw(agentID)
	for name, r := range out {
		if len(marks[name]) > 0 {
			r.Value = ApplyMarks(r.Value, marks[name])
			out[name] = r
		}
	}
	if err != nil {
		return out, err
	}
	users, err := s.UserRows(agentID)
	for name, rows := range users {
		rows = pick(rows)
		r, ok := out[name]
		if !ok && !slices.ContainsFunc(rows, func(u UserRow) bool { return u.Row != nil }) {
			continue
		}
		r.Value = ApplyUserRows(r.Value, rows)
		for _, u := range rows {
			r.UpdatedAt = max(r.UpdatedAt, u.Edited)
		}
		out[name] = r
	}
	if err != nil {
		return out, err
	}
	lists, err := s.NoteLists(agentID)
	for name, set := range lists {
		if r, ok := out[name]; ok {
			r.Notes = set
			out[name] = r
		}
	}
	return out, err
}

// DataRaw returns the agent's bundles as the agent wrote them, without marks.
func (s *Store) DataRaw(agentID string) (map[string]DataRow, error) {
	rows, err := s.db.Query(`SELECT name, value, updated_at, warnings FROM ui_data WHERE agent_id = ?`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]DataRow{}
	for rows.Next() {
		var name, value, warnings string
		var r DataRow
		if err := rows.Scan(&name, &value, &r.UpdatedAt, &warnings); err != nil {
			return nil, err
		}
		r.Value = json.RawMessage(value)
		json.Unmarshal([]byte(warnings), &r.Warnings)
		out[name] = r
	}
	return out, rows.Err()
}

// Assembled parts; versioned by stacking, like screens.

func (s *Store) PutPart(agentID, partID string, spec json.RawMessage) (int, error) {
	var v int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM ui_parts WHERE agent_id = ? AND part_id = ?`, agentID, partID).Scan(&v); err != nil {
		return 0, err
	}
	v++
	_, err := s.db.Exec(`INSERT INTO ui_parts (agent_id, part_id, version, spec, created_at) VALUES (?, ?, ?, ?, ?)`, agentID, partID, v, string(spec), now())
	return v, err
}

func (s *Store) RemovePart(agentID, partID string) error {
	_, err := s.db.Exec(`UPDATE ui_parts SET removed = 1 WHERE agent_id = ? AND part_id = ?`, agentID, partID)
	return err
}

// Parts returns the latest version of each non-deleted part.
func (s *Store) Parts(agentID string) ([]ScreenRow, error) {
	return scanScreens(s.db.Query(`SELECT part_id, version, spec, created_at, 0 FROM ui_parts u
		WHERE agent_id = ? AND removed = 0 AND version = (SELECT MAX(version) FROM ui_parts WHERE agent_id = u.agent_id AND part_id = u.part_id)
		ORDER BY created_at`, agentID))
}

func (s *Store) PartVersions(agentID, partID string) ([]ScreenRow, error) {
	return scanScreens(s.db.Query(`SELECT part_id, version, spec, created_at, 0 FROM ui_parts WHERE agent_id = ? AND part_id = ? ORDER BY version DESC LIMIT 20`, agentID, partID))
}

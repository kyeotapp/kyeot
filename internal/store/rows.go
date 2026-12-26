package store

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// A UserRow is what the owner did to one list of a bundle without the agent: a row they typed, an agent's row they edited, or one they deleted.
// The stored bundle stays as the agent wrote it; Data lays these over it, so a later data.put cannot undo them. The owner always wins.
type UserRow struct {
	List string          `json:"list"`
	Key  string          `json:"key"` // OwnPrefix + id for a typed row, else RowID of the agent's row
	Row  json.RawMessage `json:"row"` // as drawn; nil: deleted
	At   int64           `json:"at"`  // when it was first typed, edited or deleted; typed rows are drawn newest first
}

// OwnPrefix starts the key of a row the owner typed. No agent row has it: RowID gives an id, an address or a title.
const OwnPrefix = "note:"

// OwnField names, in a row handed out, the UserRow it comes from. An agent's put may carry it back; it is never stored.
const OwnField = "own"

const (
	MaxTypedRows   = 300 // typed rows in one list
	MaxDeletedRows = 500 // deletions remembered per bundle; the oldest go first
)

// ErrTooManyRows: the list already holds MaxTypedRows typed rows.
var ErrTooManyRows = errors.New("too many rows")

// SetUserRow saves what the owner did to one row. An edit keeps the row's place.
func (s *Store) SetUserRow(ownerID, agentID, bundle, list, key string, row json.RawMessage) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	typed := strings.HasPrefix(key, OwnPrefix)
	if typed && row == nil {
		if _, err := tx.Exec(`DELETE FROM user_rows WHERE agent_id = ? AND bundle = ? AND list = ? AND key = ?`, agentID, bundle, list, key); err != nil {
			return err
		}
		return tx.Commit()
	}
	var v any
	if row != nil {
		v = string(row)
	}
	if _, err := tx.Exec(`INSERT INTO user_rows (owner_id, agent_id, bundle, list, key, row, at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(agent_id, bundle, list, key) DO UPDATE SET owner_id = excluded.owner_id, row = excluded.row`, ownerID, agentID, bundle, list, key, v, now()); err != nil {
		return err
	}
	if typed {
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM user_rows WHERE agent_id = ? AND bundle = ? AND list = ? AND substr(key, 1, ?) = ?`, agentID, bundle, list, len(OwnPrefix), OwnPrefix).Scan(&n); err != nil {
			return err
		}
		if n > MaxTypedRows {
			return ErrTooManyRows
		}
	} else if row == nil {
		if _, err := tx.Exec(`DELETE FROM user_rows WHERE agent_id = ? AND bundle = ? AND row IS NULL AND rowid NOT IN
			(SELECT rowid FROM user_rows WHERE agent_id = ? AND bundle = ? AND row IS NULL ORDER BY at DESC, rowid DESC LIMIT ?)`, agentID, bundle, agentID, bundle, MaxDeletedRows); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DropUserRows forgets everything the owner did to a bundle's rows, when they delete the bundle themselves.
func (s *Store) DropUserRows(agentID, bundle string) error {
	_, err := s.db.Exec(`DELETE FROM user_rows WHERE agent_id = ? AND bundle = ?`, agentID, bundle)
	return err
}

// UserRows returns the owner's rows by bundle, oldest first.
func (s *Store) UserRows(agentID string) (map[string][]UserRow, error) {
	rows, err := s.db.Query(`SELECT bundle, list, key, row, at FROM user_rows WHERE agent_id = ? ORDER BY at, rowid`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]UserRow{}
	for rows.Next() {
		var bundle string
		var row *string
		var u UserRow
		if err := rows.Scan(&bundle, &u.List, &u.Key, &row, &u.At); err != nil {
			return nil, err
		}
		if row != nil {
			u.Row = json.RawMessage(*row)
		}
		out[bundle] = append(out[bundle], u)
	}
	return out, rows.Err()
}

// RowID names an agent's row: its id when it has one, else RowKey (the address it opens, else its title).
// The app computes the same (app/src/ui/listMarks.ts rowId).
func RowID(row any) string {
	if r, ok := row.(map[string]any); ok {
		if id, ok := r["id"].(string); ok && id != "" {
			return "id:" + id
		}
	}
	return RowKey(row)
}

var webAddress = regexp.MustCompile(`https?://[^\s<>"「」]+`)

// TypedRow is the row for text the owner typed: one that opens the first web address in it, or plain text.
// base is the agent's row being edited, whose other fields stay; nil for a typed row.
func TypedRow(text string, base map[string]any) json.RawMessage {
	r := map[string]any{}
	for k, v := range base {
		r[k] = v
	}
	delete(r, OwnField)
	r["title"] = text
	if raw := strings.TrimRight(webAddress.FindString(text), ".,)"); raw != "" {
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			host := []rune(strings.TrimPrefix(u.Host, "www."))
			if len(host) > 40 {
				host = host[:40]
			}
			r["subtitle"] = string(host)
			r["link"] = map[string]any{"title": string(host), "sheet": []any{map[string]any{"type": "link", "title": string(host), "url": raw}}}
		}
	}
	return encode(r, nil)
}

// FindRow is the agent's row with this RowID in a list of the stored bundle, nil if there is none.
func FindRow(value json.RawMessage, list, key string) map[string]any {
	b, _ := decode(value).(map[string]any)
	l, _ := b[list].([]any)
	for _, row := range l {
		if RowID(row) == key {
			r, _ := row.(map[string]any)
			return r
		}
	}
	return nil
}

// ApplyUserRows lays the owner's rows over a bundle: deleted rows go, edited rows stay in their place, and typed rows come first, newest on top.
// An edited row the agent no longer sends is drawn with the typed ones, so an edit is never lost. nil value stands for a bundle not put yet.
func ApplyUserRows(value json.RawMessage, rows []UserRow) json.RawMessage {
	if len(rows) == 0 {
		return value
	}
	if value == nil {
		value = json.RawMessage(`{}`)
	}
	b, ok := decode(value).(map[string]any)
	if !ok {
		return value
	}
	for _, name := range listsOf(rows) {
		have, isList := b[name].([]any)
		if !isList && b[name] != nil {
			continue
		}
		mine := map[string]UserRow{}
		for _, u := range rows {
			if u.List == name {
				mine[u.Key] = u
			}
		}
		drawn := map[string]bool{}
		kept := make([]any, 0, len(have))
		for _, row := range have {
			u, ok := mine[RowID(row)]
			switch {
			case !ok:
				kept = append(kept, row)
			case u.Row != nil && !drawn[u.Key]:
				drawn[u.Key] = true
				kept = append(kept, u.drawn())
			}
		}
		var top []any
		for _, u := range slices.Backward(rows) {
			if u.List == name && u.Row != nil && !drawn[u.Key] {
				top = append(top, u.drawn())
			}
		}
		b[name] = append(top, kept...)
	}
	return encode(b, value)
}

func (u UserRow) drawn() any {
	r, _ := decode(u.Row).(map[string]any)
	if r == nil {
		r = map[string]any{}
	}
	r[OwnField] = u.Key
	return r
}

func listsOf(rows []UserRow) (names []string) {
	for _, u := range rows {
		if !slices.Contains(names, u.List) {
			names = append(names, u.List)
		}
	}
	return names
}

// WithoutUserRows turns a bundle an agent built from what it was handed back into the agent's own: typed rows are left out, and an edited row
// becomes the agent's row again, as in stored. Rows are known by OwnField, or, when the agent dropped that, by looking the same as the owner's row.
// again names the deleted rows next still holds; they stay deleted.
func WithoutUserRows(stored, next json.RawMessage, rows []UserRow) (value json.RawMessage, again []string) {
	b, ok := decode(next).(map[string]any)
	if !ok {
		return next, nil
	}
	changed := false
	for name, v := range b {
		list, ok := v.([]any)
		if !ok {
			continue
		}
		byKey, byLook := map[string]UserRow{}, map[string]UserRow{}
		for _, u := range rows {
			if u.List == name {
				byKey[u.Key] = u
				if u.Row != nil {
					if d := u.drawn().(map[string]any); d["id"] == nil {
						byLook[RowKey(d)] = u
					}
				}
			}
		}
		out := make([]any, 0, len(list))
		for _, row := range list {
			r, _ := row.(map[string]any)
			own, tagged := r[OwnField].(string)
			if _, ok := r[OwnField]; ok {
				delete(r, OwnField)
				changed = true
			}
			u, known := byKey[own]
			if !tagged && RowID(row) != "" && FindRow(stored, name, RowID(row)) == nil {
				u, known = byLook[RowID(row)]
			}
			switch {
			case strings.HasPrefix(own, OwnPrefix) || (known && strings.HasPrefix(u.Key, OwnPrefix)):
				changed = true
				continue
			case known && RowID(row) != u.Key:
				changed = true
				if was := FindRow(stored, name, u.Key); was != nil && !slices.ContainsFunc(list, func(x any) bool { return RowID(x) == u.Key }) {
					out = append(out, was)
				}
				continue
			}
			if d, ok := byKey[RowID(row)]; ok && d.Row == nil {
				t, _ := r["title"].(string)
				again = append(again, t)
			}
			out = append(out, row)
		}
		b[name] = out
	}
	if !changed {
		return next, again
	}
	return encode(b, next), again
}

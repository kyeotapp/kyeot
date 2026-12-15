package store

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
)

// A list mark moves one row of a bundle between sibling lists, or drops it, without the agent.
// The stored bundle stays as the agent wrote it; Data lays the marks over it, so a later data.put keeps them.
type Mark struct {
	Key   string   `json:"key"`   // RowKey of the row
	To    string   `json:"to"`    // sibling list it goes to the front of; "" drops it
	Among []string `json:"among"` // lists it is taken out of
	At    int64    `json:"at"`
}

// MaxMarks is how many marks one bundle keeps; the oldest go first.
const MaxMarks = 500

// SetMark records the owner's mark for one row, replacing an earlier one for the same row.
func (s *Store) SetMark(ownerID, agentID, bundle string, m Mark) error {
	among, err := json.Marshal(m.Among)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO list_marks (owner_id, agent_id, bundle, key, target, among, at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(agent_id, bundle, key) DO UPDATE SET owner_id = excluded.owner_id, target = excluded.target, among = excluded.among, at = excluded.at`,
		ownerID, agentID, bundle, m.Key, m.To, string(among), now()); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM list_marks WHERE agent_id = ? AND bundle = ? AND key NOT IN
		(SELECT key FROM list_marks WHERE agent_id = ? AND bundle = ? ORDER BY at DESC, rowid DESC LIMIT ?)`,
		agentID, bundle, agentID, bundle, MaxMarks); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearMark forgets the mark for one row: the row shows where the agent put it.
func (s *Store) ClearMark(agentID, bundle, key string) error {
	_, err := s.db.Exec(`DELETE FROM list_marks WHERE agent_id = ? AND bundle = ? AND key = ?`, agentID, bundle, key)
	return err
}

// marks returns the agent's marks by bundle, oldest first.
func (s *Store) marks(agentID string) (map[string][]Mark, error) {
	rows, err := s.db.Query(`SELECT bundle, key, target, among, at FROM list_marks WHERE agent_id = ? ORDER BY at, rowid`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Mark{}
	for rows.Next() {
		var bundle, among string
		var m Mark
		if err := rows.Scan(&bundle, &m.Key, &m.To, &among, &m.At); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(among), &m.Among)
		out[bundle] = append(out[bundle], m)
	}
	return out, rows.Err()
}

// RowKey names a list row: the address it opens (its link, or the link part of its sheet), else its title.
// The app computes the same key (app/src/ui/listMarks.ts).
func RowKey(row any) string {
	r, ok := row.(map[string]any)
	if !ok {
		return ""
	}
	switch l := r["link"].(type) {
	case string:
		if l != "" {
			return l
		}
	case map[string]any:
		if u, ok := l["url"].(string); ok && u != "" {
			return u
		}
		if sheet, ok := l["sheet"].([]any); ok {
			for _, b := range sheet {
				if x, ok := b.(map[string]any); ok && x["type"] == "link" {
					if u, ok := x["url"].(string); ok && u != "" {
						return u
					}
				}
			}
		}
	}
	if u, ok := r["url"].(string); ok && u != "" {
		return u
	}
	if t, ok := r["title"].(string); ok && t != "" {
		return "title:" + t
	}
	return ""
}

// ApplyMarks lays marks over a bundle, in order. Every object holding one of a mark's lists counts, so topic copies move too.
// A value that is not JSON comes back unchanged.
func ApplyMarks(value json.RawMessage, marks []Mark) json.RawMessage {
	if len(marks) == 0 {
		return value
	}
	d := json.NewDecoder(bytes.NewReader(value))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return value
	}
	for _, m := range marks {
		v = applyMark(v, m)
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return value
	}
	return bytes.TrimRight(b.Bytes(), "\n")
}

func applyMark(v any, m Mark) any {
	switch x := v.(type) {
	case map[string]any:
		if _, ok := x[m.To].([]any); m.To == "" || ok || x[m.To] == nil {
			var found []any
			out := m.Among
			if m.To != "" {
				out = append(slices.Clone(m.Among), m.To) // a copy already in to moves to the front, not doubled
			}
			for _, name := range out {
				list, ok := x[name].([]any)
				if !ok {
					continue
				}
				keep := make([]any, 0, len(list))
				for _, row := range list {
					if RowKey(row) != m.Key {
						keep = append(keep, row)
					} else if !slices.ContainsFunc(found, func(f any) bool { return reflect.DeepEqual(f, row) }) {
						found = append(found, row)
					}
				}
				x[name] = keep
			}
			if len(found) > 0 && m.To != "" {
				list, _ := x[m.To].([]any)
				x[m.To] = append(found, list...)
			}
		}
		for k, child := range x {
			x[k] = applyMark(child, m)
		}
		return x
	case []any:
		for i, child := range x {
			x[i] = applyMark(child, m)
		}
		return x
	}
	return v
}

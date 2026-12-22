package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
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
	Seen  bool     `json:"-"` // the agent read its bundles since the mark was set
}

// MaxMarks is how many marks one bundle keeps; the oldest go first.
const MaxMarks = 500

// MaxMarkKey is the longest row key a mark takes.
const MaxMarkKey = 2048

// SetMark records the owner's mark for one row and returns the mark it replaced (nil if none). m nil forgets the mark.
func (s *Store) SetMark(ownerID, agentID, bundle, key string, m *Mark) (prev *Mark, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var p Mark
	var among string
	switch err := tx.QueryRow(`SELECT target, among, at FROM list_marks WHERE agent_id = ? AND bundle = ? AND key = ?`, agentID, bundle, key).Scan(&p.To, &among, &p.At); {
	case err == nil:
		p.Key = key
		json.Unmarshal([]byte(among), &p.Among)
		prev = &p
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	if m == nil {
		if _, err := tx.Exec(`DELETE FROM list_marks WHERE agent_id = ? AND bundle = ? AND key = ?`, agentID, bundle, key); err != nil {
			return nil, err
		}
		return prev, tx.Commit()
	}
	a, err := json.Marshal(m.Among)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO list_marks (owner_id, agent_id, bundle, key, target, among, at, seen) VALUES (?, ?, ?, ?, ?, ?, ?, 0)
		ON CONFLICT(agent_id, bundle, key) DO UPDATE SET owner_id = excluded.owner_id, target = excluded.target, among = excluded.among, at = excluded.at, seen = 0`,
		ownerID, agentID, bundle, key, m.To, string(a), now()); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM list_marks WHERE agent_id = ? AND bundle = ? AND key NOT IN
		(SELECT key FROM list_marks WHERE agent_id = ? AND bundle = ? ORDER BY at DESC, rowid DESC LIMIT ?)`,
		agentID, bundle, agentID, bundle, MaxMarks); err != nil {
		return nil, err
	}
	return prev, tx.Commit()
}

// Marks returns the agent's marks by bundle, oldest first.
func (s *Store) Marks(agentID string) (map[string][]Mark, error) {
	rows, err := s.db.Query(`SELECT bundle, key, target, among, at, seen FROM list_marks WHERE agent_id = ? ORDER BY at, rowid`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Mark{}
	for rows.Next() {
		var bundle, among string
		var m Mark
		if err := rows.Scan(&bundle, &m.Key, &m.To, &among, &m.At, &m.Seen); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(among), &m.Among)
		out[bundle] = append(out[bundle], m)
	}
	return out, rows.Err()
}

// MarksSeen records that the agent was handed its bundles with the marks laid over: from here on, a row it leaves out was left out on purpose.
func (s *Store) MarksSeen(agentID string) error {
	_, err := s.db.Exec(`UPDATE list_marks SET seen = 1 WHERE agent_id = ? AND seen = 0`, agentID)
	return err
}

// KeepMoved puts back rows the user moved that the agent's put leaves out because it was built from a copy read before the move.
// before is the value with marks laid over. The row returns to the front of the same list of the same object, so topic copies return too.
// Rows of marks the agent has seen stay out. next comes back unchanged when nothing is missing.
func KeepMoved(before, next json.RawMessage, marks []Mark) json.RawMessage {
	marks = slices.DeleteFunc(slices.Clone(marks), func(m Mark) bool { return m.Seen || m.To == "" })
	if len(marks) == 0 {
		return next
	}
	b, a := decode(before), decode(next)
	if b == nil || a == nil || !keepMoved(b, a, marks) {
		return next
	}
	return encode(a, next)
}

func keepMoved(before, next any, marks []Mark) (changed bool) {
	switch b := before.(type) {
	case map[string]any:
		a, ok := next.(map[string]any)
		if !ok {
			return false
		}
		for _, m := range marks {
			from, _ := b[m.To].([]any)
			to, isList := a[m.To].([]any)
			if !isList && a[m.To] != nil {
				continue
			}
			has := func(name string) bool {
				list, _ := a[name].([]any)
				return slices.ContainsFunc(list, func(row any) bool { return RowKey(row) == m.Key })
			}
			if has(m.To) || slices.ContainsFunc(m.Among, has) {
				continue
			}
			var rows []any
			for _, row := range from {
				if RowKey(row) == m.Key {
					rows = append(rows, row)
				}
			}
			if len(rows) > 0 {
				a[m.To] = append(rows, to...)
				changed = true
			}
		}
		for k, child := range b {
			changed = keepMoved(child, a[k], marks) || changed
		}
	case []any:
		a, ok := next.([]any)
		if !ok {
			return false
		}
		for _, child := range b {
			id := itemID(child)
			if id == "" {
				continue
			}
			if i := slices.IndexFunc(a, func(x any) bool { return itemID(x) == id }); i >= 0 {
				changed = keepMoved(child, a[i], marks) || changed
			}
		}
	}
	return changed
}

// itemID names a pick item such as a topic: its key, else its label.
func itemID(v any) string {
	o, _ := v.(map[string]any)
	for _, k := range []string{"key", "label"} {
		if s, ok := o[k].(string); ok && s != "" {
			return k + ":" + s
		}
	}
	return ""
}

// decode keeps numbers as written; nil when v is not JSON.
func decode(v json.RawMessage) any {
	d := json.NewDecoder(bytes.NewReader(v))
	d.UseNumber()
	var out any
	if d.Decode(&out) != nil {
		return nil
	}
	return out
}

func encode(v any, orElse json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return orElse
	}
	return bytes.TrimRight(b.Bytes(), "\n")
}

// SettleMarks runs when the agent puts a bundle; before is the value it was shown, marks laid over.
// A mark goes when its row is not in the new value (nothing left to move), or when a row it kept out of sight
// comes back (the user saved it again). A moved row the agent writes again keeps its mark.
func (s *Store) SettleMarks(agentID, bundle string, before, next json.RawMessage, marks []Mark) error {
	if len(marks) == 0 {
		return nil
	}
	var b, a any
	json.Unmarshal(before, &b)
	json.Unmarshal(next, &a)
	for _, m := range marks {
		lists := m.Among
		if m.To != "" {
			lists = append(slices.Clone(m.Among), m.To)
		}
		if keysIn(a, lists)[m.Key] && keysIn(b, lists)[m.Key] {
			continue
		}
		if _, err := s.db.Exec(`DELETE FROM list_marks WHERE agent_id = ? AND bundle = ? AND key = ?`, agentID, bundle, m.Key); err != nil {
			return err
		}
	}
	return nil
}

// keysIn collects the row keys of every list with one of these names, at any depth.
func keysIn(v any, lists []string) map[string]bool {
	out := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if list, ok := child.([]any); ok && slices.Contains(lists, k) {
					for _, row := range list {
						out[RowKey(row)] = true
					}
				}
				walk(child)
			}
		case []any:
			for _, child := range x {
				walk(child)
			}
		}
	}
	walk(v)
	return out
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

// ApplyMarks lays marks over a bundle in one walk. Every object holding one of a mark's lists counts, so topic copies move too.
// Later marks land in front of earlier ones. A value that is not JSON comes back unchanged.
func ApplyMarks(value json.RawMessage, marks []Mark) json.RawMessage {
	if len(marks) == 0 {
		return value
	}
	v := decode(value)
	if v == nil {
		return value
	}
	byKey := make(map[string]Mark, len(marks))
	var names []string
	for _, m := range marks {
		byKey[m.Key] = m
		for _, n := range append(slices.Clone(m.Among), m.To) {
			if n != "" && !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	applyMarks(v, marks, byKey, names)
	return encode(v, value)
}

func applyMarks(v any, marks []Mark, byKey map[string]Mark, names []string) {
	switch x := v.(type) {
	case map[string]any:
		usable := func(m Mark) bool { _, ok := x[m.To].([]any); return m.To == "" || ok || x[m.To] == nil } // to that is not a list leaves this object alone
		found := map[string][]any{}
		for _, name := range names {
			list, ok := x[name].([]any)
			if !ok {
				continue
			}
			keep := make([]any, 0, len(list))
			for _, row := range list {
				k := RowKey(row)
				m, marked := byKey[k]
				if !marked || !usable(m) || (name != m.To && !slices.Contains(m.Among, name)) {
					keep = append(keep, row)
					continue
				}
				if !slices.ContainsFunc(found[k], func(f any) bool { return reflect.DeepEqual(f, row) }) {
					found[k] = append(found[k], row) // a copy already in to moves to the front, not doubled
				}
			}
			x[name] = keep
		}
		for _, m := range marks {
			if rows := found[m.Key]; len(rows) > 0 && m.To != "" {
				list, _ := x[m.To].([]any)
				x[m.To] = append(slices.Clone(rows), list...)
			}
		}
		for _, child := range x {
			applyMarks(child, marks, byKey, names)
		}
	case []any:
		for _, child := range x {
			applyMarks(child, marks, byKey, names)
		}
	}
}

package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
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
	lists := m.Among
	if prev != nil && slices.Contains(m.Among, prev.To) { // a second move before the agent wrote the first one down: the stored row is still where the first took it from
		for _, l := range prev.Among {
			if !slices.Contains(lists, l) {
				lists = append(slices.Clone(lists), l)
			}
		}
	}
	a, err := json.Marshal(lists)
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

// MarksSeen records that the agent was handed data, its bundles with the marks laid over: a row it leaves out from here on was left out on purpose.
// A mark whose row is not in what it was handed (an open draft without it) stays unseen.
func (s *Store) MarksSeen(agentID string, data map[string]DataRow) error {
	all, err := s.Marks(agentID)
	if err != nil {
		return err
	}
	for bundle, marks := range all {
		marks = slices.DeleteFunc(marks, func(m Mark) bool { return m.Seen || m.To == "" })
		if len(marks) == 0 {
			continue
		}
		v := decode(data[bundle].Value)
		for _, m := range marks {
			if !keysIn(v, append(slices.Clone(m.Among), m.To))[m.Key] {
				continue
			}
			if _, err := s.db.Exec(`UPDATE list_marks SET seen = 1 WHERE agent_id = ? AND bundle = ? AND key = ?`, agentID, bundle, m.Key); err != nil {
				return err
			}
		}
	}
	return nil
}

// KeepMoved puts back rows the user moved that next leaves out because it was built from a copy read before the move.
// stored is the bundle as kept, without marks: the row returns to the front of the list it is in there, topic copies too, and the mark
// moves it from there, so forgetting the mark still undoes the move. Rows the agent has seen moved, or put in some other list, are left alone.
// It returns next unchanged and 0 when nothing is missing, else the new value and how many rows came back.
func KeepMoved(stored, next json.RawMessage, marks []Mark) (json.RawMessage, int) {
	marks = slices.DeleteFunc(slices.Clone(marks), func(m Mark) bool { return m.Seen || m.To == "" })
	if len(marks) == 0 {
		return next, 0
	}
	b, a := decode(stored), decode(next)
	kept := map[string]bool{}
	if b == nil || a == nil {
		return next, 0
	}
	if keepMoved(b, a, marks, kept); len(kept) == 0 {
		return next, 0
	}
	return encode(a, next), len(kept)
}

func keepMoved(stored, next any, marks []Mark, kept map[string]bool) {
	switch b := stored.(type) {
	case map[string]any:
		a, ok := next.(map[string]any)
		if !ok {
			return
		}
		for _, m := range marks {
			if hasRow(a, b, m) {
				continue
			}
			for _, name := range append(slices.Clone(m.Among), m.To) {
				rows := rowsOf(b[name], m.Key)
				to, isList := a[name].([]any)
				if len(rows) == 0 || (!isList && a[name] != nil) {
					continue
				}
				a[name] = append(rows, to...)
				kept[m.Key] = true
				break
			}
		}
		for k, child := range b {
			keepMoved(child, a[k], marks, kept)
		}
	case []any:
		a, ok := next.([]any)
		if !ok {
			return
		}
		for _, child := range b {
			id := itemID(child)
			if i := slices.IndexFunc(a, func(x any) bool { return id != "" && itemID(x) == id }); i >= 0 {
				keepMoved(child, a[i], marks, kept)
			}
		}
	}
}

// hasRow tells whether next still holds the marked row, in any list. A copy the mark does not touch that was there before says nothing.
func hasRow(next, stored map[string]any, m Mark) bool {
	for name, v := range next {
		ours := name == m.To || slices.Contains(m.Among, name)
		if len(rowsOf(v, m.Key)) > 0 && (ours || len(rowsOf(stored[name], m.Key)) == 0) {
			return true
		}
	}
	return false
}

func rowsOf(list any, key string) (rows []any) {
	l, _ := list.([]any)
	for _, row := range l {
		if RowKey(row) == key {
			rows = append(rows, row)
		}
	}
	return rows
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

// Overruled names the rows next puts back in a list the user moved them out of, while their mark stays (SettleMarks keeps it):
// the mark still shows them where the user put them, so the agent's move did not happen. before is the value it was shown, marks laid over.
// Each row is named by its title, else its key, once.
func Overruled(before, next json.RawMessage, marks []Mark) []string {
	var b, a any
	json.Unmarshal(before, &b)
	json.Unmarshal(next, &a)
	var out []string
	for _, m := range marks {
		if m.To == "" {
			continue
		}
		lists := append(slices.Clone(m.Among), m.To)
		if !keysIn(a, lists)[m.Key] || !keysIn(b, lists)[m.Key] || keysIn(a, []string{m.To})[m.Key] {
			continue
		}
		name := m.Key
		if t, ok := rowIn(a, m.Among, m.Key)["title"].(string); ok && t != "" {
			name = t
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// MovedFrom maps the key of each row the owner moved somewhere to the list of the stored bundle (as the agent wrote it, at any depth)
// that still holds it among the lists the mark takes it out of: forgetting the mark puts the row back there. Marks whose row the
// bundle holds nowhere they cover, or already in to, are left out.
func MovedFrom(stored json.RawMessage, marks []Mark) map[string]string {
	v := decode(stored)
	out := map[string]string{}
	for _, m := range marks {
		if m.To == "" || keysIn(v, []string{m.To})[m.Key] {
			continue
		}
		for _, name := range m.Among {
			if keysIn(v, []string{name})[m.Key] {
				out[m.Key] = name
				break
			}
		}
	}
	return out
}

// rowIn finds the first row with this key in a list with one of these names, at any depth.
func rowIn(v any, lists []string, key string) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		for _, name := range lists {
			if rows := rowsOf(x[name], key); len(rows) > 0 {
				r, _ := rows[0].(map[string]any)
				return r
			}
		}
		for _, child := range x {
			if r := rowIn(child, lists, key); r != nil {
				return r
			}
		}
	case []any:
		for _, child := range x {
			if r := rowIn(child, lists, key); r != nil {
				return r
			}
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
		for _, m := range marks {
			if m.To != "" && !strings.HasPrefix(m.Key, "title:") { // an address names one article: the copy already in to stands for the others
				if rows := rowsOf(x[m.To], m.Key); len(rows) > 0 {
					found[m.Key] = rows[:1]
				}
			}
		}
		there := map[string]bool{}
		for k, rows := range found {
			there[k] = len(rows) > 0
		}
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
				if !there[k] && !slices.ContainsFunc(found[k], func(f any) bool { return reflect.DeepEqual(f, row) }) {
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

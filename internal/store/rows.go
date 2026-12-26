package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// A UserRow is one row of a list the owner types into: a note they typed, an agent's row they edited or deleted, or an agent's row as it came,
// kept only for when it was first seen. The stored bundle stays as the agent wrote it; Data lays these over it, so a later data.put cannot undo
// what the owner did. The owner always wins.
type UserRow struct {
	bundle string
	List   string
	Key    string          // OwnPrefix + id for a typed row, else RowID of the agent's row
	Row    json.RawMessage // as drawn, set when the owner typed or edited it
	Text   string          // the whole note as the owner wrote it; Row has it cut up
	Gone   bool            // deleted by the owner
	Made   int64
	Edited int64
	Look   string // RowKey of a note as the agent first wrote it (note.add), empty for the owner's own
	Agent  bool   // the agent wrote the text last, asked to in a conversation (note.add)

	Remind       int64   // when to push it to the owner again, 0: never
	Digest       *Digest // what the agent made of its link, kept apart from the text
	Digesting    bool    // the agent is reading the link now
	DigestFailed bool    // it ended without a summary
}

// Digest is an agent's summary of the web page a note links to.
type Digest struct {
	Lines []string `json:"lines"`
	Tags  []string `json:"tags,omitempty"`
	URL   string   `json:"url"`
}

// NoteList is how the owner keeps a notes list. By is edited, made or title.
type NoteList struct {
	By     string `json:"by"`
	Up     bool   `json:"up"`
	Find   bool   `json:"find"`   // the agent may read the notes when asked in a conversation
	Digest bool   `json:"digest"` // summarize a link as soon as it is written down
}

// NewNoteList is a list the owner has set nothing for.
var NewNoteList = NoteList{By: "edited"}

// OwnPrefix starts the key of a row the owner typed. No agent row has it: RowID gives an id, an address or a title.
const OwnPrefix = "note:"

// OwnField is an object the server adds to rows it hands out: made and edited (ms), and for a row the owner typed or edited also key and text.
// An agent's put may carry it back; it is never stored.
const OwnField = "own"

const (
	MaxTypedRows   = 300       // typed rows in one list
	MaxTypedBytes  = 256 << 10 // text typed or edited in one list
	MaxDeletedRows = 500       // deletions remembered per bundle; the oldest go first
)

// ErrTooManyRows: the list already holds MaxTypedRows typed rows or MaxTypedBytes of text.
var ErrTooManyRows = errors.New("too many rows")

// SetUserRow saves a typed or edited row, or its deletion (row nil). byAgent: the agent wrote it for the owner.
func (s *Store) SetUserRow(ownerID, agentID, bundle, list, key, text string, row json.RawMessage, byAgent bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if row == nil && strings.HasPrefix(key, OwnPrefix) {
		var look string
		err := tx.QueryRow(`DELETE FROM user_rows WHERE agent_id = ? AND bundle = ? AND list = ? AND key = ? RETURNING look`, agentID, bundle, list, key).Scan(&look)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if look == "" {
			return tx.Commit()
		}
		// The agent may still have it in a copy of its own: remember it as deleted, like a row of the agent's. A row it has now by that name is another one.
		if _, err := tx.Exec(`INSERT OR IGNORE INTO user_rows (owner_id, agent_id, bundle, list, key, gone, made, edited) VALUES (?, ?, ?, ?, ?, 1, ?, ?)`, ownerID, agentID, bundle, list, look, now(), now()); err != nil {
			return err
		}
		return tx.Commit()
	}
	at, look := now(), ""
	if byAgent {
		look = RowKey(decode(row))
	}
	if _, err := tx.Exec(`INSERT INTO user_rows (owner_id, agent_id, bundle, list, key, row, text, gone, made, edited, by_agent, look) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(agent_id, bundle, list, key) DO UPDATE SET owner_id = excluded.owner_id, row = excluded.row, text = excluded.text, gone = excluded.gone, edited = excluded.edited, by_agent = excluded.by_agent,
			remind = CASE WHEN excluded.gone THEN 0 ELSE remind END`,
		ownerID, agentID, bundle, list, key, string(row), text, row == nil, at, at, byAgent, look); err != nil {
		return err
	}
	if row == nil {
		if _, err := tx.Exec(`DELETE FROM user_rows WHERE agent_id = ? AND bundle = ? AND gone = 1 AND rowid NOT IN
			(SELECT rowid FROM user_rows WHERE agent_id = ? AND bundle = ? AND gone = 1 ORDER BY edited DESC, rowid DESC LIMIT ?)`, agentID, bundle, agentID, bundle, MaxDeletedRows); err != nil {
			return err
		}
		return tx.Commit()
	}
	var n, size int
	if err := tx.QueryRow(`SELECT count(*) FILTER (WHERE substr(key, 1, ?) = ?), coalesce(sum(length(CAST(text AS BLOB))), 0) FROM user_rows WHERE agent_id = ? AND bundle = ? AND list = ?`,
		len(OwnPrefix), OwnPrefix, agentID, bundle, list).Scan(&n, &size); err != nil {
		return err
	}
	if n > MaxTypedRows || size > MaxTypedBytes {
		return ErrTooManyRows
	}
	return tx.Commit()
}

// SeeRows records when each row of a list the agent put was first seen, and forgets the untouched ones it no longer has.
func (s *Store) SeeRows(ownerID, agentID, bundle, list string, value json.RawMessage) error {
	b, _ := decode(value).(map[string]any)
	rows, _ := b[list].([]any)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at, here := now(), map[string]bool{}
	for _, r := range rows {
		k := RowID(r)
		if k == "" || len(k) > MaxMarkKey || here[k] {
			continue
		}
		here[k] = true
		if _, err := tx.Exec(`INSERT OR IGNORE INTO user_rows (owner_id, agent_id, bundle, list, key, made, edited) VALUES (?, ?, ?, ?, ?, ?, ?)`, ownerID, agentID, bundle, list, k, at, at); err != nil {
			return err
		}
	}
	have, err := s.userRows(tx, agentID)
	if err != nil {
		return err
	}
	for _, u := range have[bundle] {
		if u.List == list && u.Row == nil && !u.Gone && u.Remind == 0 && u.Digest == nil && !here[u.Key] {
			if _, err := tx.Exec(`DELETE FROM user_rows WHERE agent_id = ? AND bundle = ? AND list = ? AND key = ?`, agentID, bundle, list, u.Key); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// DropUserRows forgets everything the owner did to a bundle's rows, when they delete the bundle themselves.
func (s *Store) DropUserRows(agentID, bundle string) error {
	for _, q := range []string{`DELETE FROM user_rows WHERE agent_id = ? AND bundle = ?`, `DELETE FROM note_lists WHERE agent_id = ? AND bundle = ?`} {
		if _, err := s.db.Exec(q, agentID, bundle); err != nil {
			return err
		}
	}
	return nil
}

// UserRows returns the owner's rows by bundle, oldest first.
func (s *Store) UserRows(agentID string) (map[string][]UserRow, error) {
	return s.userRows(s.db, agentID)
}

func (s *Store) userRows(db interface {
	Query(string, ...any) (*sql.Rows, error)
}, agentID string) (map[string][]UserRow, error) {
	rows, err := db.Query(`SELECT bundle, list, key, row, text, gone, made, edited, by_agent, look, remind, digest, digest_task <> '',
		EXISTS (SELECT 1 FROM tasks WHERE id = digest_task AND state IN ('running', 'waiting')) FROM user_rows WHERE agent_id = ? ORDER BY made, user_rows.rowid`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]UserRow{}
	for rows.Next() {
		var bundle, row, digest string
		var asked, open bool
		var u UserRow
		if err := rows.Scan(&bundle, &u.List, &u.Key, &row, &u.Text, &u.Gone, &u.Made, &u.Edited, &u.Agent, &u.Look, &u.Remind, &digest, &asked, &open); err != nil {
			return nil, err
		}
		if row != "" {
			u.Row = json.RawMessage(row)
		}
		if digest != "" {
			json.Unmarshal([]byte(digest), &u.Digest)
		}
		u.Digesting, u.DigestFailed = open, asked && !open
		u.bundle = bundle
		out[bundle] = append(out[bundle], u)
	}
	return out, rows.Err()
}

// SetNoteList saves how the owner keeps a list.
func (s *Store) SetNoteList(ownerID, agentID, bundle, list string, n NoteList) error {
	_, err := s.db.Exec(`INSERT INTO note_lists (owner_id, agent_id, bundle, list, by, up, find, digest) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(agent_id, bundle, list) DO UPDATE SET owner_id = excluded.owner_id, by = excluded.by, up = excluded.up, find = excluded.find, digest = excluded.digest`,
		ownerID, agentID, bundle, list, n.By, n.Up, n.Find, n.Digest)
	return err
}

// NoteLists returns what the owner set, by bundle, then list.
func (s *Store) NoteLists(agentID string) (map[string]map[string]NoteList, error) {
	rows, err := s.db.Query(`SELECT bundle, list, by, up, find, digest FROM note_lists WHERE agent_id = ?`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]NoteList{}
	for rows.Next() {
		var bundle, list string
		var n NoteList
		if err := rows.Scan(&bundle, &list, &n.By, &n.Up, &n.Find, &n.Digest); err != nil {
			return nil, err
		}
		if out[bundle] == nil {
			out[bundle] = map[string]NoteList{}
		}
		out[bundle][list] = n
	}
	return out, rows.Err()
}

// SetRemind sets when a row is pushed to the owner again (0: never). ErrNotFound if there is no such row.
func (s *Store) SetRemind(agentID, bundle, list, key string, at int64) error {
	return s.updateRow(`UPDATE user_rows SET remind = ? WHERE agent_id = ? AND bundle = ? AND list = ? AND key = ? AND gone = 0`, at, agentID, bundle, list, key)
}

// AskDigest records the task that is to summarize a row's link.
func (s *Store) AskDigest(agentID, bundle, list, key, task string) error {
	return s.updateRow(`UPDATE user_rows SET digest_task = ? WHERE agent_id = ? AND bundle = ? AND list = ? AND key = ? AND gone = 0`, task, agentID, bundle, list, key)
}

func (s *Store) updateRow(q string, args ...any) error {
	r, err := s.db.Exec(q, args...)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DigestTask tells whether a task was started to summarize a row's link.
func (s *Store) DigestTask(task string) bool {
	var n int
	return s.db.QueryRow(`SELECT 1 FROM user_rows WHERE digest_task = ?`, task).Scan(&n) == nil
}

// SetDigest stores what the task made of the link.
func (s *Store) SetDigest(task string, d Digest) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return s.updateRow(`UPDATE user_rows SET digest = ?, digest_task = '' WHERE digest_task = ?`, string(raw), task)
}

// A DueRow is a row whose reminder has come.
type DueRow struct {
	OwnerID, AgentID, Bundle, List, Key string
	At                                  int64
}

// DueRows returns the rows whose reminder has come by at. SetRemind with 0 forgets one.
func (s *Store) DueRows(at int64) (due []DueRow, err error) {
	rows, err := s.db.Query(`SELECT owner_id, agent_id, bundle, list, key, remind FROM user_rows WHERE remind > 0 AND remind <= ? AND gone = 0 ORDER BY remind`, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d DueRow
		if err := rows.Scan(&d.OwnerID, &d.AgentID, &d.Bundle, &d.List, &d.Key, &d.At); err != nil {
			return due, err
		}
		due = append(due, d)
	}
	return due, rows.Err()
}

// RowRef names a row in a push without giving away its address or title.
func RowRef(bundle, list, key string) string {
	sum := sha256.Sum256([]byte(bundle + "." + list + "\n" + key))
	return hex.EncodeToString(sum[:8])
}

// ForAgent leaves out what only the owner wrote: their notes reach the agent when they ask for something, never with its screens.
func ForAgent(rows []UserRow) []UserRow {
	return slices.DeleteFunc(slices.Clone(rows), func(u UserRow) bool { return u.Row != nil && !u.Agent })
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

// maxPreview is the longest second line drawn under a note's title, in characters.
const maxPreview = 200

// TypedRow is the row for a note: its first line is the title, the rest the second line, and it opens the first web address in it.
// base is the agent's row being edited, whose other fields stay; nil for a typed row. A sheet with more than a link in it stays while the note keeps its address or names none.
func TypedRow(text string, base map[string]any) json.RawMessage {
	r := map[string]any{}
	for k, v := range base {
		r[k] = v
	}
	delete(r, OwnField)
	delete(r, "subtitle")
	title, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	r["title"] = strings.TrimSpace(title)
	if rest = strings.Join(strings.Fields(rest), " "); rest != "" {
		r["subtitle"] = firstRunes(rest, maxPreview)
	}
	raw, host := FirstAddress(text)
	if raw == "" {
		if onlyLink(base) {
			delete(r, "link")
		}
		return encode(r, nil)
	}
	if rest == "" {
		r["subtitle"] = host
	}
	if base["link"] == nil || RowKey(base) != raw {
		r["link"] = map[string]any{"title": host, "sheet": []any{map[string]any{"type": "link", "title": host, "url": raw}}}
	}
	return encode(r, nil)
}

// FirstAddress is the first web address in a note and its host, both empty when there is none.
func FirstAddress(text string) (address, host string) {
	raw := strings.TrimRight(webAddress.FindString(text), ".,)")
	u, err := url.Parse(raw)
	if raw == "" || err != nil || u.Host == "" {
		return "", ""
	}
	return raw, firstRunes(strings.TrimPrefix(u.Host, "www."), 40)
}

func onlyLink(row map[string]any) bool {
	l, _ := row["link"].(map[string]any)
	sheet, _ := l["sheet"].([]any)
	if len(sheet) != 1 {
		return false
	}
	b, _ := sheet[0].(map[string]any)
	return b["type"] == "link"
}

func firstRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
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
			case u.Gone:
			case u.Row == nil:
				if r, ok := row.(map[string]any); ok {
					r[OwnField] = u.own()
				}
				kept = append(kept, row)
			case !drawn[u.Key]:
				drawn[u.Key] = true
				kept = append(kept, u.drawn())
			default: // another row the agent gave the same name
				kept = append(kept, row)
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

func (u UserRow) own() map[string]any {
	o := map[string]any{"made": u.Made, "edited": u.Edited, "ref": RowRef(u.bundle, u.List, u.Key)}
	if u.Row != nil {
		o["key"], o["text"] = u.Key, u.Text
	}
	if u.Remind > 0 {
		o["remind"] = u.Remind
	}
	if u.Digest != nil {
		o["digest"] = u.Digest
	}
	if u.Digesting {
		o["digesting"] = true
	}
	if u.DigestFailed {
		o["digestFailed"] = true
	}
	return o
}

func (u UserRow) drawn() any {
	r, _ := decode(u.Row).(map[string]any)
	if r == nil {
		r = map[string]any{}
	}
	r[OwnField] = u.own()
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
					if u.Look != "" {
						byLook[u.Look] = u
					}
				}
			}
		}
		out := make([]any, 0, len(list))
		for _, row := range list {
			r, _ := row.(map[string]any)
			mark, _ := r[OwnField].(map[string]any)
			own, tagged := mark["key"].(string)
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
			if d, ok := byKey[RowID(row)]; ok && d.Gone {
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

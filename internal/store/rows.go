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

	Remind  int64        // when to push it to the owner again, 0: never
	Digests []LinkDigest // what the agent made of its links, in the order they were first asked for, kept apart from the text
}

// Digest is an agent's summary of a web page a note links to.
type Digest struct {
	Lines []string `json:"lines"`
	Tags  []string `json:"tags,omitempty"`
	URL   string   `json:"url"`
}

// LinkDigest is where the summary of one link stands. A link asked again keeps its earlier lines meanwhile.
type LinkDigest struct {
	Digest
	State string `json:"state,omitempty"` // running: the agent is reading the page now, failed: it ended without a summary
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
		if err := forgetNote(tx, agentID, bundle, list, key); err != nil {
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
		if err := forgetNote(tx, agentID, bundle, list, key); err != nil {
			return err
		}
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

// forgetNote drops what hangs off a note that is being deleted: its links' summaries and the conversations that may read it.
func forgetNote(tx *sql.Tx, agentID, bundle, list, key string) error {
	for _, table := range []string{"note_digests", "note_grants"} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE agent_id = ? AND bundle = ? AND list = ? AND key = ?`, agentID, bundle, list, key); err != nil {
			return err
		}
	}
	return nil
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
		if u.List == list && u.Row == nil && !u.Gone && u.Remind == 0 && !u.summarized() && !here[u.Key] {
			if err := forgetNote(tx, agentID, bundle, list, u.Key); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM user_rows WHERE agent_id = ? AND bundle = ? AND list = ? AND key = ?`, agentID, bundle, list, u.Key); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// TouchNote makes a note the agent added count as made now: it asked for the same note again, and the app looks for one made since the request.
func (s *Store) TouchNote(agentID, bundle, list, key string) error {
	_, err := s.db.Exec(`UPDATE user_rows SET made = ? WHERE agent_id = ? AND bundle = ? AND list = ? AND key = ?`, now(), agentID, bundle, list, key)
	return err
}

// DropUserRows forgets everything the owner did to a bundle's rows, when they delete the bundle themselves.
func (s *Store) DropUserRows(agentID, bundle string) error {
	for _, table := range []string{"user_rows", "note_digests", "note_grants", "note_lists"} {
		if _, err := s.db.Exec(`DELETE FROM `+table+` WHERE agent_id = ? AND bundle = ?`, agentID, bundle); err != nil {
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
	digests, err := linkDigests(db.Query(`SELECT bundle, list, key, url, digest, CASE WHEN task = '' THEN '' WHEN
		EXISTS (SELECT 1 FROM tasks WHERE id = task AND state IN ('running', 'waiting')) THEN 'running' ELSE 'failed' END FROM note_digests WHERE agent_id = ? ORDER BY rowid`, agentID))
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT bundle, list, key, row, text, gone, made, edited, by_agent, look, remind FROM user_rows WHERE agent_id = ? ORDER BY made, user_rows.rowid`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]UserRow{}
	for rows.Next() {
		var bundle, row string
		var u UserRow
		if err := rows.Scan(&bundle, &u.List, &u.Key, &row, &u.Text, &u.Gone, &u.Made, &u.Edited, &u.Agent, &u.Look, &u.Remind); err != nil {
			return nil, err
		}
		if row != "" {
			u.Row = json.RawMessage(row)
		}
		u.bundle, u.Digests = bundle, digests[[3]string{bundle, u.List, u.Key}]
		out[bundle] = append(out[bundle], u)
	}
	return out, rows.Err()
}

// linkDigests reads the summaries by bundle, list and key.
func linkDigests(rows *sql.Rows, err error) (map[[3]string][]LinkDigest, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[3]string][]LinkDigest{}
	for rows.Next() {
		var note [3]string
		var url, digest string
		d := LinkDigest{Digest: Digest{Lines: []string{}}}
		if err := rows.Scan(&note[0], &note[1], &note[2], &url, &digest, &d.State); err != nil {
			return nil, err
		}
		if digest != "" {
			json.Unmarshal([]byte(digest), &d.Digest)
		}
		d.URL = url
		out[note] = append(out[note], d)
	}
	return out, rows.Err()
}

func (u UserRow) summarized() bool {
	return slices.ContainsFunc(u.Digests, func(d LinkDigest) bool { return len(d.Lines) > 0 })
}

// linked are the summaries of the links the note still has. An agent's untouched row has no text here, so all of its are.
func (u UserRow) linked() []LinkDigest {
	if u.Row == nil {
		return u.Digests
	}
	in := Addresses(u.Text)
	return slices.DeleteFunc(slices.Clone(u.Digests), func(d LinkDigest) bool { return !slices.Contains(in, d.URL) })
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

// AskDigest records the task that is to summarize one link of a row.
func (s *Store) AskDigest(ownerID, agentID, bundle, list, key, url, task string) error {
	_, err := s.db.Exec(`INSERT INTO note_digests (owner_id, agent_id, bundle, list, key, url, task) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET owner_id = excluded.owner_id, task = excluded.task`, ownerID, agentID, bundle, list, key, url, task)
	return err
}

// GrantNote lets one conversation read one note, whatever the list's find switch says.
func (s *Store) GrantNote(ownerID, agentID, task, bundle, list, key string) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO note_grants (task_id, owner_id, agent_id, bundle, list, key) VALUES (?, ?, ?, ?, ?, ?)`, task, ownerID, agentID, bundle, list, key)
	return err
}

// NoteGranted tells whether the owner opened the note to this conversation of the agent's and the agent is at work in it.
func (s *Store) NoteGranted(agentID, task, bundle, list, key string) bool {
	var n int
	return task != "" && s.db.QueryRow(`SELECT 1 FROM note_grants g JOIN tasks t ON t.id = g.task_id AND t.state IN ('running', 'waiting')
		WHERE g.task_id = ? AND g.agent_id = ? AND g.bundle = ? AND g.list = ? AND g.key = ?`, task, agentID, bundle, list, key).Scan(&n) == nil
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
	return s.db.QueryRow(`SELECT 1 FROM note_digests WHERE task = ?`, task).Scan(&n) == nil
}

// NoteDigestTasks are the tasks still summarizing links of one note, or of every note in the bundle when key is empty.
func (s *Store) NoteDigestTasks(agentID, bundle, list, key string) ([]string, error) {
	rows, err := s.db.Query(`SELECT task FROM note_digests JOIN tasks ON tasks.id = task WHERE note_digests.agent_id = ? AND bundle = ? AND (? = '' OR list = ? AND key = ?) AND state IN (?, ?)`,
		agentID, bundle, key, list, key, "running", "waiting")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SetDigest stores what the task made of the link it was given.
func (s *Store) SetDigest(task string, d Digest) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return s.updateRow(`UPDATE note_digests SET digest = ?, task = '' WHERE task = ?`, string(raw), task)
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

// ForGuest leaves out every written row, also a note the agent wrote down for the owner: what the agent may see while a room guest's request runs.
func ForGuest(rows []UserRow) []UserRow {
	return slices.DeleteFunc(slices.Clone(rows), func(u UserRow) bool { return u.Row != nil })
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

// The app finds the same addresses (app/src/lib/linkPreview.ts), so a summary lands on its link. testdata/addresses.json holds the shared examples.
var webAddress = regexp.MustCompile(`(?i)https?://[^\s\v\p{Z}\x{feff}<>"'「」]+`)

const addressTail = ".,;:!?)]}」』"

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
	all := Addresses(text)
	if len(all) == 0 {
		return "", ""
	}
	u, _ := url.Parse(all[0])
	return all[0], firstRunes(strings.TrimPrefix(u.Host, "www."), 40)
}

// Addresses are the web addresses in a note, each once, in order.
func Addresses(text string) (all []string) {
	for _, raw := range webAddress.FindAllString(text, -1) {
		raw = strings.TrimRight(raw, addressTail)
		if u, err := url.Parse(raw); err == nil && u.Host != "" && !slices.Contains(all, raw) {
			all = append(all, raw)
		}
	}
	return all
}

// NoteAddresses are the addresses the app shows for a row: those in the note, or in an agent's untouched row those it draws and the one it opens.
func NoteAddresses(u UserRow, stored json.RawMessage) []string {
	if u.Row != nil {
		return Addresses(u.Text)
	}
	return drawnAddresses(FindRow(stored, u.List, u.Key))
}

func drawnAddresses(r map[string]any) []string {
	title, _ := r["title"].(string)
	subtitle, _ := r["subtitle"].(string)
	return Addresses(title + "\n" + subtitle + "\n" + RowKey(r))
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
					r[OwnField] = u.own(drawnAddresses(r))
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

// own is what OwnField holds. links are the addresses the row shows, in order.
func (u UserRow) own(links []string) map[string]any {
	o := map[string]any{"made": u.Made, "edited": u.Edited, "ref": RowRef(u.bundle, u.List, u.Key)}
	if u.Look != "" { // note.add made it; stays when the owner edits it
		o["byAgent"] = true
	}
	if u.Row != nil {
		o["key"], o["text"] = u.Key, u.Text
	}
	if u.Remind > 0 {
		o["remind"] = u.Remind
	}
	all := u.linked()
	if len(all) == 0 {
		return o
	}
	o["digests"] = all
	// digest, digesting and digestFailed are the first link's, for apps that know one per note
	i := slices.IndexFunc(all, func(d LinkDigest) bool { return len(links) > 0 && d.URL == links[0] })
	if i < 0 {
		return o
	}
	first := all[i]
	if len(first.Lines) > 0 {
		o["digest"] = first.Digest
	}
	switch first.State {
	case "running":
		o["digesting"] = true
	case "failed":
		o["digestFailed"] = true
	}
	return o
}

func (u UserRow) drawn() any {
	r, _ := decode(u.Row).(map[string]any)
	if r == nil {
		r = map[string]any{}
	}
	r[OwnField] = u.own(Addresses(u.Text))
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

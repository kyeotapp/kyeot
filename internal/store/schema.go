package store

import (
	"database/sql"
	"encoding/json"
	"log"
)

const schema = `
CREATE TABLE IF NOT EXISTS owners (id TEXT PRIMARY KEY, name TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS agents (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL REFERENCES owners(id),
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  state TEXT NOT NULL DEFAULT 'offline',
  last_seen INTEGER,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tasks (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL REFERENCES owners(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  title TEXT NOT NULL,
  state TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id TEXT NOT NULL REFERENCES tasks(id),
  source TEXT NOT NULL,
  type TEXT NOT NULL,
  payload TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS events_by_task ON events(task_id, id);
CREATE TABLE IF NOT EXISTS rooms (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL REFERENCES owners(id),
  name TEXT NOT NULL,
  agent_id TEXT NOT NULL REFERENCES agents(id),
  routine_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS room_routines (
  room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  routine_id TEXT NOT NULL,
  position INTEGER NOT NULL,
  PRIMARY KEY (room_id, routine_id)
);
CREATE TABLE IF NOT EXISTS ui_screens (
  agent_id TEXT NOT NULL REFERENCES agents(id),
  screen_id TEXT NOT NULL,
  version INTEGER NOT NULL,
  spec TEXT NOT NULL,
  removed INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (agent_id, screen_id, version)
);
CREATE TABLE IF NOT EXISTS ui_parts (
  agent_id TEXT NOT NULL REFERENCES agents(id),
  part_id TEXT NOT NULL,
  version INTEGER NOT NULL,
  spec TEXT NOT NULL,
  removed INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (agent_id, part_id, version)
);
CREATE TABLE IF NOT EXISTS screen_tasks (
  owner_id TEXT NOT NULL REFERENCES owners(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  screen_id TEXT NOT NULL,
  task_id TEXT NOT NULL UNIQUE REFERENCES tasks(id),
  created_at INTEGER NOT NULL,
  PRIMARY KEY (agent_id, screen_id)
);
CREATE TABLE IF NOT EXISTS ui_drafts (
  owner_id TEXT NOT NULL REFERENCES owners(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  screen_id TEXT NOT NULL,
  spec TEXT,
  data TEXT NOT NULL DEFAULT '{}',
  want INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (agent_id, screen_id)
);
CREATE TABLE IF NOT EXISTS ui_layouts (
  agent_id TEXT PRIMARY KEY REFERENCES agents(id),
  tabs TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS ui_data (
  agent_id TEXT NOT NULL REFERENCES agents(id),
  name TEXT NOT NULL,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (agent_id, name)
);
CREATE TABLE IF NOT EXISTS list_marks (
  owner_id TEXT NOT NULL REFERENCES owners(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  bundle TEXT NOT NULL,
  key TEXT NOT NULL,
  target TEXT NOT NULL,
  among TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (agent_id, bundle, key)
);
CREATE TABLE IF NOT EXISTS user_rows (
  owner_id TEXT NOT NULL REFERENCES owners(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  bundle TEXT NOT NULL,
  list TEXT NOT NULL,
  key TEXT NOT NULL,
  row TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL DEFAULT '',
  gone INTEGER NOT NULL DEFAULT 0,
  made INTEGER NOT NULL,
  edited INTEGER NOT NULL,
  by_agent INTEGER NOT NULL DEFAULT 0,
  look TEXT NOT NULL DEFAULT '',
  remind INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (agent_id, bundle, list, key)
);
CREATE TABLE IF NOT EXISTS note_digests (
  owner_id TEXT NOT NULL REFERENCES owners(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  bundle TEXT NOT NULL,
  list TEXT NOT NULL,
  key TEXT NOT NULL,
  url TEXT NOT NULL,
  digest TEXT NOT NULL DEFAULT '',
  task TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (agent_id, bundle, list, key, url)
);
CREATE TABLE IF NOT EXISTS note_grants (
  task_id TEXT NOT NULL REFERENCES tasks(id),
  owner_id TEXT NOT NULL REFERENCES owners(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  bundle TEXT NOT NULL,
  list TEXT NOT NULL,
  key TEXT NOT NULL,
  PRIMARY KEY (task_id, bundle, list, key)
);
CREATE TABLE IF NOT EXISTS note_lists (
  owner_id TEXT NOT NULL REFERENCES owners(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  bundle TEXT NOT NULL,
  list TEXT NOT NULL,
  by TEXT NOT NULL,
  up INTEGER NOT NULL,
  find INTEGER NOT NULL,
  digest INTEGER NOT NULL,
  PRIMARY KEY (agent_id, bundle, list)
);
CREATE TABLE IF NOT EXISTS owner_tokens (
  token_hash TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL REFERENCES owners(id),
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS room_members (
  room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  owner_id TEXT NOT NULL REFERENCES owners(id),
  joined_at INTEGER NOT NULL,
  PRIMARY KEY (room_id, owner_id)
);
CREATE TABLE IF NOT EXISTS room_messages (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  owner_id TEXT NOT NULL REFERENCES owners(id),
  text TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS room_messages_by_room ON room_messages(room_id, id);
CREATE TABLE IF NOT EXISTS room_message_reactions (
  message_id INTEGER NOT NULL REFERENCES room_messages(id) ON DELETE CASCADE,
  owner_id TEXT NOT NULL REFERENCES owners(id),
  emoji TEXT NOT NULL,
  PRIMARY KEY (message_id, owner_id, emoji)
);
CREATE TABLE IF NOT EXISTS room_reports (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  owner_id TEXT NOT NULL,
  room_id TEXT NOT NULL,
  handler_id TEXT NOT NULL,
  target_id TEXT NOT NULL,
  message_id INTEGER NOT NULL DEFAULT 0,
  message_text TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  actions TEXT NOT NULL DEFAULT '',
  handled_at INTEGER
);
CREATE INDEX IF NOT EXISTS room_reports_by_handler ON room_reports(handler_id, id);
CREATE TABLE IF NOT EXISTS blocks (
  owner_id TEXT NOT NULL,
  blocked_id TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (owner_id, blocked_id)
);
CREATE TABLE IF NOT EXISTS agent_routines (
  agent_id TEXT NOT NULL REFERENCES agents(id),
  routine_id TEXT NOT NULL,
  name TEXT NOT NULL,
  last_run_at INTEGER NOT NULL,
  PRIMARY KEY (agent_id, routine_id)
);
CREATE TABLE IF NOT EXISTS routine_history (
  agent_id TEXT NOT NULL REFERENCES agents(id),
  routine_id TEXT NOT NULL,
  run_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  status TEXT NOT NULL,
  PRIMARY KEY (agent_id, routine_id, run_id)
);
CREATE TABLE IF NOT EXISTS devices (
  token TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  platform TEXT NOT NULL,
  env TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS relay_revoked_grants (
  token TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS relay_revocations (
  grant TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  retry_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS push_mutes (
  owner_id TEXT NOT NULL REFERENCES owners(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  off INTEGER NOT NULL DEFAULT 0,
  kinds TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (owner_id, agent_id)
);
CREATE TABLE IF NOT EXISTS inbox (
  owner_id TEXT NOT NULL REFERENCES owners(id),
  task_id TEXT NOT NULL REFERENCES tasks(id),
  at INTEGER NOT NULL,
  seen_at INTEGER NOT NULL,
  read_at INTEGER NOT NULL DEFAULT 0,
  removed INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (owner_id, task_id)
);
CREATE TABLE IF NOT EXISTS read_marks (
  owner_id TEXT NOT NULL REFERENCES owners(id),
  kind TEXT NOT NULL,
  target_id TEXT NOT NULL,
  seen_at INTEGER NOT NULL,
  PRIMARY KEY (owner_id, kind, target_id)
);
CREATE TABLE IF NOT EXISTS list_groups (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  name TEXT NOT NULL,
  position INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS server_state (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS list_prefs (
  owner_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  target_id TEXT NOT NULL,
  pin INTEGER,
  group_id TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (owner_id, kind, target_id)
);
CREATE TABLE IF NOT EXISTS link_previews (
  url TEXT PRIMARY KEY,
  json TEXT NOT NULL,
  fetched_at INTEGER NOT NULL,
  ok INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS idempotency_keys (
  owner_id TEXT NOT NULL,
  key TEXT NOT NULL,
  hash TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  status INTEGER,
  content_type TEXT NOT NULL DEFAULT '',
  body BLOB,
  PRIMARY KEY (owner_id, key)
);
`

// Adds only the columns missing from an already created DB.
var addColumns = []struct{ table, column, def string }{
	{"tasks", "room_id", "TEXT NOT NULL DEFAULT ''"},
	{"tasks", "routine_id", "TEXT NOT NULL DEFAULT ''"},
	{"tasks", "run_id", "TEXT NOT NULL DEFAULT ''"},
	{"agents", "report", "TEXT"},
	{"agents", "report_at", "INTEGER"},
	{"agents", "avatar", "TEXT NOT NULL DEFAULT ''"},
	{"list_prefs", "group_pos", "INTEGER NOT NULL DEFAULT 0"},
	{"agents", "info", "TEXT NOT NULL DEFAULT ''"},
	{"agents", "removed_at", "INTEGER"},
	{"tasks", "hidden_at", "INTEGER"},
	{"ui_layouts", "hidden", "TEXT NOT NULL DEFAULT '[]'"},
	{"ui_layouts", "locked", "TEXT NOT NULL DEFAULT '[]'"},
	{"ui_layouts", "off_order", "TEXT NOT NULL DEFAULT '[]'"},
	{"ui_layouts", "pick_hidden", "TEXT NOT NULL DEFAULT '[]'"},
	{"tasks", "title_source", "TEXT NOT NULL DEFAULT 'auto'"},
	{"room_members", "role", "TEXT NOT NULL DEFAULT 'member'"},
	{"tasks", "asked_by", "TEXT NOT NULL DEFAULT ''"},
	{"owners", "revoked_at", "INTEGER"},
	{"owners", "role", "TEXT NOT NULL DEFAULT ''"},
	{"agents", "features", "TEXT NOT NULL DEFAULT '[]'"},
	{"ui_data", "warnings", "TEXT NOT NULL DEFAULT '[]'"},
	{"uploads", "task_id", "TEXT NOT NULL DEFAULT ''"},
	{"uploads", "room_message_id", "INTEGER NOT NULL DEFAULT 0"},
	{"room_messages", "quote_id", "INTEGER NOT NULL DEFAULT 0"},
	{"room_messages", "quote_text", "TEXT NOT NULL DEFAULT ''"},
	{"room_messages", "edited_at", "INTEGER"},
	{"room_messages", "attachments", "TEXT NOT NULL DEFAULT '[]'"},
	{"owners", "avatar", "TEXT NOT NULL DEFAULT ''"},
	{"owners", "terms_version", "TEXT NOT NULL DEFAULT ''"},
	{"owners", "terms_at", "INTEGER"},
	{"rooms", "filter_off", "INTEGER NOT NULL DEFAULT 0"},
	{"room_messages", "removed_at", "INTEGER"},
	{"tasks", "via", "TEXT NOT NULL DEFAULT ''"},
	{"ui_layouts", "pinned", "TEXT NOT NULL DEFAULT '[]'"},
	{"ui_layouts", "home", "TEXT NOT NULL DEFAULT ''"},
	{"devices", "device_id", "TEXT NOT NULL DEFAULT ''"},
	{"devices", "relay_grant", "TEXT NOT NULL DEFAULT ''"},
	{"devices", "relay_key", "TEXT NOT NULL DEFAULT ''"},
	{"devices", "relay_ctr", "INTEGER NOT NULL DEFAULT 0"},
	{"list_marks", "seen", "INTEGER NOT NULL DEFAULT 1"},
	{"devices", "lang", "TEXT NOT NULL DEFAULT ''"},
	{"agent_routines", "alerted_task", "TEXT NOT NULL DEFAULT ''"},
	{"agent_routines", "outcome_at", "INTEGER NOT NULL DEFAULT 0"},
	{"tasks", "drafts", "INTEGER NOT NULL DEFAULT 0"},
	{"ui_drafts", "chat", "TEXT NOT NULL DEFAULT ''"},
	{"ui_drafts", "place", "TEXT NOT NULL DEFAULT ''"},
	{"ui_drafts", "data_at", "TEXT NOT NULL DEFAULT '{}'"},
	{"ui_data", "born_in", "TEXT NOT NULL DEFAULT ''"},
}

// Indexes: pending approvals, room feed, lookups per agent, room, and member
var indexes = []string{
	`CREATE INDEX IF NOT EXISTS idempotency_keys_by_age ON idempotency_keys(created_at)`,
	`CREATE INDEX IF NOT EXISTS events_by_task_type ON events(task_id, type, id)`,
	`CREATE INDEX IF NOT EXISTS tasks_by_owner_state ON tasks(owner_id, state)`,
	`CREATE INDEX IF NOT EXISTS tasks_by_owner_created ON tasks(owner_id, created_at)`,
	`CREATE INDEX IF NOT EXISTS tasks_by_agent_state ON tasks(agent_id, state)`,
	`CREATE INDEX IF NOT EXISTS tasks_by_room ON tasks(room_id)`,
	`CREATE INDEX IF NOT EXISTS inbox_by_task ON inbox(task_id)`,
	`CREATE INDEX IF NOT EXISTS read_marks_by_target ON read_marks(kind, target_id)`,
	`CREATE INDEX IF NOT EXISTS agents_by_owner ON agents(owner_id)`,
	`CREATE INDEX IF NOT EXISTS rooms_by_owner ON rooms(owner_id)`,
	`CREATE INDEX IF NOT EXISTS rooms_by_agent ON rooms(agent_id)`,
	`CREATE INDEX IF NOT EXISTS room_members_by_owner ON room_members(owner_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS devices_by_install ON devices(owner_id, device_id) WHERE device_id != ''`,
	`CREATE TRIGGER IF NOT EXISTS revoke_deleted_grant AFTER DELETE ON devices WHEN OLD.relay_grant != '' BEGIN INSERT OR IGNORE INTO relay_revocations(grant, owner_id) VALUES(OLD.relay_grant, OLD.owner_id); INSERT OR IGNORE INTO relay_revoked_grants(token, owner_id) VALUES(OLD.token, OLD.owner_id); END`,
}

// dbtx is what *sql.DB and *sql.Tx share. Migrations run inside a transaction.
type dbtx interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func migrate(db dbtx) error {
	for _, c := range addColumns {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, c.table, c.column).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN ` + c.column + ` ` + c.def); err != nil {
				return err
			}
		}
	}
	if err := migrateUploadsUsed(db); err != nil {
		return err
	}
	if err := uniqueRuns(db); err != nil {
		return err
	}
	if err := moveNoteDigests(db); err != nil {
		return err
	}
	for _, q := range indexes {
		if _, err := db.Exec(q); err != nil {
			return err
		}
	}
	var from int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&from); err != nil {
		return err
	}
	if from < inboxSince {
		if _, err := db.Exec(inboxBackfill, now()-InboxKeep.Milliseconds()); err != nil {
			return err
		}
	}
	// rooms.routine_id always equals the first routine, so a removed routine does not come back on a re-run
	if _, err := db.Exec(`INSERT OR IGNORE INTO room_routines (room_id, routine_id, position) SELECT id, routine_id, 0 FROM rooms WHERE routine_id != ''`); err != nil {
		return err
	}
	rows, err := db.Query(`SELECT id FROM agents WHERE avatar = ''`)
	if err != nil {
		return err
	}
	ids, err := scanStrings(rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := db.Exec(`UPDATE agents SET avatar = ? WHERE id = ?`, DefaultAvatar(id), id); err != nil {
			return err
		}
	}
	return nil
}

// moveNoteDigests takes the one summary a note could hold out of user_rows into note_digests, one row per address.
func moveNoteDigests(db dbtx) error {
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('user_rows') WHERE name = 'digest'`).Scan(&n); err != nil || n == 0 {
		return err
	}
	rows, err := db.Query(`SELECT owner_id, agent_id, bundle, list, key, digest, digest_task,
		coalesce((SELECT json_extract(payload, '$.text') FROM events WHERE task_id = digest_task AND type = 'task.start' AND json_valid(payload) LIMIT 1), '')
		FROM user_rows WHERE gone = 0 AND (digest <> '' OR digest_task <> '')`)
	if err != nil {
		return err
	}
	type old struct{ owner, agent, bundle, list, key, digest, task, asked string }
	var olds []old
	for rows.Next() {
		var o old
		if err := rows.Scan(&o.owner, &o.agent, &o.bundle, &o.list, &o.key, &o.digest, &o.task, &o.asked); err != nil {
			rows.Close()
			return err
		}
		olds = append(olds, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, o := range olds {
		var d Digest
		json.Unmarshal([]byte(o.digest), &d)
		if address, _ := FirstAddress(d.URL); address != "" {
			if _, err := db.Exec(`INSERT OR IGNORE INTO note_digests (owner_id, agent_id, bundle, list, key, url, digest) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				o.owner, o.agent, o.bundle, o.list, o.key, address, o.digest); err != nil {
				return err
			}
		}
		if address, _ := FirstAddress(o.asked); address != "" {
			if _, err := db.Exec(`INSERT INTO note_digests (owner_id, agent_id, bundle, list, key, url, task) VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT DO UPDATE SET task = excluded.task`, o.owner, o.agent, o.bundle, o.list, o.key, address, o.task); err != nil {
				return err
			}
		}
	}
	for _, column := range []string{"digest", "digest_task"} {
		if _, err := db.Exec(`ALTER TABLE user_rows DROP COLUMN ` + column); err != nil {
			return err
		}
	}
	return nil
}

// uniqueRuns creates the unique index on run ids. Of duplicate runs only the earliest keeps its id (rows are not deleted).
func uniqueRuns(db dbtx) error {
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'tasks_by_run'`).Scan(&n); err != nil || n > 0 {
		return err
	}
	res, err := db.Exec(`UPDATE tasks SET run_id = '' WHERE run_id != '' AND rowid NOT IN
		(SELECT min(rowid) FROM tasks WHERE run_id != '' GROUP BY agent_id, routine_id, run_id)`)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k > 0 {
		log.Printf("store: 겹친 루틴 실행 %d개의 run_id 를 비웠다", k)
	}
	_, err = db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS tasks_by_run ON tasks(agent_id, routine_id, run_id) WHERE run_id != ''`)
	return err
}

package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

const Owner = "me"

// SchemaVersion is the DB schema number (PRAGMA user_version). Bump by 1 when tables, columns, indexes, or data fixes change.
const SchemaVersion = 11

var ErrNotFound = errors.New("not found")

// ErrNewerDB means the DB was made by a newer version than this one. It is neither opened nor touched.
var ErrNewerDB = errors.New("이 데이터는 더 새 판 곁이 만들었다. kyeot 을 업데이트한다")

// scanStrings reads all rows of a one-column result and closes it.
func scanStrings(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type Store struct {
	db  *sql.DB // writes, and reads called mixed with writes. One connection
	rdb *sql.DB // read-only REST queries. Separate multiple connections for a file DB; same as db for an in-memory DB

	shareMu  sync.Mutex
	shareGen uint64          // rises on every member change; if it changed during a lookup, the result is not cached
	shared   map[string]bool // owner -> does that owner's room have a member

	owner    atomic.Value // server owner id: Owner at first, the successor after a handover
	host     atomic.Value // account of the server-config token: "" after handover, the new owner after rotate
	serverID string
	path     string // path of a regular-file DB; "" for in-memory or URI
}

// OwnedTask is a task with owner_id added, used for ownership checks.
type OwnedTask struct {
	protocol.Task
	OwnerID string
}

type AgentAuth struct {
	ID      string
	OwnerID string
}

func now() int64 { return time.Now().UnixMilli() }

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// dsn applies foreign keys and lock waiting to every connection, so they stay on when a connection reopens.
func dsn(path string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", dsn(path)+"&_txlock=immediate") // a read-then-write tx waits on another process instead of failing with BUSY_SNAPSHOT
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // so ":memory:" is not created separately per connection
	var ver int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&ver); err != nil {
		db.Close()
		return nil, err
	}
	if ver > SchemaVersion { // finish before writing
		db.Close()
		return nil, fmt.Errorf("%w (%s: 구조 %d, 이 판은 %d)", ErrNewerDB, path, ver, SchemaVersion)
	}
	if ver < SchemaVersion && !inMemory(path) {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM sqlite_master`).Scan(&n); err != nil {
			db.Close()
			return nil, err
		}
		if n > 0 && !plainFile(path) {
			log.Printf("store: %s is not a regular file path, so the schema is changed %d → %d without a backup", path, ver, SchemaVersion)
		} else if n > 0 {
			name, err := backup(db, path, ver)
			if err != nil {
				db.Close()
				return nil, fmt.Errorf("구조를 바꾸기 전 백업에 실패해 DB 를 그대로 두었다(디스크 공간과 폴더 권한을 확인한다): %w", err)
			}
			log.Printf("DB schema %d → %d. Backup before the change: %s — if something goes wrong, stop the server and restore this file as %s", ver, SchemaVersion, name, filepath.Base(path))
		}
	}
	if _, err := db.Exec(`PRAGMA journal_mode = WAL`); err != nil { // cannot be changed inside a transaction
		db.Close()
		return nil, err
	}
	if err := upgrade(db); err != nil {
		db.Close()
		return nil, err
	}
	if plainFile(path) {
		if err := privateFiles(path); err != nil {
			log.Printf("store: could not set DB file permissions to 600: %v", err)
		}
	}
	ownerID, err := readState(db, stateOwner)
	if err != nil {
		db.Close()
		return nil, err
	}
	if ownerID == "" { // server never handed over: the first user Owner is the owner
		if _, err := db.Exec(`INSERT OR IGNORE INTO owners (id, name) VALUES (?, ?)`, Owner, Owner); err != nil {
			db.Close()
			return nil, err
		}
	}
	serverID, err := ensureServerID(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	rdb := db
	if !inMemory(path) { // WAL, so read connections do not wait for writes
		if rdb, err = sql.Open("sqlite", dsn(path)+"&_pragma=query_only(1)"); err != nil {
			db.Close()
			return nil, err
		}
		rdb.SetMaxOpenConns(4)
	}
	st := &Store{db: db, rdb: rdb, shared: map[string]bool{}, serverID: serverID}
	if plainFile(path) {
		st.path = path
	}
	if err := st.loadOwners(); err != nil {
		st.Close()
		return nil, err
	}
	return st, nil
}

// upgrade runs everything from creating tables to writing the version in one transaction. If it fails midway, nothing changes.
func upgrade(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(schema + ";" + uploadsTable); err != nil {
		return err
	}
	if err := migrate(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, SchemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

func inMemory(path string) bool {
	return path == ":memory:" || strings.Contains(path, "mode=memory")
}

func (s *Store) Close() error {
	if s.rdb != s.db {
		s.rdb.Close()
	}
	return s.db.Close()
}

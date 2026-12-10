package store

import (
	"database/sql"
	"errors"
)

// Request ids (Idempotency-Key) per owner: the first request claims the key, its response is kept so a repeat gets the same answer.

// IdemRecord is a key already claimed. Done is false while the first request is still being handled.
type IdemRecord struct {
	Hash        string
	Done        bool
	Status      int
	ContentType string
	Body        []byte
}

// ClaimIdem claims key for owner. nil means this request owns it now; otherwise the earlier claim.
// A claim made before expiredBefore (Unix seconds) counts as gone.
func (s *Store) ClaimIdem(owner, key, hash string, now, expiredBefore int64) (*IdemRecord, error) {
	if _, err := s.db.Exec(`DELETE FROM idempotency_keys WHERE owner_id = ? AND key = ? AND created_at < ?`, owner, key, expiredBefore); err != nil {
		return nil, err
	}
	res, err := s.db.Exec(`INSERT OR IGNORE INTO idempotency_keys (owner_id, key, hash, created_at) VALUES (?, ?, ?, ?)`, owner, key, hash, now)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return nil, err
	}
	var r IdemRecord
	var status sql.NullInt64
	err = s.db.QueryRow(`SELECT hash, status, content_type, body FROM idempotency_keys WHERE owner_id = ? AND key = ?`, owner, key).
		Scan(&r.Hash, &status, &r.ContentType, &r.Body)
	if errors.Is(err, sql.ErrNoRows) { // released between the insert and this read
		return s.ClaimIdem(owner, key, hash, now, expiredBefore)
	}
	r.Done, r.Status = status.Valid, int(status.Int64)
	return &r, err
}

// FinishIdem keeps the response of a claimed key.
func (s *Store) FinishIdem(owner, key string, status int, contentType string, body []byte) error {
	_, err := s.db.Exec(`UPDATE idempotency_keys SET status = ?, content_type = ?, body = ? WHERE owner_id = ? AND key = ?`, status, contentType, body, owner, key)
	return err
}

// ReleaseIdem drops a claim so the same key runs again.
func (s *Store) ReleaseIdem(owner, key string) error {
	_, err := s.db.Exec(`DELETE FROM idempotency_keys WHERE owner_id = ? AND key = ?`, owner, key)
	return err
}

// PruneIdem drops keys claimed before `before` (Unix seconds), and with pending also every unfinished claim.
func (s *Store) PruneIdem(before int64, pending bool) error {
	_, err := s.db.Exec(`DELETE FROM idempotency_keys WHERE created_at < ? OR (? AND status IS NULL)`, before, pending)
	return err
}

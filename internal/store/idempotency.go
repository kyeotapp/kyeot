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

var errIdemGone = errors.New("idempotency key released while reading")

// ClaimIdem claims key for owner at now. nil means this request owns it now; otherwise the earlier claim.
// A claim made before expiredBefore (Unix seconds) counts as gone.
func (s *Store) ClaimIdem(owner, key, hash string, now, expiredBefore int64) (*IdemRecord, error) {
	for range 3 {
		r, err := s.claimIdem(owner, key, hash, now, expiredBefore)
		if !errors.Is(err, errIdemGone) {
			return r, err
		}
	}
	return nil, errIdemGone
}

func (s *Store) claimIdem(owner, key, hash string, now, expiredBefore int64) (*IdemRecord, error) {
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
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errIdemGone
	}
	r.Done, r.Status = status.Valid, int(status.Int64)
	return &r, err
}

// FinishIdem keeps the response of the claim made at claimedAt; a later claim of the same key is left alone.
func (s *Store) FinishIdem(owner, key string, claimedAt int64, status int, contentType string, body []byte) error {
	_, err := s.db.Exec(`UPDATE idempotency_keys SET status = ?, content_type = ?, body = ? WHERE owner_id = ? AND key = ? AND created_at = ? AND status IS NULL`,
		status, contentType, body, owner, key, claimedAt)
	return err
}

// ReleaseIdem drops the unfinished claim made at claimedAt so the same key runs again.
func (s *Store) ReleaseIdem(owner, key string, claimedAt int64) error {
	_, err := s.db.Exec(`DELETE FROM idempotency_keys WHERE owner_id = ? AND key = ? AND created_at = ? AND status IS NULL`, owner, key, claimedAt)
	return err
}

// PruneIdem drops keys claimed before `before` (Unix seconds), and with pending also every unfinished claim.
func (s *Store) PruneIdem(before int64, pending bool) error {
	_, err := s.db.Exec(`DELETE FROM idempotency_keys WHERE created_at < ? OR (? AND status IS NULL)`, before, pending)
	return err
}

// TrimIdem keeps per owner only the newest perOwner finished keys whose responses add up to at most maxBytes.
func (s *Store) TrimIdem(perOwner int, maxBytes int64) error {
	_, err := s.db.Exec(`DELETE FROM idempotency_keys WHERE rowid IN (
		SELECT rowid FROM (
			SELECT rowid,
				ROW_NUMBER() OVER w AS n,
				SUM(COALESCE(length(body), 0)) OVER w AS bytes
			FROM idempotency_keys WHERE status IS NOT NULL
			WINDOW w AS (PARTITION BY owner_id ORDER BY created_at DESC, rowid DESC ROWS UNBOUNDED PRECEDING)
		) WHERE n > ? OR bytes > ?)`, perOwner, maxBytes)
	return err
}

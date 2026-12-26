package store

import (
	"database/sql"
	"errors"
	"time"
)

// ErrDeviceTaken means the device token is registered to another user.
var ErrDeviceTaken = errors.New("device registered to another user")

var ErrGrantRevoked = errors.New("revoked_grant")

// Device is a device that receives push; the token is an APNs device token (hex).
// DeviceID is the id this server issued the phone at registration, which the app sends back on its socket; empty for rows saved before ids existed.
type Device struct {
	Token      string
	Platform   string
	Env        string
	DeviceID   string
	RelayGrant string
	RelayKey   string // plan D: the phone's key for this grant (base64url, 32 bytes). Secret: never logged, never sent back
	Lang       string // the app's language on that phone, ko or en; empty from an app that does not send it
	KeepKey    bool   // plan D: the phone sent no key this time; keep the one stored for this grant (an explicit "" clears it)
}

// SaveDevice registers a device. A token registered to another user is left alone and returns ErrDeviceTaken; it moves only after that user unregisters.
// With a DeviceID, the owner's earlier row for that device (an old, rotated token). Device ids are matched only within the owner, so another account's id never blocks this one is replaced.
func (s *Store) SaveDevice(ownerID string, d Device) error {
	_, err := s.saveDevice(ownerID, d, false)
	return err
}

// SaveNewDevice saves a phone that brought no id (first registration or an older app). If the owner already has this token under an id, that id is kept and returned instead of d.DeviceID, so repeated or concurrent registrations converge on one id.
func (s *Store) SaveNewDevice(ownerID string, d Device) (string, error) {
	return s.saveDevice(ownerID, d, true)
}

func (s *Store) saveDevice(ownerID string, d Device, keep bool) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if d.RelayGrant != "" {
		var blocked int
		if err := tx.QueryRow(`SELECT count(*) FROM relay_revoked_grants WHERE token = ?`, d.Token).Scan(&blocked); err != nil {
			return "", err
		}
		if blocked > 0 {
			return "", ErrGrantRevoked
		}
	}
	if keep {
		var cur string
		err := tx.QueryRow(`SELECT device_id FROM devices WHERE token = ? AND owner_id = ?`, d.Token, ownerID).Scan(&cur)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if cur != "" {
			d.DeviceID = cur
		}
	}
	if d.DeviceID != "" {
		if _, err := tx.Exec(`DELETE FROM devices WHERE owner_id = ? AND device_id = ? AND token != ?`, ownerID, d.DeviceID, d.Token); err != nil {
			return "", err
		}
	}
	// relay_ctr survives a new key for the same grant: the phone keeps the last counters per grant, not per key.
	// A registration without a key (a keychain read that failed on the phone) keeps the stored one.
	res, err := tx.Exec(`INSERT INTO devices (token, owner_id, platform, env, updated_at, device_id, relay_grant, relay_key, lang) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(token) DO UPDATE SET platform = excluded.platform, env = excluded.env, updated_at = excluded.updated_at, device_id = excluded.device_id, lang = excluded.lang,
		relay_key = CASE WHEN ? THEN devices.relay_key ELSE excluded.relay_key END
		WHERE devices.owner_id = excluded.owner_id AND devices.relay_grant = excluded.relay_grant`,
		d.Token, ownerID, d.Platform, d.Env, now(), d.DeviceID, d.RelayGrant, d.RelayKey, d.Lang, d.KeepKey)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrDeviceTaken
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return d.DeviceID, nil
}

// DeleteDevice deletes only that owner's device.
func (s *Store) DeleteDevice(ownerID, token string) error {
	_, err := s.db.Exec(`DELETE FROM devices WHERE token = ? AND owner_id = ?`, token, ownerID)
	return err
}

func (s *Store) Devices(ownerID string) ([]Device, error) {
	rows, err := s.db.Query(`SELECT token, platform, env, device_id, relay_grant, relay_key, lang FROM devices WHERE owner_id = ? ORDER BY updated_at DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.Token, &d.Platform, &d.Env, &d.DeviceID, &d.RelayGrant, &d.RelayKey, &d.Lang); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// NextRelayCtr raises and returns the plan D counter of one relay row: at least the clock in milliseconds, and always
// above the last one. Time-based so a DB restored from a backup still counts above what the phone has seen.
func (s *Store) NextRelayCtr(ownerID, token string) (int64, error) {
	var n int64
	err := s.db.QueryRow(`UPDATE devices SET relay_ctr = MAX(relay_ctr + 1, ?) WHERE token = ? AND owner_id = ? RETURNING relay_ctr`, time.Now().UnixMilli(), token, ownerID).Scan(&n)
	return n, err
}

func (s *Store) DeleteInvalidDevice(ownerID string, d Device) error {
	_, err := s.db.Exec(`DELETE FROM devices WHERE token=? AND owner_id=? AND device_id=? AND relay_grant=?`, d.Token, ownerID, d.DeviceID, d.RelayGrant)
	return err
}

func (s *Store) RelayRevocations() ([]string, error) {
	rows, err := s.db.Query(`SELECT grant FROM relay_revocations WHERE retry_at <= ? ORDER BY rowid LIMIT 100`, now())
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}

func (s *Store) FinishRelayRevocation(grant string) error {
	_, err := s.db.Exec(`DELETE FROM relay_revocations WHERE grant=?`, grant)
	return err
}

func (s *Store) RetryRelayRevocation(grant string, after time.Duration) error {
	_, err := s.db.Exec(`UPDATE relay_revocations SET retry_at=? WHERE grant=?`, now()+after.Milliseconds(), grant)
	return err
}

// PurgeRelayGrants includes pending revocations even if their normal retry is not due.
func (s *Store) PurgeRelayGrants(ownerID string, all bool) ([]string, error) {
	rows, err := s.db.Query(`SELECT relay_grant FROM devices WHERE relay_grant != '' AND (? OR owner_id = ?)
 UNION SELECT grant FROM relay_revocations WHERE (? OR owner_id = ?)`, all, ownerID, all, ownerID)
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}

// FinishPurgedRelayGrant forgets a grant only after its remote revocation succeeded.
func (s *Store) FinishPurgedRelayGrant(ownerID string, all bool, grant string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM devices WHERE relay_grant = ? AND (? OR owner_id = ?)`, grant, all, ownerID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM relay_revocations WHERE grant = ? AND (? OR owner_id = ?)`, grant, all, ownerID); err != nil {
		return err
	}
	return tx.Commit()
}

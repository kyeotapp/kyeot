package store

import (
	"database/sql"
	"errors"
)

// ErrDeviceTaken means the device token is registered to another user.
var ErrDeviceTaken = errors.New("device registered to another user")

// Device is a device that receives push; the token is an APNs device token (hex).
// DeviceID is the id this server issued the phone at registration, which the app sends back on its socket; empty for rows saved before ids existed.
type Device struct {
	Token    string
	Platform string
	Env      string
	DeviceID string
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
	res, err := tx.Exec(`INSERT INTO devices (token, owner_id, platform, env, updated_at, device_id) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(token) DO UPDATE SET platform = excluded.platform, env = excluded.env, updated_at = excluded.updated_at, device_id = excluded.device_id
		WHERE devices.owner_id = excluded.owner_id`,
		d.Token, ownerID, d.Platform, d.Env, now(), d.DeviceID)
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
	rows, err := s.db.Query(`SELECT token, platform, env, device_id FROM devices WHERE owner_id = ? ORDER BY updated_at DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.Token, &d.Platform, &d.Env, &d.DeviceID); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

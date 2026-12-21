package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Plan D: the lock-screen text travels encrypted with a key the phone made for this grant, so the relay
// and Apple see only ciphertext. The phone's Notification Service Extension opens it (docs/push-relay.md, plan D).

// MaxSealedChars caps the base64url ciphertext the relay accepts (scripts/push-relay LIMITS.encChars).
const MaxSealedChars = 2560

// e2e text caps, in runes. The extension cuts the shown body again to 178 characters.
const (
	sealedFromRunes = 40
	sealedTextRunes = 120
)

var relayKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// ParseRelayKey reads the phone's 32-byte key, base64url without padding. Nil if malformed.
func ParseRelayKey(s string) []byte {
	if !relayKeyPattern.MatchString(s) {
		return nil
	}
	k, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(k) != 32 {
		return nil
	}
	return k
}

// Sealed is the plaintext inside the ciphertext. ts and ctr let the extension drop stale or replayed messages.
type Sealed struct {
	TS   int64  `json:"ts"`
	Ctr  int64  `json:"ctr"`
	From string `json:"from,omitempty"`
	Text string `json:"text"`
	Pad  string `json:"p,omitempty"` // filler so the ciphertext length says only which bucket the text fell in
}

// padBuckets are the plaintext lengths Seal pads to. The largest still fits MaxSealedChars after sealing.
var padBuckets = []int{512, 1024, 1536}

// padded marshals p, padded with p.Pad to the smallest bucket it fits. Longer plaintext stays as it is (the cap still applies).
func padded(p Sealed) ([]byte, error) {
	p.Pad = ""
	plain, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	const field = len(`,"p":""`)
	for _, b := range padBuckets {
		if len(plain)+field <= b {
			p.Pad = strings.Repeat("0", b-len(plain)-field)
			return json.Marshal(p)
		}
	}
	return plain, nil
}

// sealedAAD binds the ciphertext to one grant and one kind: v1, 0, grant id, 0, kind.
func sealedAAD(grantID, kind string) []byte {
	return []byte("v1\x00" + grantID + "\x00" + kind)
}

var errSealTooLarge = errors.New("push: sealed notice too large")

// Seal encrypts p with AES-256-GCM under key and a random 96-bit nonce. Output is base64url(nonce ‖ ciphertext ‖ tag), no padding.
func Seal(key []byte, grantID, kind string, p Sealed) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil || len(key) != 32 {
		return "", errors.New("push: bad relay key")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	plain, err := padded(p)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := base64.RawURLEncoding.EncodeToString(gcm.Seal(nonce, nonce, plain, sealedAAD(grantID, kind)))
	if len(out) > MaxSealedChars {
		return "", errSealTooLarge
	}
	return out, nil
}

// Open is the inverse of Seal. The app's extension does the same in Swift; this one is for tests and tools.
func Open(key []byte, grantID, kind, sealed string) (Sealed, error) {
	var p Sealed
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil {
		return p, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return p, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return p, err
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return p, errors.New("push: sealed notice too short")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], sealedAAD(grantID, kind))
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(plain, &p)
	p.Pad = ""
	return p, err
}

// sealNotice builds the sealed text for n, or "" when there is nothing to show beyond the relay's fixed text.
func sealNotice(d Device, grantID string, n Notice, now time.Time) string {
	if len(d.Key) != 32 || n.Text == "" {
		return ""
	}
	s, err := Seal(d.Key, grantID, n.Kind, Sealed{TS: now.Unix(), Ctr: d.Ctr, From: cutRunes(n.From, sealedFromRunes), Text: cutRunes(n.Text, sealedTextRunes)})
	if err != nil {
		return ""
	}
	return s
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

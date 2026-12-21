package push

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var testKey = bytes.Repeat([]byte{7}, 32)

const testGrantID = "AAAAAAAAAAAAAAAAAAAAAA"

func TestSealOpensOnlyForTheSameGrantAndKind(t *testing.T) {
	in := Sealed{TS: 1766300000, Ctr: 3, From: "모카", Text: "다 끝났어요"}
	s, err := Seal(testKey, testGrantID, "task.done", in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s, "=") || strings.ContainsAny(s, "+/") {
		t.Fatalf("not base64url without padding: %s", s)
	}
	out, err := Open(testKey, testGrantID, "task.done", s)
	if err != nil || out != in {
		t.Fatalf("round trip %+v %v", out, err)
	}
	// AAD: the relay cannot move a ciphertext to another grant or relabel its kind
	if _, err := Open(testKey, "BBBBBBBBBBBBBBBBBBBBBB", "task.done", s); err == nil {
		t.Fatal("opened under another grant id")
	}
	if _, err := Open(testKey, testGrantID, "approval", s); err == nil {
		t.Fatal("opened under another kind")
	}
	other := bytes.Repeat([]byte{8}, 32)
	if _, err := Open(other, testGrantID, "task.done", s); err == nil {
		t.Fatal("opened with another key")
	}
	raw, _ := base64.RawURLEncoding.DecodeString(s)
	raw[len(raw)-1] ^= 1
	if _, err := Open(testKey, testGrantID, "task.done", base64.RawURLEncoding.EncodeToString(raw)); err == nil {
		t.Fatal("opened a tampered ciphertext")
	}
	again, _ := Seal(testKey, testGrantID, "task.done", in)
	if again == s {
		t.Fatal("nonce reused")
	}
}

func TestSealSizeCap(t *testing.T) {
	if _, err := Seal(testKey, testGrantID, "task.done", Sealed{Text: strings.Repeat("가", 700)}); err != errSealTooLarge {
		t.Fatalf("oversized plaintext sealed: %v", err)
	}
	// What the server builds always fits: from and text are cut before sealing, in runes
	n := Notice{Kind: "approval", From: strings.Repeat("😀", 500), Text: strings.Repeat("😀", 5000)}
	s := sealNotice(Device{Key: testKey, Ctr: 1}, testGrantID, n, time.Unix(1766300000, 0))
	if s == "" || len(s) > MaxSealedChars {
		t.Fatalf("sealed length %d", len(s))
	}
	p, err := Open(testKey, testGrantID, "approval", s)
	if err != nil || len([]rune(p.Text)) != sealedTextRunes || len([]rune(p.From)) != sealedFromRunes {
		t.Fatalf("cut %d %d %v", len([]rune(p.Text)), len([]rune(p.From)), err)
	}
	if sealNotice(Device{}, testGrantID, n, time.Now()) != "" || sealNotice(Device{Key: testKey}, testGrantID, Notice{Kind: "routine"}, time.Now()) != "" {
		t.Fatal("sealed without a key or without text")
	}
}

// The ciphertext length tells only the bucket, not the message length
func TestSealPadsToBuckets(t *testing.T) {
	length := func(text string) int {
		s, err := Seal(testKey, testGrantID, "task.done", Sealed{TS: 1766300000, Ctr: 1766300000123, From: "모카", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return len(s)
	}
	short, mid := length("네"), length(strings.Repeat("가", 60))
	if short != mid {
		t.Fatalf("lengths differ within a bucket: %d %d", short, mid)
	}
	long := length(strings.Repeat("가", 300))
	if long <= short {
		t.Fatalf("longer text should reach the next bucket: %d %d", long, short)
	}
	// the worst case the server builds (every rune a 6-byte JSON escape) still fits the cap
	worst := sealNotice(Device{Key: testKey, Ctr: 1 << 62}, testGrantID, Notice{Kind: "task.done", From: strings.Repeat("<", 40), Text: strings.Repeat("\x01", 120)}, time.Now())
	if worst == "" {
		t.Fatal("worst case did not seal")
	}
	if _, err := Open(testKey, testGrantID, "task.done", worst); err != nil || len(worst) > MaxSealedChars {
		t.Fatalf("worst %d %v", len(worst), err)
	}
}

func TestParseRelayKey(t *testing.T) {
	good := base64.RawURLEncoding.EncodeToString(testKey)
	if !bytes.Equal(ParseRelayKey(good), testKey) {
		t.Fatal("good key refused")
	}
	for _, bad := range []string{"", good + "A", good[:42], base64.URLEncoding.EncodeToString(testKey), strings.Repeat("+", 43), base64.RawURLEncoding.EncodeToString(testKey[:31])} {
		if ParseRelayKey(bad) != nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// The vector the Swift extension test and the app's node test open. Regenerate with KYEOT_E2E_VECTOR=1 and copy it to
// app/plugins/push-extension/test/vector.json in the app repo.
func TestE2EVector(t *testing.T) {
	type vector struct {
		Key, Grant, Kind, Enc string
		Plain                 Sealed
	}
	path := "testdata/e2e_vector.json"
	if os.Getenv("KYEOT_E2E_VECTOR") == "1" {
		p := Sealed{TS: 1766300000, Ctr: 1766300000123, From: "모카", Text: "배포 끝났어요 ✅ \u202Eevil\u202C https://kyeot-help.com/verify"}
		enc, err := Seal(testKey, testGrantID, "task.done", p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.MarshalIndent(vector{base64.RawURLEncoding.EncodeToString(testKey), testGrantID, "task.done", enc, p}, "", "  ")
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v vector
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	got, err := Open(ParseRelayKey(v.Key), v.Grant, v.Kind, v.Enc)
	if err != nil || got != v.Plain {
		t.Fatalf("vector %+v %v", got, err)
	}
}

func TestRelaySenderSealsTextAndFallsBackForAnOldRelay(t *testing.T) {
	grant := "g_" + testGrantID + "." + strings.Repeat("b", 43)
	var mu sync.Mutex
	var bodies []string
	var oldRelay atomic.Int32 // status an old relay gives a body with enc
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		if code := oldRelay.Load(); code != 0 && strings.Contains(string(body), `"enc"`) {
			w.WriteHeader(int(code))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()
	relay, err := NewRelay(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	n := Notice{Kind: "approval", TaskID: "t1", Title: "title", Body: "private body", From: "모카", Text: "private question"}
	send := func(d Device) []string {
		mu.Lock()
		bodies = nil
		mu.Unlock()
		if err := relay.Send(context.Background(), d, n); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), bodies...)
	}
	got := send(Device{Grant: grant, Key: testKey, Ctr: 9})
	if len(got) != 1 || strings.Contains(got[0], "private") || strings.Contains(got[0], "모카") {
		t.Fatalf("bodies %q", got)
	}
	var req struct {
		Kind string
		Enc  string
	}
	if err := json.Unmarshal([]byte(got[0]), &req); err != nil {
		t.Fatal(err)
	}
	p, err := Open(testKey, testGrantID, "approval", req.Enc)
	if err != nil || p.Text != "private question" || p.From != "모카" || p.Ctr != 9 || time.Since(time.Unix(p.TS, 0)) > time.Minute {
		t.Fatalf("opened %+v %v", p, err)
	}
	if got := send(Device{Grant: grant}); len(got) != 1 || strings.Contains(got[0], "enc") {
		t.Fatalf("no key still sealed: %q", got)
	}
	for _, code := range []int32{http.StatusBadRequest, http.StatusRequestEntityTooLarge} { // unknown field; over its 2 KiB cap
		oldRelay.Store(code)
		if got := send(Device{Grant: grant, Key: testKey, Ctr: 10}); len(got) != 2 || strings.Contains(got[1], "enc") {
			t.Fatalf("old relay %d fallback %q", code, got)
		}
	}
}

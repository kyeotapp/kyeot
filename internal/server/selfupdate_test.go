package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/testlimit"
)

type fakeUpdater struct {
	mu        sync.Mutex
	can       bool
	reason    string
	installs  []string
	fail      error
	block     chan struct{} // Install waits here when set
	restarted chan struct{}
	last      UpdateRecord
}

func (f *fakeUpdater) Can(string) (bool, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.can, f.reason
}

func (f *fakeUpdater) Install(ctx context.Context, to string, progress func(string)) error {
	f.mu.Lock()
	f.installs = append(f.installs, to)
	block, fail := f.block, f.fail
	f.mu.Unlock()
	progress("verifying")
	if block != nil {
		<-block
	}
	return fail
}

func (f *fakeUpdater) Restart()           { close(f.restarted) }
func (f *fakeUpdater) Last() UpdateRecord { return f.last }

func selfUpdateServer(t *testing.T, f *fakeUpdater) *Server {
	t.Helper()
	srv, err := New(Options{DBPath: ":memory:", OwnerToken: testOwner, UploadDir: t.TempDir(), Version: "0.1.14", Updater: f})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	v := "0.1.15"
	srv.latest.Store(&v)
	return srv
}

func updateCall(t *testing.T, srv *Server, method, path, token, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func waitState(t *testing.T, srv *Server, want string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(testlimit.Wait)
	for {
		_, out := updateCall(t, srv, "GET", "/api/server/update", testOwner, "")
		if out["state"] == want || time.Now().After(deadline) {
			if out["state"] != want {
				t.Fatalf("state %v, want %s (%v)", out["state"], want, out)
			}
			return out
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSelfUpdateRuns(t *testing.T) {
	f := &fakeUpdater{can: true, restarted: make(chan struct{})}
	srv := selfUpdateServer(t, f)
	if code, out := updateCall(t, srv, "GET", "/api/server/update", testOwner, ""); code != 200 || out["state"] != "idle" || out["canUpdate"] != true || out["latest"] != "0.1.15" {
		t.Fatalf("status: %d %v", code, out)
	}
	if code, out := updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`); code != http.StatusAccepted {
		t.Fatalf("start: %d %v", code, out)
	}
	select {
	case <-f.restarted:
	case <-time.After(testlimit.Wait):
		t.Fatal("never asked to restart")
	}
	out := waitState(t, srv, "restarting")
	if out["from"] != "0.1.14" || out["to"] != "0.1.15" {
		t.Fatalf("from/to: %v", out)
	}
	if !slices.Contains(srv.features(), FeatureServerUpdate) {
		t.Fatal("feature missing")
	}
}

func TestSelfUpdateRejects(t *testing.T) {
	f := &fakeUpdater{can: true, restarted: make(chan struct{}), block: make(chan struct{})}
	srv := selfUpdateServer(t, f)
	for _, tc := range []struct{ name, body string }{
		{"other version", `{"version":"0.1.16"}`},
		{"older", `{"version":"0.1.13"}`},
		{"empty", `{}`},
		{"not json", `x`},
	} {
		if code, _ := updateCall(t, srv, "POST", "/api/server/update", testOwner, tc.body); code != http.StatusBadRequest {
			t.Errorf("%s: %d", tc.name, code)
		}
	}
	if code, _ := updateCall(t, srv, "POST", "/api/server/update", "wrong-token-0123456789abcdef", `{"version":"0.1.15"}`); code != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", code)
	}
	if code, _ := updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`); code != http.StatusAccepted {
		t.Fatalf("first: %d", code)
	}
	if code, _ := updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`); code != http.StatusConflict {
		t.Errorf("second while running: %d", code)
	}
	close(f.block)
	<-f.restarted
	if len(f.installs) != 1 {
		t.Fatalf("installs %v", f.installs)
	}
}

func TestSelfUpdateCannot(t *testing.T) {
	f := &fakeUpdater{can: false, reason: "brew upgrade kyeot 로 올려 주세요", restarted: make(chan struct{})}
	srv := selfUpdateServer(t, f)
	_, out := updateCall(t, srv, "GET", "/api/server/update", testOwner, "")
	if out["canUpdate"] != false || out["reason"] != f.reason {
		t.Fatalf("status: %v", out)
	}
	if code, _ := updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`); code != http.StatusConflict {
		t.Fatalf("start: %d", code)
	}
	if len(f.installs) != 0 {
		t.Fatal("must not install")
	}
}

func TestSelfUpdateFailure(t *testing.T) {
	f := &fakeUpdater{can: true, restarted: make(chan struct{}), fail: errors.New("릴리스 서명이 맞지 않는다")}
	srv := selfUpdateServer(t, f)
	updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`)
	out := waitState(t, srv, "failed")
	if out["error"] != f.fail.Error() {
		t.Fatalf("error: %v", out)
	}
	select {
	case <-f.restarted:
		t.Fatal("restarted after a failure")
	default:
	}
	f.fail = nil // a failed run can be tried again
	if code, _ := updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`); code != http.StatusAccepted {
		t.Fatalf("retry: %d", code)
	}
}

// After a restart the earlier run's outcome comes from the updater's record.
func TestSelfUpdateLastRecord(t *testing.T) {
	f := &fakeUpdater{can: true, restarted: make(chan struct{}), last: UpdateRecord{State: "failed", From: "0.1.14", To: "0.1.15", Error: "새 판이 켜지지 않아 0.1.14 으로 되돌렸어요"}}
	srv := selfUpdateServer(t, f)
	_, out := updateCall(t, srv, "GET", "/api/server/update", testOwner, "")
	if out["state"] != "failed" || out["error"] != f.last.Error {
		t.Fatalf("status: %v", out)
	}
}

// Only the owner on the computer that is still theirs: not a member, not the heir after a handover.
func TestSelfUpdateOwnerOnly(t *testing.T) {
	f := &fakeUpdater{can: true, restarted: make(chan struct{})}
	srv := selfUpdateServer(t, f)
	_, memberTok, err := srv.store.CreateOwner("Bob")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"GET /api/server/update", "POST /api/server/update", "POST /api/server/update/check"} {
		m, path, _ := strings.Cut(p, " ")
		if code, _ := updateCall(t, srv, m, path, memberTok, `{"version":"0.1.15"}`); code != http.StatusForbidden {
			t.Errorf("member %s: %d", p, code)
		}
	}
	heir, heirTok, err := srv.store.CreateOwner("Alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.hub.HandOver(srv.store.OwnerID(), heir, "new-host-token-0123456789"); err != nil {
		t.Fatal(err)
	}
	if code, _ := updateCall(t, srv, "POST", "/api/server/update", heirTok, `{"version":"0.1.15"}`); code != http.StatusForbidden {
		t.Errorf("heir after handover: %d", code)
	}
	if len(f.installs) != 0 {
		t.Fatal("must not install")
	}
}

func TestNoUpdaterNoRoutes(t *testing.T) {
	srv := newLocal(t)
	if code, _ := updateCall(t, srv, "GET", "/api/server/update", testOwner, ""); code != http.StatusNotFound {
		t.Fatalf("route without updater: %d", code)
	}
	if slices.Contains(srv.features(), FeatureServerUpdate) {
		t.Fatal("feature without updater")
	}
}

func TestReleaseNotes(t *testing.T) {
	body := "## What's Changed\n* feat: reading marks stay by @someone in https://github.com/kyeotapp/kyeot/pull/15\n* fix: **bold** `code` [link](https://x.test) ‮evil‬ by @a in https://x\n- third\n* 4\n* 5\n* 6\n\nplain line\n"
	got := releaseNotes(body)
	want := []string{"feat: reading marks stay", "fix: bold code link evil", "third", "4", "5"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
	sec := releaseNotes("intro\n* not this\n## 바뀐 점\n- 읽음 표시를 기억해요\n## What's Changed\n* pr list\n")
	if !slices.Equal(sec, []string{"읽음 표시를 기억해요"}) {
		t.Fatalf("section: %q", sec)
	}
	long := releaseNotes("* " + strings.Repeat("가", 300))
	if len([]rune(long[0])) != noteRunes {
		t.Fatalf("long line %d", len([]rune(long[0])))
	}
}

func TestNotesFollowLatest(t *testing.T) {
	seen := &latestSeen{}
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.hits.Add(1)
		switch r.URL.Path {
		case "/VERSION":
			w.Write([]byte("0.2.0\n"))
		case "/releases/tags/v0.2.0":
			json.NewEncoder(w).Encode(map[string]string{"tag_name": "v0.2.0", "body": "* feat: new thing by @x in https://y"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	vs := versionServer(t, Options{Version: "0.1.6", LatestURL: ts.URL + "/VERSION", NotesURL: ts.URL + "/releases/tags/v%s", LatestClient: ts.Client()})
	waitLatest(t, vs.URL)
	deadline := time.Now().Add(testlimit.Wait)
	for {
		_, body := getVersion(t, vs.URL)
		var got struct {
			LatestNotes []string `json:"latestNotes"`
		}
		json.Unmarshal([]byte(body), &got)
		if slices.Equal(got.LatestNotes, []string{"feat: new thing"}) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("notes never appeared: %s", body)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNotesWrongTagDropped(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"tag_name": "v0.3.0", "body": "* other release"})
	}))
	t.Cleanup(ts.Close)
	if _, err := fetchNotes(context.Background(), ts.Client(), ts.URL+"/%s", "0.2.0", "0.1.0"); err == nil {
		t.Fatal("a different tag must give no notes")
	}
}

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
	"sync/atomic"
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
	history   []UpdateRecord
	done      UpdateRecord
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
func (f *fakeUpdater) LastDone() UpdateRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.done
}
func (f *fakeUpdater) History() []UpdateRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.history
}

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
	f.fail = nil
	if _, st := updateCall(t, srv, "GET", "/api/server/update", testOwner, ""); st["canUpdate"] != false || st["retryAt"] == nil || st["reason"] != "1분 뒤 다시 할 수 있어요" {
		t.Fatalf("the status must say the retry waits, as the POST does: %v", st)
	}
	if code, _ := updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`); code != http.StatusTooManyRequests {
		t.Fatalf("retry at once: %d", code) // each try downloads the release again
	}
	srv.upd.mu.Lock()
	srv.upd.failed = time.Now().Add(-checkEvery)
	srv.upd.mu.Unlock()
	if _, st := updateCall(t, srv, "GET", "/api/server/update", testOwner, ""); st["canUpdate"] != true {
		t.Fatalf("after a minute the status offers the update again: %v", st)
	}
	if code, _ := updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`); code != http.StatusAccepted {
		t.Fatalf("retry after a minute: %d", code)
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
	adminID, adminTok, err := srv.store.CreateOwner("Carol")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.store.SetAdmin(adminID, true); err != nil {
		t.Fatal(err)
	}
	for _, who := range []struct{ name, tok string }{{"member", memberTok}, {"admin", adminTok}} {
		for _, p := range []string{"GET /api/server/update", "POST /api/server/update", "POST /api/server/update/check"} {
			m, path, _ := strings.Cut(p, " ")
			if code, _ := updateCall(t, srv, m, path, who.tok, `{"version":"0.1.15"}`); code != http.StatusForbidden {
				t.Errorf("%s %s: %d", who.name, p, code)
			}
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

func TestNotesFollowLatest(t *testing.T) {
	seen := &latestSeen{}
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.hits.Add(1)
		switch r.URL.Path {
		case "/VERSION":
			w.Write([]byte("0.2.0\n"))
		case "/releases":
			json.NewEncoder(w).Encode([]map[string]string{{"tag_name": "v0.2.0", "body": "* feat: new thing by @x in https://y"}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	vs := versionServer(t, Options{Version: "0.1.6", LatestURL: ts.URL + "/VERSION", NotesURL: ts.URL + "/releases", LatestClient: ts.Client()})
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

// Every release a server skipped is told, newest first; ones it already has, newer than latest, unfinished or without notes are not mixed up.
func TestFetchReleaseNotes(t *testing.T) {
	type rel map[string]any
	list := []rel{
		{"tag_name": "v0.3.0", "body": "* not latest yet"},
		{"tag_name": "v0.1.9", "body": "## Changes\n- nine\n## 바뀐 점\n- 아홉\n"}, // made after 0.1.10
		{"tag_name": "v0.2.0", "body": "* newest"},
		{"tag_name": "v0.1.11", "body": "* draft", "draft": true},
		{"tag_name": "v0.1.12", "body": "* beta", "prerelease": true},
		{"tag_name": "app-1.0", "body": "* other"},
		{"tag_name": "v0.1.10", "body": ""},
		{"tag_name": "v0.1.8", "body": "* running now"},
		{"tag_name": "v0.1.7", "body": "* older"},
	}
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(list) }))
	t.Cleanup(ts.Close)
	got, err := fetchReleaseNotes(context.Background(), ts.Client(), ts.URL, "0.2.0", "0.1.8")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if want := `[{"release":"0.2.0","notes":["newest"]},{"release":"0.1.10"},{"release":"0.1.9","notes":["nine"],"notesByLang":{"en":["nine"],"ko":["아홉"]}}]`; string(b) != want {
		t.Fatalf("got %s", b)
	}
	if got, err := fetchReleaseNotes(context.Background(), ts.Client(), ts.URL, "0.2.0", "0.2.0"); err != nil || len(got) != 1 {
		t.Fatalf("already on latest: %v %v", got, err)
	}
	if _, err := fetchReleaseNotes(context.Background(), ts.Client(), ts.URL, "0.2.1", "0.1.8"); err == nil {
		t.Fatal("a list without latest must fail, not tell older notes as the newest")
	}
}

// While the file on disk is changing, the status gives no stale reason.
func TestSelfUpdateNoReasonWhileRunning(t *testing.T) {
	f := &fakeUpdater{can: false, reason: "서버 파일이 이미 바뀌었어요. 서버를 다시 켜 주세요", restarted: make(chan struct{}), block: make(chan struct{})}
	srv := selfUpdateServer(t, f)
	f.mu.Lock()
	f.can = true
	f.mu.Unlock()
	updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`)
	f.mu.Lock()
	f.can = false
	f.mu.Unlock()
	_, out := updateCall(t, srv, "GET", "/api/server/update", testOwner, "")
	if out["canUpdate"] != false || out["reason"] != nil {
		t.Fatalf("status while running: %v", out)
	}
	close(f.block)
	<-f.restarted
}

// Notes that failed to load are tried again on the next check of the same version.
func TestNotesRetried(t *testing.T) {
	var fails atomic.Int32
	fails.Store(1)
	var body atomic.Value
	body.Store("* back")
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/VERSION" {
			w.Write([]byte("0.2.0\n"))
			return
		}
		if fails.Add(-1) >= 0 {
			http.Error(w, "busy", http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode([]map[string]string{{"tag_name": "v0.2.0", "body": body.Load().(string)}})
	}))
	t.Cleanup(ts.Close)
	srv, err := New(Options{DBPath: ":memory:", OwnerToken: testOwner, UploadDir: t.TempDir(), Version: "0.1.6", LatestURL: ts.URL + "/VERSION", NotesURL: ts.URL + "/n", LatestClient: ts.Client(), LatestEvery: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	deadline := time.Now().Add(testlimit.Wait)
	for srv.latestVersion() == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if srv.notes.Load() != nil {
		t.Fatal("notes after a failed fetch")
	}
	srv.checkLatest(context.Background())
	if n := srv.notes.Load(); n == nil || !slices.Equal((*n)[0].Notes, []string{"back"}) {
		t.Fatalf("notes not retried: %v", n)
	}
	body.Store("* fixed after publishing")
	srv.checkLatest(context.Background())
	if n := srv.notes.Load(); !slices.Equal((*n)[0].Notes, []string{"fixed after publishing"}) {
		t.Fatalf("edited notes not read: %v", n)
	}
	fails.Store(1)
	srv.checkLatest(context.Background())
	if n := srv.notes.Load(); n == nil || !slices.Equal((*n)[0].Notes, []string{"fixed after publishing"}) {
		t.Fatalf("a failed read must keep the notes: %v", n)
	}
	older := "0.1.9"
	srv.latest.Store(&older)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/version", nil))
	if strings.Contains(rec.Body.String(), "fixed after publishing") {
		t.Fatalf("notes of another version: %s", rec.Body)
	}
}

// The detail screen reads times and the kept history from the status.
func TestSelfUpdateInfo(t *testing.T) {
	done := UpdateRecord{State: "done", From: "0.1.13", To: "0.1.14", At: 100, EndAt: 200}
	hist := []UpdateRecord{{State: "failed", From: "0.1.14", To: "0.1.15", Error: "x", At: 300, EndAt: 400}}
	for i := 0; i < 5; i++ {
		hist = append(hist, UpdateRecord{State: "failed", To: "0.1.15", At: int64(10 + i)})
	}
	f := &fakeUpdater{can: true, restarted: make(chan struct{}), history: hist, done: done}
	srv := selfUpdateServer(t, f)
	_, out := updateCall(t, srv, "GET", "/api/server/update", testOwner, "")
	if h, _ := out["history"].([]any); len(h) != historyShown {
		t.Fatalf("history shows %d: %v", len(h), out["history"])
	}
	if ld, _ := out["lastDone"].(map[string]any); ld["to"] != "0.1.14" || ld["endAt"] != float64(200) {
		t.Fatalf("lastDone comes from the updater, not the shown five: %v", out["lastDone"])
	}
	if _, ok := out["latestCheckedAt"]; ok {
		t.Fatal("no check has run")
	}
	srv.latestAt.Store(500)
	if _, out := updateCall(t, srv, "GET", "/api/server/update", testOwner, ""); out["latestCheckedAt"] != float64(500) {
		t.Fatalf("latestCheckedAt: %v", out)
	}
	f.fail = errors.New("boom")
	updateCall(t, srv, "POST", "/api/server/update", testOwner, `{"version":"0.1.15"}`)
	out = waitState(t, srv, "failed")
	if at, _ := out["at"].(float64); at == 0 {
		t.Fatalf("at: %v", out)
	}
	if end, _ := out["endAt"].(float64); end < out["at"].(float64) {
		t.Fatalf("endAt: %v", out)
	}
	if !slices.Contains(srv.features(), FeatureServerUpdateInfo) {
		t.Fatal("feature missing")
	}
	f2 := &fakeUpdater{can: true, restarted: make(chan struct{})}
	if _, out := updateCall(t, selfUpdateServer(t, f2), "GET", "/api/server/update", testOwner, ""); out["history"] == nil || out["lastDone"] != nil {
		t.Fatalf("empty history is a list, no lastDone: %v", out)
	}
}

func TestVersionNotesByLang(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/VERSION":
			w.Write([]byte("0.2.0\n"))
		case "/releases":
			json.NewEncoder(w).Encode([]map[string]string{{"tag_name": "v0.2.0", "body": "## Changes\n- New thing\n## 바뀐 점\n- 새 기능\n"}, {"tag_name": "v0.1.7"}, {"tag_name": "v0.1.6", "body": "* running"}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	vs := versionServer(t, Options{Version: "0.1.6", LatestURL: ts.URL + "/VERSION", NotesURL: ts.URL + "/releases", LatestClient: ts.Client()})
	waitLatest(t, vs.URL)
	deadline := time.Now().Add(testlimit.Wait)
	for {
		_, body := getVersion(t, vs.URL)
		var got struct {
			LatestNotes       []string            `json:"latestNotes"`
			LatestNotesByLang map[string][]string `json:"latestNotesByLang"`
			NewReleases       []releaseNote       `json:"newReleases"`
		}
		json.Unmarshal([]byte(body), &got)
		if slices.Equal(got.LatestNotesByLang["ko"], []string{"새 기능"}) && slices.Equal(got.LatestNotes, []string{"New thing"}) {
			if n := got.NewReleases; len(n) != 2 || n[0].Release != "0.2.0" || n[0].ByLang["ko"][0] != "새 기능" || n[1].Release != "0.1.7" || n[1].Notes != nil {
				t.Fatalf("newReleases: %+v", n)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("version: %s", body)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

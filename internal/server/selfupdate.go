package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// FeatureServerUpdate: the owner can update this server from the app (/api/server/update).
const FeatureServerUpdate = "server.update"

// FeatureServerUpdateInfo: /api/server/update also carries at, endAt, history, lastDone and latestCheckedAt.
const FeatureServerUpdateInfo = "server.update.info"

const historyShown = 5

// Updater replaces this server's executable with a newer signed release and restarts the process. main supplies it.
type Updater interface {
	// Can reports whether this server may update itself to version to, and why not (a sentence for people).
	Can(to string) (bool, string)
	// Install downloads, verifies, and puts the release in place. progress gets "downloading", "verifying", "installing".
	Install(ctx context.Context, to string, progress func(state string)) error
	// Restart asks the process to shut down and exec the new executable. It returns at once.
	Restart()
	// Last is the outcome an earlier run recorded ("done" or "failed"), or a zero record.
	Last() UpdateRecord
	// History is the finished updates kept on disk, newest first.
	History() []UpdateRecord
	// LastDone is the last update that finished, kept apart from History, or a zero record.
	LastDone() UpdateRecord
}

// UpdateRecord is one update's outcome as the app sees it.
type UpdateRecord struct {
	State string `json:"state"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Error string `json:"error,omitempty"`
	At    int64  `json:"at,omitempty"`    // unix ms the update started; 0 when not known (a version found serving at start)
	EndAt int64  `json:"endAt,omitempty"` // unix ms it finished (done or failed)
}

const checkEvery = time.Minute

type selfUpdate struct {
	mu      sync.Mutex
	running bool
	now     UpdateRecord // this run's update; empty State means none started
	checked time.Time    // last manual latest check
	failed  time.Time    // when this run's last update failed; a retry waits checkEvery
}

// canOperate: only the owner on the computer that still belongs to them may touch its executable.
func (s *Server) canOperate(owner string) bool {
	return owner == s.store.OwnerID() && !s.store.HandedOver()
}

func (s *Server) updateRecord() UpdateRecord {
	s.upd.mu.Lock()
	r := s.upd.now
	s.upd.mu.Unlock()
	if r.State != "" {
		return r
	}
	if s.opts.Updater != nil {
		if last := s.opts.Updater.Last(); last.State != "" {
			return last
		}
	}
	return UpdateRecord{State: "idle"}
}

func (s *Server) updateStatus() map[string]any {
	r := s.updateRecord()
	latest := s.latestVersion()
	ok, reason := false, "이 서버는 앱에서 올릴 수 없어요"
	var retryAt *int64
	if s.opts.Updater != nil {
		if r.State == "downloading" || r.State == "verifying" || r.State == "installing" || r.State == "restarting" {
			ok, reason = false, "" // the file on disk is already changing
		} else if wait := s.retryWait(); wait > 0 {
			ok, reason = false, "1분 뒤 다시 할 수 있어요"
			out0 := time.Now().Add(wait).UnixMilli()
			retryAt = &out0
		} else if latest == "" || !versionLess(s.opts.Version, latest) {
			ok, reason = false, "이미 최신이에요"
		} else {
			ok, reason = s.opts.Updater.Can(latest)
		}
	}
	out := map[string]any{"state": r.State, "canUpdate": ok, "current": s.opts.Version}
	if r.From != "" {
		out["from"] = r.From
	}
	if r.To != "" {
		out["to"] = r.To
	}
	if r.Error != "" {
		out["error"] = r.Error
	}
	if latest != "" {
		out["latest"] = latest
	}
	if !ok && reason != "" {
		out["reason"] = reason
	}
	if retryAt != nil {
		out["retryAt"] = *retryAt
	}
	if r.At > 0 {
		out["at"] = r.At
	}
	if r.EndAt > 0 {
		out["endAt"] = r.EndAt
	}
	if at := s.latestAt.Load(); at > 0 {
		out["latestCheckedAt"] = at
	}
	if s.opts.Updater != nil {
		hist := s.opts.Updater.History()
		if d := s.opts.Updater.LastDone(); d.State == "done" {
			out["lastDone"] = d
		}
		if len(hist) > historyShown {
			hist = hist[:historyShown]
		}
		if hist == nil {
			hist = []UpdateRecord{}
		}
		out["history"] = hist
	}
	return out
}

func (s *Server) selfUpdateRoutes() {
	if s.opts.Updater == nil {
		return
	}
	m := s.mux
	m.HandleFunc("GET /api/server/update", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		if !s.canOperate(owner) {
			return reject(http.StatusForbidden, "only the server owner on this computer")
		}
		writeJSON(w, http.StatusOK, s.updateStatus())
		return nil
	}))

	m.HandleFunc("POST /api/server/update", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		if !s.canOperate(owner) {
			return reject(http.StatusForbidden, "only the server owner on this computer")
		}
		var b struct {
			Version string `json:"version"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&b) != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		latest := s.latestVersion()
		if b.Version == "" || b.Version != latest || !versionLess(s.opts.Version, latest) {
			return reject(http.StatusBadRequest, "only the newest release above the running one")
		}
		if ok, reason := s.opts.Updater.Can(latest); !ok {
			return reject(http.StatusConflict, reason)
		}
		s.upd.mu.Lock()
		if s.upd.running {
			s.upd.mu.Unlock()
			return reject(http.StatusConflict, "update already running")
		}
		if time.Since(s.upd.failed) < checkEvery { // each try downloads the whole release again; GET says so too (retryAt)
			s.upd.mu.Unlock()
			return reject(http.StatusTooManyRequests, "1분 뒤 다시 할 수 있어요")
		}
		s.upd.running = true
		s.upd.now = UpdateRecord{State: "downloading", From: s.opts.Version, To: latest, At: time.Now().UnixMilli()}
		s.upd.mu.Unlock()
		s.bg.Add(1)
		go s.runSelfUpdate(latest)
		writeJSON(w, http.StatusAccepted, s.updateStatus())
		return nil
	}))

	m.HandleFunc("POST /api/server/update/check", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		if !s.canOperate(owner) {
			return reject(http.StatusForbidden, "only the server owner on this computer")
		}
		s.upd.mu.Lock()
		due := time.Since(s.upd.checked) >= checkEvery
		if due {
			s.upd.checked = time.Now()
		}
		s.upd.mu.Unlock()
		if due && s.opts.LatestURL != "" {
			s.checkLatest(r.Context())
		}
		writeJSON(w, http.StatusOK, s.updateStatus())
		return nil
	}))
}

func (s *Server) runSelfUpdate(to string) {
	defer s.bg.Done()
	set := func(state, msg string) {
		s.upd.mu.Lock()
		s.upd.now.State, s.upd.now.Error = state, msg
		if state == "failed" {
			s.upd.running = false
			s.upd.failed = time.Now()
			s.upd.now.EndAt = s.upd.failed.UnixMilli()
		}
		s.upd.mu.Unlock()
	}
	if err := s.opts.Updater.Install(s.ctx, to, func(state string) { set(state, "") }); err != nil {
		set("failed", err.Error())
		return
	}
	set("restarting", "")
	s.opts.Updater.Restart()
}

// versionLess reports a < b for x.y.z strings; anything else is not less.
func versionLess(a, b string) bool {
	if !releaseVersion.MatchString(a) || !releaseVersion.MatchString(b) {
		return false
	}
	var x, y [3]int
	if _, err := fmt.Sscanf(a, "%d.%d.%d", &x[0], &x[1], &x[2]); err != nil {
		return false
	}
	if _, err := fmt.Sscanf(b, "%d.%d.%d", &y[0], &y[1], &y[2]); err != nil {
		return false
	}
	for i := range 3 {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return false
}

// retryWait is how long a failed update must wait before the next try, or 0.
func (s *Server) retryWait() time.Duration {
	s.upd.mu.Lock()
	defer s.upd.mu.Unlock()
	if s.upd.failed.IsZero() {
		return 0
	}
	if w := checkEvery - time.Since(s.upd.failed); w > 0 {
		return w
	}
	return 0
}

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/store"
)

const (
	updateStateFile = "update-state.json"
	updateLockFile  = ".kyeot-update.lock"
	updateWatch     = 5 * time.Minute // a new version not serving by then is given up
	staleStaged     = time.Hour
)

// updateState is the record shared by every future version: keep field meanings while V stays 1.
type updateState struct {
	V          int    `json:"v"`
	State      string `json:"state"` // installing, restarting, done, failed
	From       string `json:"from"`
	To         string `json:"to"`
	FromSchema int    `json:"fromSchema"`
	PrevSha256 string `json:"prevSha256"`
	At         int64  `json:"at"` // unix ms when installing began
	Attempts   int    `json:"attempts"`
	Error      string `json:"error,omitempty"`
	FailedTo   string `json:"failedTo,omitempty"` // a version that would not start; not offered again
	EndAt      int64  `json:"endAt,omitempty"`    // unix ms it became done or failed
}

// lockUpdate serializes kyeot update and the in-server update on one executable folder.
func lockUpdate(dir string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, updateLockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := tryLock(f); err != nil {
		f.Close()
		if errors.Is(err, errDataBusy) {
			return nil, errors.New(tr("다른 업데이트가 이미 돌고 있다"))
		}
		return nil, err
	}
	return func() { unlock(f); f.Close() }, nil
}

func readUpdateState(dir string) (*updateState, error) {
	b, err := os.ReadFile(filepath.Join(dir, updateStateFile))
	if err != nil {
		return nil, err
	}
	var st updateState
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	if st.V != 1 {
		return nil, fmt.Errorf("update state format %d", st.V)
	}
	return &st, nil
}

// writeUpdateState replaces the file whole: temp file, fsync, rename, folder fsync.
// A done or failed state is also added to the update history.
func writeUpdateState(dir string, st *updateState) error {
	st.V = 1
	end := st.State == "done" || st.State == "failed"
	if end && st.EndAt == 0 {
		st.EndAt = time.Now().UnixMilli()
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := writeDurable(filepath.Join(dir, updateStateFile), b, 0o600); err != nil {
		return err
	}
	if end {
		if err := addHistory(dir, recordOf(st)); err != nil {
			log.Printf("update: history: %v", err)
		}
	}
	return nil
}

func writeDurable(path string, b []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

type shaSeen struct {
	size int64
	mod  time.Time
	ino  uint64
	sum  string
}

var (
	shaMu    sync.Mutex
	shaCache = map[string]shaSeen{}
)

// cachedSha256 skips re-reading a file whose size, modification time, and inode are unchanged (the status is polled every 2s).
// Only the folder owner can rewrite it in place with the same size and time.
func cachedSha256(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	ino := inodeOf(fi)
	shaMu.Lock()
	c, ok := shaCache[path]
	shaMu.Unlock()
	if ok && c.size == fi.Size() && c.mod.Equal(fi.ModTime()) && c.ino == ino {
		return c.sum, nil
	}
	sum, err := fileSha256(path)
	if err != nil {
		return "", err
	}
	shaMu.Lock()
	shaCache[path] = shaSeen{fi.Size(), fi.ModTime(), ino, sum}
	shaMu.Unlock()
	return sum, nil
}

func fileSha256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// copyDurable copies src to dst (mode 0755) and syncs it to disk.
func copyDurable(src, dst string) error {
	if err := copyExecutable(src, dst); err != nil {
		return err
	}
	f, err := os.Open(dst)
	if err != nil {
		return err
	}
	err = f.Sync()
	f.Close()
	if err != nil {
		return err
	}
	return syncDir(filepath.Dir(dst))
}

// selfUpdater is the server's Updater: same release checks as kyeot update, plus the state file and restart.
type selfUpdater struct {
	plan      updatePlan
	dataDir   string
	startSha  string // the executable's sha256 when this process started
	restartCh chan struct{}
	once      sync.Once
	ownerOK   func() string // non-empty: why this folder may not be updated by this account
	foreign   func() bool   // the registered server service runs another executable
	held      func()        // the update lock after a good install; kept reachable so no finalizer closes it before exec
}

func newSelfUpdater(dataDir string) *selfUpdater {
	p := updatePlan{current: version, goos: runtime.GOOS, goarch: runtime.GOARCH, base: defaultReleaseBase, keys: releasePubkeys, client: releaseClient(false)}
	if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		p.exe = exe
	}
	testRelease(&p) // updatetest builds only
	u := &selfUpdater{plan: p, dataDir: dataDir, restartCh: make(chan struct{})}
	if p.exe != "" {
		u.startSha, _ = fileSha256(p.exe)
	}
	u.ownerOK = func() string { return folderSafe(filepath.Dir(p.exe)) }
	u.foreign = func() bool { return foreignService(serverHost(), p.exe, os.Getpid(), queryCommand) }
	return u
}

// foreignService: the registered server service runs another program, and this process is not the one it watches.
func foreignService(h host, exe string, pid int, query func(name string, args ...string) (string, error)) bool {
	s, ok := serviceFor(h)
	if !ok || h.home == "" {
		return false
	}
	b, err := os.ReadFile(s.file)
	if err != nil {
		return false
	}
	prog := savedProgram(h.goos, string(b))
	if prog == "" || sameExe(prog, exe) {
		return false
	}
	return pid <= 0 || servicePID(h, query) != pid
}

// servicePID is the process launchd or systemd watches for the server service, 0 if unknown. Environment and cgroup are inherited by children, so they are not used.
func servicePID(h host, query func(name string, args ...string) (string, error)) int {
	sp := h.sp()
	switch h.goos {
	case "darwin":
		for _, domain := range []string{"gui/", "user/"} {
			out, err := query("launchctl", "print", domain+strconv.Itoa(h.uid)+"/"+sp.label)
			if err != nil {
				continue
			}
			for _, line := range strings.Split(out, "\n") {
				if v, ok := strings.CutPrefix(line, "\tpid = "); ok { // top level only; nested blocks are indented deeper
					n, _ := strconv.Atoi(strings.TrimSpace(v))
					return n
				}
			}
		}
	case "linux":
		out, err := query("systemctl", "--user", "show", "-p", "MainPID", "--value", sp.unit+".service")
		if err == nil {
			n, _ := strconv.Atoi(strings.TrimSpace(out))
			return n
		}
	}
	return 0
}

func queryCommand(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

func (u *selfUpdater) Can(to string) (bool, string) {
	p := u.plan
	switch {
	case p.goos != "darwin" && p.goos != "linux":
		return false, "곁 서버는 맥과 리눅스에서만 앱으로 올릴 수 있어요"
	case !semver.MatchString(p.current):
		return false, "이 서버는 릴리스 판이 아니에요"
	case p.exe == "":
		return false, "서버 실행 파일을 찾지 못했어요"
	case strings.Contains(p.exe, "/Cellar/"):
		return false, "brew upgrade kyeot 로 올려 주세요"
	}
	if why := u.ownerOK(); why != "" {
		return false, why
	}
	if now, err := cachedSha256(p.exe); err != nil || now != u.startSha {
		return false, "서버 파일이 이미 바뀌었어요. 서버를 다시 켜 주세요"
	}
	if st, err := readUpdateState(u.dataDir); err == nil && st.FailedTo == to {
		return false, "이 판은 켜지지 않아 되돌렸어요"
	}
	if u.foreign() {
		return false, "서비스가 다른 kyeot 를 돌리고 있어요"
	}
	return true, ""
}

// Install follows the reviewed order: prev copy, state file, rename, then restarting. Any failure leaves the running version in place.
func (u *selfUpdater) Install(ctx context.Context, to string, progress func(string)) (err error) {
	if ok, why := u.Can(to); !ok {
		return errors.New(why)
	}
	started := time.Now().UnixMilli()
	defer func() { // every failed try lands in the history; one already written with the same start is replaced
		if err != nil {
			if herr := addHistory(u.dataDir, server.UpdateRecord{State: "failed", From: u.plan.current, To: to, Error: err.Error(), At: started}); herr != nil {
				log.Printf("update: history: %v", herr)
			}
		}
	}()
	p := u.plan
	dir := filepath.Dir(p.exe)
	unlockUpdate, err := lockUpdate(dir)
	if err != nil {
		return err
	}
	installed := false
	defer func() {
		if !installed {
			unlockUpdate()
		}
	}() // kept after a good install: exec closes it, so kyeot update cannot slip in before the restart
	staged, err := stageRelease(ctx, p, strings.TrimSuffix(p.base, "/"), to, progress)
	if err != nil {
		return err
	}
	defer os.Remove(staged)
	progress("installing")
	prev := filepath.Join(dir, "kyeot.prev")
	if err := copyDurable(p.exe, prev); err != nil {
		return fmt.Errorf("이전 판을 남기지 못해 설치하지 않았어요: %w", err)
	}
	prevSha, err := fileSha256(prev)
	if err != nil || prevSha != u.startSha {
		return errors.New("이전 판을 남기지 못해 설치하지 않았어요")
	}
	st := &updateState{State: "installing", From: p.current, To: to, FromSchema: store.SchemaVersion, PrevSha256: prevSha, At: started}
	if err := writeUpdateState(u.dataDir, st); err != nil {
		return err
	}
	if err := os.Rename(staged, p.exe); err != nil {
		st.State, st.Error = "failed", err.Error()
		writeUpdateState(u.dataDir, st)
		return err
	}
	if err := syncDir(dir); err != nil {
		log.Printf("update: folder sync: %v", err)
	}
	st.State = "restarting"
	if err := writeUpdateState(u.dataDir, st); err != nil {
		return err
	}
	installed = true
	u.held = unlockUpdate
	return nil
}

func (u *selfUpdater) Restart() { u.once.Do(func() { close(u.restartCh) }) }

func (u *selfUpdater) Last() server.UpdateRecord {
	st, err := readUpdateState(u.dataDir)
	if err != nil || (st.State != "done" && st.State != "failed") {
		return server.UpdateRecord{}
	}
	return recordOf(st)
}

func (u *selfUpdater) History() []server.UpdateRecord {
	h, _ := readHistory(u.dataDir)
	return h.Entries
}

func (u *selfUpdater) LastDone() server.UpdateRecord {
	if h, _ := readHistory(u.dataDir); h.Done != nil {
		return *h.Done
	}
	return server.UpdateRecord{}
}

// startAction is what the server start does about an earlier update.
type startAction struct {
	watch   bool   // a new version is on its first try: give up after updateWatch
	execOld string // run this executable instead (rolled back)
}

// recoverUpdate runs once per server start, inside the data lock, before the DB opens.
func recoverUpdate(dataDir, dbPath, exe string) (startAction, error) {
	removeStaleStaged(filepath.Dir(exe))
	st, err := readUpdateState(dataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return startAction{}, nil
	}
	if err != nil {
		log.Printf("update state unreadable, ignored: %v", err)
		return startAction{}, nil
	}
	switch st.State {
	case "installing":
		if sha, _ := fileSha256(exe); sha == st.PrevSha256 {
			st.State, st.Error = "failed", "설치 중에 멈췄어요"
			return startAction{}, writeUpdateState(dataDir, st)
		}
		st.State = "restarting" // the rename happened before the state change reached disk
		fallthrough
	case "restarting":
		if st.Attempts == 0 {
			st.Attempts = 1
			return startAction{watch: true}, writeUpdateState(dataDir, st)
		}
		return rollBack(dataDir, dbPath, exe, st)
	}
	return startAction{}, nil
}

// rollBack puts the previous executable and, if the schema moved, the pre-migration DB back.
func rollBack(dataDir, dbPath, exe string, st *updateState) (startAction, error) {
	dir := filepath.Dir(exe)
	prev := filepath.Join(dir, "kyeot.prev")
	if sha, err := fileSha256(prev); err != nil || sha != st.PrevSha256 {
		st.State, st.Error = "failed", "새 판이 켜지지 않았는데 되돌릴 파일이 없어요"
		log.Printf("update: %s; see %s", st.Error, rollbackDoc)
		return startAction{}, writeUpdateState(dataDir, st)
	}
	ver, err := store.FileSchema(dbPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		st.State, st.Error = "failed", "새 판이 켜지지 않았는데 이전 데이터를 확인하지 못했어요"
		log.Printf("update: %s: %v; see %s", st.Error, err, rollbackDoc)
		return startAction{}, writeUpdateState(dataDir, st)
	}
	if err == nil && ver > st.FromSchema {
		bak, err := preMigrationBackup(dbPath, st.FromSchema, time.UnixMilli(st.At))
		if err != nil {
			st.State, st.Error = "failed", "새 판이 켜지지 않았는데 이전 데이터를 찾지 못했어요"
			log.Printf("update: %s: %v; see %s", st.Error, err, rollbackDoc)
			return startAction{}, writeUpdateState(dataDir, st)
		}
		if err := restoreDB(dbPath, bak); err != nil {
			return startAction{}, err
		}
		log.Printf("update: restored %s from %s", dbPath, bak)
	}
	if err := copyDurable(prev, exe+".rollback"); err != nil {
		return startAction{}, err
	}
	if err := os.Rename(exe+".rollback", exe); err != nil {
		return startAction{}, err
	}
	syncDir(dir)
	st.State, st.FailedTo = "failed", st.To
	st.Error = fmt.Sprintf("새 판이 켜지지 않아 %s 로 되돌렸어요", st.From)
	if err := writeUpdateState(dataDir, st); err != nil {
		return startAction{}, err
	}
	log.Printf("update: %s did not start, rolled back to %s", st.To, st.From)
	takeBackSkill()
	return startAction{execOld: exe}, nil
}

// preMigrationBackup is the newest kyeot.db.bak-<schema>-* made after the update began.
func preMigrationBackup(dbPath string, schema int, since time.Time) (string, error) {
	pattern := store.BackupGlob(dbPath, schema)
	names, err := filepath.Glob(pattern)
	if err != nil {
		return "", err
	}
	type cand struct {
		name string
		mod  time.Time
	}
	var cs []cand
	for _, n := range names {
		fi, err := os.Stat(n)
		if err != nil || !fi.Mode().IsRegular() || fi.ModTime().Before(since.Add(-time.Second)) {
			continue
		}
		cs = append(cs, cand{n, fi.ModTime()})
	}
	if len(cs) == 0 {
		return "", fmt.Errorf("no %s after %s", pattern, since.Format(time.RFC3339))
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].mod.After(cs[j].mod) })
	return cs[0].name, nil
}

// restoreDB swaps the backup in like kyeot restore: the old -wal and -shm go first so SQLite does not replay them onto it.
func restoreDB(dbPath, bak string) error {
	for _, f := range []string{dbPath + "-wal", dbPath + "-shm"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	tmp := dbPath + ".rollback"
	if err := copyFileSync(bak, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, dbPath); err != nil {
		return err
	}
	return syncDir(filepath.Dir(dbPath))
}

func copyFileSync(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// markUpdateDone records that the new version is serving. first is true on an update's first start.
// If done cannot be written the caller must exit: a later start would otherwise roll back a version that served.
func markUpdateDone(dataDir string) (first bool, err error) {
	st, rerr := readUpdateState(dataDir)
	if rerr != nil || st.State != "restarting" {
		return false, nil
	}
	st.State, st.Error = "done", ""
	var err2 error
	for i := 0; i < 3; i++ {
		if err2 = writeUpdateState(dataDir, st); err2 == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err2 != nil {
		return true, err2
	}
	log.Printf("update: now serving %s (was %s)", st.To, st.From)
	return true, nil
}

// removeStaleStaged drops half-downloaded files an interrupted update left.
func removeStaleStaged(dir string) {
	names, _ := filepath.Glob(filepath.Join(dir, ".kyeot.new.*"))
	for _, n := range names {
		if fi, err := os.Stat(n); err == nil && time.Since(fi.ModTime()) > staleStaged {
			os.Remove(n)
		}
	}
}

// giveUpNew records that the installed version could not be executed and puts kyeot.prev back, so the old
// version starts as failed (not done) and the same version is not offered again.
func giveUpNew(dataDir, exe string, cause error) error {
	if st, err := readUpdateState(dataDir); err == nil {
		st.State, st.FailedTo = "failed", st.To
		st.Error = fmt.Sprintf("새 판을 실행하지 못해 %s 로 되돌렸어요", st.From)
		if err := writeUpdateState(dataDir, st); err != nil {
			log.Printf("update: %v", err)
		}
	}
	log.Printf("update: could not start the new version: %v", cause)
	prev := filepath.Join(filepath.Dir(exe), "kyeot.prev")
	if err := copyDurable(prev, exe+".rollback"); err != nil {
		return err
	}
	return os.Rename(exe+".rollback", exe)
}

// watchUpdate gives up on a new version that is not serving within d: give is called (the process exits, the next start rolls back).
// The returned stop is safe to call more than once.
func watchUpdate(d time.Duration, give func()) (stop func()) {
	t := time.AfterFunc(d, func() {
		log.Printf("update: the new version did not start serving in %s; exiting so the next start rolls back", d)
		give()
	})
	return func() { t.Stop() }
}

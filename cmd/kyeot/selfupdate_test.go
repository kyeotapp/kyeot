package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

// selfUpdaterFor wires a fake release into the in-server updater with temp exe and data folders.
func selfUpdaterFor(t *testing.T, r *fakeRelease, current string) *selfUpdater {
	t.Helper()
	p, _ := r.plan(t, current)
	u := &selfUpdater{plan: p, dataDir: t.TempDir(), restartCh: make(chan struct{}), ownerOK: func() string { return "" }, foreign: func() bool { return false }}
	u.startSha, _ = fileSha256(p.exe)
	return u
}

func TestSelfInstallOrder(t *testing.T) {
	r := newFakeRelease(t, "0.2.0")
	u := selfUpdaterFor(t, r, "0.1.5")
	var steps []string
	if err := u.Install(context.Background(), "0.2.0", func(s string) { steps = append(steps, s) }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(steps, ",") != "downloading,verifying,installing" {
		t.Errorf("steps %v", steps)
	}
	if got, _ := exec.Command(u.plan.exe, "version").Output(); strings.TrimSpace(string(got)) != "0.2.0" {
		t.Errorf("new file: %q", got)
	}
	st, err := readUpdateState(u.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != "restarting" || st.From != "0.1.5" || st.To != "0.2.0" || st.FromSchema != store.SchemaVersion || st.PrevSha256 != u.startSha || st.Attempts != 0 {
		t.Fatalf("state %+v", st)
	}
	if prev, _ := os.ReadFile(filepath.Join(filepath.Dir(u.plan.exe), "kyeot.prev")); string(prev) != "old 0.1.5" {
		t.Errorf("kyeot.prev %q", prev)
	}
}

// A bad release leaves the running file and writes no state.
func TestSelfInstallRefusesBadSignature(t *testing.T) {
	r := newFakeRelease(t, "0.2.0")
	r.badSum = true
	u := selfUpdaterFor(t, r, "0.1.5")
	if err := u.Install(context.Background(), "0.2.0", func(string) {}); err == nil {
		t.Fatal("installed a tampered file")
	}
	if b, _ := os.ReadFile(u.plan.exe); string(b) != "old 0.1.5" {
		t.Fatalf("exe changed: %q", b)
	}
	if _, err := readUpdateState(u.dataDir); err == nil {
		t.Fatal("state written for a refused release")
	}
}

// When kyeot.prev cannot be made, the update stops before touching the executable.
func TestSelfInstallNeedsPrev(t *testing.T) {
	r := newFakeRelease(t, "0.2.0")
	u := selfUpdaterFor(t, r, "0.1.5")
	if err := os.Mkdir(filepath.Join(filepath.Dir(u.plan.exe), "kyeot.prev"), 0o755); err != nil { // a folder in the way
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(filepath.Dir(u.plan.exe), "kyeot.prev", "x"), []byte("x"), 0o644)
	if err := u.Install(context.Background(), "0.2.0", func(string) {}); err == nil {
		t.Fatal("went on without kyeot.prev")
	}
	if b, _ := os.ReadFile(u.plan.exe); string(b) != "old 0.1.5" {
		t.Fatalf("exe changed: %q", b)
	}
	if h := histOf(u.dataDir).Entries; len(h) != 1 || h[0].State != "failed" || h[0].Error == "" {
		t.Fatalf("a refused prev copy is a failed try in the history: %+v", h)
	}
}

func TestSelfCan(t *testing.T) {
	r := newFakeRelease(t, "0.2.0")
	u := selfUpdaterFor(t, r, "0.1.5")
	if ok, why := u.Can("0.2.0"); !ok {
		t.Fatalf("can: %s", why)
	}
	os.WriteFile(u.plan.exe, []byte("someone else's update"), 0o755)
	if ok, _ := u.Can("0.2.0"); ok {
		t.Error("disk file differs from the running one")
	}
	u2 := selfUpdaterFor(t, r, "0.1.5")
	writeUpdateState(u2.dataDir, &updateState{State: "failed", FailedTo: "0.2.0"})
	if ok, _ := u2.Can("0.2.0"); ok {
		t.Error("offered a version that was rolled back")
	}
	if ok, _ := u2.Can("0.2.1"); !ok {
		t.Error("a newer version should be offered again")
	}
	u2.ownerOK = func() string { return "nope" }
	if ok, why := u2.Can("0.2.1"); ok || why != "nope" {
		t.Error("unsafe folder")
	}
}

func TestFolderSafe(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o755)
	if why := folderSafe(dir); why != "" {
		t.Fatalf("own folder: %s", why)
	}
	os.Chmod(dir, 0o777)
	if why := folderSafe(dir); why == "" {
		t.Fatal("world-writable folder passed")
	}
	os.Chmod(dir, 0o775)
	if why := folderSafe(dir); why == "" {
		t.Fatal("group-writable folder passed")
	}
}

func TestUpdateLockExclusive(t *testing.T) {
	dir := t.TempDir()
	unlock, err := lockUpdate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockUpdate(dir); err == nil {
		t.Fatal("second lock taken")
	}
	unlock()
	again, err := lockUpdate(dir)
	if err != nil {
		t.Fatal(err)
	}
	again()
}

// recoverFixture: exe is the new version, kyeot.prev the old one, a DB at schema now.
type recoverFixture struct{ data, db, exe, prev, prevSha string }

func newRecoverFixture(t *testing.T) recoverFixture {
	t.Helper()
	bin, data := t.TempDir(), t.TempDir()
	f := recoverFixture{data: data, db: filepath.Join(data, "kyeot.db"), exe: filepath.Join(bin, "kyeot"), prev: filepath.Join(bin, "kyeot.prev")}
	os.WriteFile(f.exe, []byte("new"), 0o755)
	os.WriteFile(f.prev, []byte("old"), 0o755)
	f.prevSha, _ = fileSha256(f.prev)
	s, err := store.Open(f.db)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	return f
}

func TestRecoverNoState(t *testing.T) {
	f := newRecoverFixture(t)
	if act, err := recoverUpdate(f.data, f.db, f.exe); err != nil || act.watch || act.execOld != "" {
		t.Fatalf("%+v %v", act, err)
	}
}

func TestRecoverFirstTryThenDone(t *testing.T) {
	f := newRecoverFixture(t)
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", FromSchema: store.SchemaVersion, PrevSha256: f.prevSha, At: time.Now().UnixMilli()})
	act, err := recoverUpdate(f.data, f.db, f.exe)
	if err != nil || !act.watch || act.execOld != "" {
		t.Fatalf("first try: %+v %v", act, err)
	}
	if st, _ := readUpdateState(f.data); st.Attempts != 1 {
		t.Fatalf("attempts %d", st.Attempts)
	}
	if first, err := markUpdateDone(f.data); !first || err != nil {
		t.Fatalf("done not recorded: %v", err)
	}
	u := &selfUpdater{dataDir: f.data}
	if last := u.Last(); last.State != "done" || last.To != "0.2.0" {
		t.Fatalf("last %+v", last)
	}
	if act, _ := recoverUpdate(f.data, f.db, f.exe); act.watch || act.execOld != "" {
		t.Fatal("done must not act again")
	}
}

// A second start without done rolls the executable back and marks the version.
func TestRecoverRollsBack(t *testing.T) {
	f := newRecoverFixture(t)
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", FromSchema: store.SchemaVersion, PrevSha256: f.prevSha, At: time.Now().UnixMilli(), Attempts: 1})
	act, err := recoverUpdate(f.data, f.db, f.exe)
	if err != nil || act.execOld != f.exe {
		t.Fatalf("%+v %v", act, err)
	}
	if b, _ := os.ReadFile(f.exe); string(b) != "old" {
		t.Fatalf("exe %q", b)
	}
	st, _ := readUpdateState(f.data)
	if st.State != "failed" || st.FailedTo != "0.2.0" || !strings.Contains(st.Error, "0.1.5") {
		t.Fatalf("state %+v", st)
	}
}

// Rollback after a migration: -wal and -shm go, the pre-migration backup comes back.
func TestRecoverRestoresDB(t *testing.T) {
	f := newRecoverFixture(t)
	from := store.SchemaVersion - 1
	at := time.Now().Add(-time.Minute)
	bak := store.BackupName(f.db, from, time.Now())
	if err := os.WriteFile(bak, []byte("pre-migration"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := f.db + ".bak-" + strconv.Itoa(from) + "-20200101-000000" // from an earlier update: too old
	os.WriteFile(old, []byte("ancient"), 0o600)
	os.Chtimes(old, at.Add(-time.Hour), at.Add(-time.Hour))
	os.WriteFile(f.db+"-wal", []byte("wal of the new schema"), 0o600)
	os.WriteFile(f.db+"-shm", []byte("shm"), 0o600)
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", FromSchema: from, PrevSha256: f.prevSha, At: at.UnixMilli(), Attempts: 1})
	act, err := recoverUpdate(f.data, f.db, f.exe)
	if err != nil || act.execOld == "" {
		t.Fatalf("%+v %v", act, err)
	}
	if b, _ := os.ReadFile(f.db); string(b) != "pre-migration" {
		t.Fatalf("db %q", b)
	}
	for _, x := range []string{f.db + "-wal", f.db + "-shm"} {
		if _, err := os.Stat(x); !os.IsNotExist(err) {
			t.Errorf("%s left", x)
		}
	}
}

// Without the right kyeot.prev nothing is swapped; the state says why.
func TestRecoverWrongPrev(t *testing.T) {
	f := newRecoverFixture(t)
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", FromSchema: store.SchemaVersion, PrevSha256: "not-it", At: time.Now().UnixMilli(), Attempts: 1})
	act, err := recoverUpdate(f.data, f.db, f.exe)
	if err != nil || act.execOld != "" {
		t.Fatalf("%+v %v", act, err)
	}
	if b, _ := os.ReadFile(f.exe); string(b) != "new" {
		t.Fatal("swapped with an unknown prev")
	}
	if st, _ := readUpdateState(f.data); st.State != "failed" {
		t.Fatalf("state %+v", st)
	}
}

// Power lost during installing, before the rename: the old file still runs.
func TestRecoverInstallingBeforeRename(t *testing.T) {
	f := newRecoverFixture(t)
	oldSha, _ := fileSha256(f.exe)
	writeUpdateState(f.data, &updateState{State: "installing", From: "0.1.5", To: "0.2.0", PrevSha256: oldSha, At: time.Now().UnixMilli()})
	act, err := recoverUpdate(f.data, f.db, f.exe)
	if err != nil || act.watch || act.execOld != "" {
		t.Fatalf("%+v %v", act, err)
	}
	if st, _ := readUpdateState(f.data); st.State != "failed" {
		t.Fatalf("state %+v", st)
	}
}

// Power lost after the rename but before restarting was written: treated as the first try.
func TestRecoverInstallingAfterRename(t *testing.T) {
	f := newRecoverFixture(t)
	writeUpdateState(f.data, &updateState{State: "installing", From: "0.1.5", To: "0.2.0", FromSchema: store.SchemaVersion, PrevSha256: f.prevSha, At: time.Now().UnixMilli()})
	act, err := recoverUpdate(f.data, f.db, f.exe)
	if err != nil || !act.watch {
		t.Fatalf("%+v %v", act, err)
	}
}

func TestRemoveStaleStaged(t *testing.T) {
	dir := t.TempDir()
	old, fresh := filepath.Join(dir, ".kyeot.new.1"), filepath.Join(dir, ".kyeot.new.2")
	os.WriteFile(old, nil, 0o600)
	os.WriteFile(fresh, nil, 0o600)
	os.Chtimes(old, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour))
	removeStaleStaged(dir)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("stale file kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("fresh file removed")
	}
}

// restoreDB drops the newer schema's -wal and -shm itself, before the backup goes in.
func TestRestoreDBDropsWAL(t *testing.T) {
	dir := t.TempDir()
	db, bak := filepath.Join(dir, "kyeot.db"), filepath.Join(dir, "kyeot.db.bak-1-x")
	os.WriteFile(db, []byte("new"), 0o600)
	os.WriteFile(bak, []byte("old"), 0o600)
	os.WriteFile(db+"-wal", []byte("wal"), 0o600)
	os.WriteFile(db+"-shm", []byte("shm"), 0o600)
	if err := restoreDB(db, bak); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(db); string(b) != "old" {
		t.Fatalf("db %q", b)
	}
	for _, x := range []string{db + "-wal", db + "-shm"} {
		if _, err := os.Stat(x); !os.IsNotExist(err) {
			t.Errorf("%s left", x)
		}
	}
}

// exec of the new file failed: the old one goes back and the state says failed, so it is neither done nor offered again.
func TestGiveUpNew(t *testing.T) {
	f := newRecoverFixture(t)
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", FromSchema: store.SchemaVersion, PrevSha256: f.prevSha, At: time.Now().UnixMilli()})
	if err := giveUpNew(f.data, f.exe, os.ErrPermission); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f.exe); string(b) != "old" {
		t.Fatalf("exe %q", b)
	}
	st, _ := readUpdateState(f.data)
	if st.State != "failed" || st.FailedTo != "0.2.0" {
		t.Fatalf("state %+v", st)
	}
	if first, _ := markUpdateDone(f.data); first {
		t.Fatal("the old version recorded done")
	}
}

// When the DB schema cannot be read, nothing is swapped: the old binary would only die on a newer DB.
func TestRecoverSchemaUnreadable(t *testing.T) {
	f := newRecoverFixture(t)
	os.WriteFile(f.db, []byte("not a database at all, just some bytes that are long enough"), 0o600)
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", FromSchema: store.SchemaVersion - 1, PrevSha256: f.prevSha, At: time.Now().UnixMilli(), Attempts: 1})
	act, err := recoverUpdate(f.data, f.db, f.exe)
	if err != nil || act.execOld != "" {
		t.Fatalf("%+v %v", act, err)
	}
	if b, _ := os.ReadFile(f.exe); string(b) != "new" {
		t.Fatal("binary swapped without knowing the schema")
	}
	if st, _ := readUpdateState(f.data); st.State != "failed" || !strings.Contains(st.Error, "확인하지 못했어요") {
		t.Fatalf("state %+v", st)
	}
}

// The backup Store.Open really makes before a migration is the one the rollback finds.
func TestPreMigrationBackupFromStoreOpen(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "kyeot.db")
	s, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	from := store.SchemaVersion - 1
	conn, err := sql.Open("sqlite", "file:"+db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("PRAGMA user_version = " + strconv.Itoa(from)); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	since := time.Now().Add(-time.Second)
	if s, err = store.Open(db); err != nil { // migrates from-1 → now and backs up first
		t.Fatal(err)
	}
	s.Close()
	bak, err := preMigrationBackup(db, from, since)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := store.FileSchema(bak); err != nil || v != from {
		t.Fatalf("backup %s schema %d %v", bak, v, err)
	}
}

func TestWatchUpdate(t *testing.T) {
	gave := make(chan struct{}, 1)
	stop := watchUpdate(20*time.Millisecond, func() { gave <- struct{}{} })
	select {
	case <-gave:
	case <-time.After(testlimit.Wait):
		t.Fatal("the watch never gave up")
	}
	stop()
	quiet := make(chan struct{}, 1)
	stop = watchUpdate(50*time.Millisecond, func() { quiet <- struct{}{} })
	stop()
	stop()
	select {
	case <-quiet:
		t.Fatal("gave up after stop")
	case <-time.After(150 * time.Millisecond): // quiet: must not give up after stop
	}
}

// A hand-started server whose new version died is started again much later: it still rolls back.
// Time alone cannot tell a version that served from one that never did.
func TestRecoverLateManualStartRollsBack(t *testing.T) {
	f := newRecoverFixture(t)
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", FromSchema: store.SchemaVersion, PrevSha256: f.prevSha, At: time.Now().Add(-20 * time.Minute).UnixMilli(), Attempts: 1})
	act, err := recoverUpdate(f.data, f.db, f.exe)
	if err != nil || act.execOld != f.exe {
		t.Fatalf("%+v %v", act, err)
	}
	if b, _ := os.ReadFile(f.exe); string(b) != "old" {
		t.Fatal("a version that never served was kept")
	}
	if st, _ := readUpdateState(f.data); st.State != "failed" || st.FailedTo != "0.2.0" {
		t.Fatalf("state %+v", st)
	}
}

// When done cannot be written the caller hears it (and exits), instead of leaving restarting for a later rollback.
func TestMarkUpdateDoneReportsWriteFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the read-only folder")
	}
	f := newRecoverFixture(t)
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", PrevSha256: f.prevSha, At: time.Now().UnixMilli(), Attempts: 1})
	os.Chmod(f.data, 0o500)
	t.Cleanup(func() { os.Chmod(f.data, 0o755) })
	first, err := markUpdateDone(f.data)
	if !first || err == nil {
		t.Fatalf("first %v err %v", first, err)
	}
}

// A wrapper script in the service file (the dev mac's run-server.sh) is fine only when this process is the one the service watches.
func TestForeignServiceWrapper(t *testing.T) {
	wrap := map[string]string{
		"darwin": "<plist><dict><key>ProgramArguments</key>\n\t<array>\n\t\t<string>/bin/sh</string>\n\t\t<string>/srv/kyeot/run-server.sh</string>\n\t</array></dict></plist>\n",
		"linux":  "[Service]\nExecStart=/bin/sh /srv/kyeot/run-server.sh\n",
	}
	launchd := func(pid string) string { // shape of launchctl print; a nested pid must not count
		return "gui/501/app.kyeot.server = {\n\tactive count = 1\n\tendpoints = {\n\t\tpid = 777\n\t}\n\tstate = running\n" + pid + "\tprogram = /bin/sh\n}\n"
	}
	const me = 4242
	type q = func(name string, args ...string) (string, error)
	fail := func(string, ...string) (string, error) { return "", errors.New("no such service") }
	cases := map[string][]struct {
		name  string
		query q
		want  bool
	}{
		"darwin": {
			{"the service watches this process", func(n string, a ...string) (string, error) { return launchd("\tpid = 4242\n"), nil }, false},
			{"a child that inherited the service's environment", func(n string, a ...string) (string, error) { return launchd("\tpid = 38409\n"), nil }, true},
			{"service not running", func(n string, a ...string) (string, error) { return launchd(""), nil }, true},
			{"launchctl fails", fail, true},
			{"only the user domain has it", func(n string, a ...string) (string, error) {
				if strings.HasPrefix(a[1], "gui/") {
					return "", errors.New("not found")
				}
				return launchd("\tpid = 4242\n"), nil
			}, false},
		},
		"linux": {
			{"the service watches this process", func(n string, a ...string) (string, error) { return "4242\n", nil }, false},
			{"a process in the service's cgroup", func(n string, a ...string) (string, error) { return "38409\n", nil }, true},
			{"service not running", func(n string, a ...string) (string, error) { return "0\n", nil }, true},
			{"systemctl fails", fail, true},
		},
	}
	for _, goos := range []string{"darwin", "linux"} {
		for _, c := range cases[goos] {
			t.Run(goos+" "+c.name, func(t *testing.T) {
				h, _ := serverFakeHost(t, goos)
				s, _ := serviceFor(h)
				os.MkdirAll(filepath.Dir(s.file), 0o755)
				os.WriteFile(s.file, []byte(wrap[goos]), 0o644)
				var asked []string
				query := func(n string, a ...string) (string, error) {
					asked = append(asked, n+" "+strings.Join(a, " "))
					return c.query(n, a...)
				}
				if got := foreignService(h, h.exe, me, query); got != c.want {
					t.Errorf("foreign = %v, want %v (asked %q)", got, c.want, asked)
				}
				if len(asked) == 0 || !strings.Contains(asked[0], map[string]string{"darwin": "/app.kyeot.server", "linux": "MainPID --value kyeot-server.service"}[goos]) {
					t.Errorf("asked the wrong service: %q", asked)
				}
			})
		}
		t.Run(goos+" service runs this file", func(t *testing.T) {
			h, _ := serverFakeHost(t, goos)
			s, _ := serviceFor(h)
			os.MkdirAll(filepath.Dir(s.file), 0o755)
			os.WriteFile(s.file, []byte(s.content), 0o644)
			if foreignService(h, h.exe, me, fail) {
				t.Error("a service running this executable is not foreign")
			}
		})
	}
}

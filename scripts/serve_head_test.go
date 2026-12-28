package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// serveRig is a server checkout with its own origin, a live folder (data/, bin/) and fake tools. git is real.
type serveRig struct {
	src, origin, other, root, bin, log string
}

// The fake build result. check-db answers from the committed file "opens", so each commit can be a binary that opens the DB or not.
const fakeServeGo = `#!/bin/sh
case "$1" in
build)
  while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; shift; done
  { echo '#!/bin/sh'; echo "# built $(cat commit)"; echo "echo \"\$1 \$2\" >> '$SERVE_LOG'"; echo "exit $(cat opens)"; } > "$out"
  chmod +x "$out" ;;
esac
`

const fakeServeSqlite = `#!/bin/sh
case "$2" in
.backup*) [ -z "${FAKE_BACKUP_FAILS:-}" ] || exit 1; cp "$1" "${2#.backup }" ;;
*integrity_check*) echo "${FAKE_INTEGRITY:-ok}" ;;
esac
`

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func newServeRig(t *testing.T) serveRig {
	t.Helper()
	dir := t.TempDir()
	r := serveRig{src: filepath.Join(dir, "src"), origin: filepath.Join(dir, "origin.git"), other: filepath.Join(dir, "other"),
		root: filepath.Join(dir, "live"), bin: filepath.Join(dir, "fakebin"), log: filepath.Join(dir, "log")}
	script, err := os.ReadFile("serve-head.sh")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(r.src, "scripts/serve-head.sh"), string(script))
	writeFile(t, filepath.Join(r.src, "VERSION"), "1.0.0\n")
	writeFile(t, filepath.Join(r.src, "commit"), "first\n")
	writeFile(t, filepath.Join(r.src, "opens"), "0\n")
	gitIn(t, r.src, "init", "-q", "-b", "main")
	gitIn(t, r.src, "add", ".")
	gitIn(t, r.src, "commit", "-qm", "first")
	gitIn(t, dir, "clone", "-q", "--bare", r.src, r.origin)
	gitIn(t, r.src, "remote", "add", "origin", r.origin)
	gitIn(t, r.src, "fetch", "-q", "origin")
	gitIn(t, dir, "clone", "-q", r.origin, r.other)

	writeFile(t, filepath.Join(r.root, "data/kyeot.db"), "db\n")
	writeFile(t, filepath.Join(r.root, "bin/kyeot"), "running\n")
	writeFile(t, filepath.Join(r.bin, "go"), fakeServeGo)
	writeFile(t, filepath.Join(r.bin, "sqlite3"), fakeServeSqlite)
	for _, name := range []string{"launchctl", "pkill", "curl", "sleep"} {
		writeFile(t, filepath.Join(r.bin, name), "#!/bin/sh\necho "+name+" >> \"$SERVE_LOG\"\n")
	}
	return r
}

// commit changes a file in the checkout at dir and commits it.
func (r serveRig) commit(t *testing.T, dir, file, body string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, file), body+"\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", file+" "+body)
}

func (r serveRig) run(t *testing.T, env ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", filepath.Join(r.src, "scripts/serve-head.sh"))
	cmd.Env = append(os.Environ(), append([]string{"KYEOT_ROOT=" + r.root, "SERVE_LOG=" + r.log, "KYEOT_SERVE_OLD=", "PATH=" + r.bin + ":" + os.Getenv("PATH")}, env...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r serveRig) read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// refused fails unless the script stopped with want in its output and left the live server alone.
func (r serveRig) refused(t *testing.T, out string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(out, want) {
		t.Errorf("not refused with %q: err %v\n%s", want, err, out)
	}
	if got := r.read(t, filepath.Join(r.root, "bin/kyeot")); got != "running\n" {
		t.Errorf("the live binary was replaced:\n%s", got)
	}
	if log := r.read(t, r.log); strings.Contains(log, "launchctl") || strings.Contains(log, "pkill") {
		t.Errorf("the live server was restarted:\n%s", log)
	}
	if n := strings.Count(gitIn(t, r.src, "worktree", "list"), "\n"); n != 0 {
		t.Errorf("a build worktree was left behind")
	}
}

func (r serveRig) served(t *testing.T, out string, err error, built string) {
	t.Helper()
	if err != nil {
		t.Fatalf("not served: %v\n%s", err, out)
	}
	if got := r.read(t, filepath.Join(r.root, "bin/kyeot")); !strings.Contains(got, "# built "+built+"\n") {
		t.Errorf("live binary is not %s:\n%s", built, got)
	}
	log := r.read(t, r.log)
	check, restart := strings.Index(log, "check-db "+filepath.Join(r.root, "data/backup-")), strings.Index(log, "launchctl")
	if check < 0 || restart < check {
		t.Errorf("the new binary must be asked about the DB copy before the restart:\n%s", log)
	}
}

func TestServeHeadServesMain(t *testing.T) {
	r := newServeRig(t)
	out, err := r.run(t)
	r.served(t, out, err, "first")
}

// A branch on top of main holds everything in main.
func TestServeHeadServesABranchOnTopOfMain(t *testing.T) {
	r := newServeRig(t)
	r.commit(t, r.src, "commit", "branch")
	out, err := r.run(t)
	r.served(t, out, err, "branch")
}

// The outage of 2026-12-28: the checkout was behind, and its own origin/main did not know it.
func TestServeHeadRefusesACommitBehindMain(t *testing.T) {
	r := newServeRig(t)
	r.commit(t, r.other, "commit", "second")
	gitIn(t, r.other, "push", "-q", "origin", "main")
	out, err := r.run(t)
	r.refused(t, out, err, "lacks 1 commit(s) of origin/main")

	out, err = r.run(t, "KYEOT_SERVE_OLD=1")
	r.served(t, out, err, "first")
}

func TestServeHeadRefusesWhenMainCannotBeFetched(t *testing.T) {
	r := newServeRig(t)
	gitIn(t, r.src, "remote", "set-url", "origin", filepath.Join(r.root, "nowhere"))
	out, err := r.run(t)
	r.refused(t, out, err, "could not fetch origin/main")
}

// KYEOT_SERVE_OLD allows an old commit, never a binary that cannot open the DB.
func TestServeHeadRefusesABinaryThatCannotOpenTheDB(t *testing.T) {
	r := newServeRig(t)
	r.commit(t, r.src, "opens", "1")
	for _, old := range []string{"", "1"} {
		out, err := r.run(t, "KYEOT_SERVE_OLD="+old)
		r.refused(t, out, err, "cannot open the live DB")
		if left, _ := filepath.Glob(filepath.Join(r.root, "data/backup-*")); len(left) != 0 {
			t.Errorf("a refusal left its DB copy behind: %v", left)
		}
	}
}

func TestServeHeadRefusesWithoutAGoodBackup(t *testing.T) {
	r := newServeRig(t)
	out, err := r.run(t, "FAKE_BACKUP_FAILS=1")
	r.refused(t, out, err, "DB backup failed")
	out, err = r.run(t, "FAKE_INTEGRITY=broken")
	r.refused(t, out, err, "DB backup failed")
}

// Without a DB there is nothing to check the new binary against: the live one may be kept elsewhere.
func TestServeHeadRefusesWithoutADB(t *testing.T) {
	r := newServeRig(t)
	if err := os.Remove(filepath.Join(r.root, "data/kyeot.db")); err != nil {
		t.Fatal(err)
	}
	out, err := r.run(t)
	r.refused(t, out, err, "no DB at")
}

func TestServeHeadSaysWhenTheBuildFails(t *testing.T) {
	r := newServeRig(t)
	writeFile(t, filepath.Join(r.bin, "go"), "#!/bin/sh\nexit 1\n")
	out, err := r.run(t)
	r.refused(t, out, err, "build or tests of")
}

func TestServeHeadNamesTheBackupsWhenTheServerStaysDown(t *testing.T) {
	r := newServeRig(t)
	writeFile(t, filepath.Join(r.bin, "curl"), "#!/bin/sh\nexit 7\n")
	out, err := r.run(t)
	if err == nil || !strings.Contains(out, "does not answer") || !strings.Contains(out, "bin/kyeot.bak-") {
		t.Errorf("err %v\n%s", err, out)
	}
}

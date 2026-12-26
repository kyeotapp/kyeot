package main

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	deckui "github.com/kyeotapp/kyeot/integrations/hermes/deck-ui"
	"github.com/kyeotapp/kyeot/internal/hermesbridge"
	"github.com/kyeotapp/kyeot/internal/store"
)

// A skill edited in place is replaced whatever version it claims, the edit is kept as a .bak, and one log line says so
// without quoting the file. An untouched one is silent.
func TestInstallSkillReplacesAnEditedCopyAndSaysSo(t *testing.T) {
	cfg := hermesbridge.Config{HermesHome: t.TempDir(), UIAddr: "127.0.0.1:7701"}
	run := func() string {
		var buf bytes.Buffer
		log.SetOutput(&buf)
		defer log.SetOutput(os.Stderr)
		installSkill(cfg)
		return buf.String()
	}
	if out := run(); !strings.Contains(out, "installed") {
		t.Fatalf("the first install is logged: %q", out)
	}
	if out := run(); out != "" {
		t.Fatalf("an untouched skill logs nothing, got %q", out)
	}
	path := deckui.Path(cfg.HermesHome)
	for _, edited := range [][]byte{
		append(append([]byte{}, deckui.Skill...), "\nSECRET-RULE added by the agent\n"...),
		bytes.Replace(append(append([]byte{}, deckui.Skill...), "\nSECRET-RULE two\n"...), []byte("version: "+deckui.Version(deckui.Skill)), []byte("version: 99.0.0"), 1),
	} {
		if err := os.WriteFile(path, edited, 0o644); err != nil {
			t.Fatal(err)
		}
		out := run()
		if strings.Count(out, "\n") != 1 || !strings.Contains(out, "replaced") || !strings.Contains(out, path) {
			t.Fatalf("want one line saying the skill was replaced: %q", out)
		}
		if strings.Contains(out, "SECRET-RULE") {
			t.Fatalf("the log quotes the edited file: %q", out)
		}
		if b, _ := os.ReadFile(path); !bytes.Equal(b, deckui.Skill) {
			t.Fatal("the edited skill was kept")
		}
	}
	baks, _ := filepath.Glob(path + ".bak-*")
	if len(baks) != 2 {
		t.Fatalf("each edit is kept as a backup: %v", baks)
	}
	for _, b := range baks {
		if fi, _ := os.Stat(b); fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: mode %v, want 0600", b, fi.Mode().Perm())
		}
	}
	real := t.TempDir()
	linked := hermesbridge.Config{HermesHome: t.TempDir(), UIAddr: "127.0.0.1:7701"}
	if err := os.Symlink(real, filepath.Join(linked.HermesHome, "skills")); err != nil {
		t.Fatal(err)
	}
	cfg = linked
	if out := run(); !strings.Contains(out, "is a link") {
		t.Fatalf("a linked skills folder is logged: %q", out)
	}
	if left, _ := os.ReadDir(real); len(left) != 0 {
		t.Fatalf("wrote through the linked folder: %v", left)
	}
}

// The bridge installs the skill written for the address it was told to listen on (BRIDGE_UI_ADDR), not the default.
func TestInstallSkillUsesTheConfiguredAddress(t *testing.T) {
	t.Setenv("BRIDGE_UI_ADDR", "127.0.0.1:17791")
	t.Setenv("HERMES_HOME", t.TempDir())
	cfg := hermesbridge.FromEnv()
	log.SetOutput(new(bytes.Buffer))
	defer log.SetOutput(os.Stderr)
	for key, want := range map[string]string{"": "http://127.0.0.1:17791", "profkey-0123456789abcd": "http://127.0.0.1:17791/h/profkey-0123456789abcd"} {
		cfg.UIKey = key
		installSkill(cfg)
		b, _ := os.ReadFile(deckui.Path(cfg.HermesHome))
		if s := string(b); !strings.Contains(s, "DECK="+want+"\n") || !strings.Contains(s, "curl -s "+want+"/guide/<page>") || strings.Contains(s, "7701") {
			t.Errorf("key %q: the installed skill is not written for %s", key, want)
		}
	}
	off := hermesbridge.Config{HermesHome: t.TempDir(), UIAddr: ""} // BRIDGE_UI_ADDR set to empty: no local address, so no skill that would call one
	installSkill(off)
	if _, err := os.Stat(deckui.Path(off.HermesHome)); err == nil {
		t.Error("a bridge with the local address off installed the skill")
	}
}

// The skill follows the local address: installed only when the address is open, written for the address really opened;
// when it cannot be opened, our copy is taken away and a copy that is not ours stays. Both bridge starts use this.
func TestSkillFollowsTheLocalAddress(t *testing.T) {
	log.SetOutput(new(bytes.Buffer))
	defer log.SetOutput(os.Stderr)
	home := t.TempDir()
	cfg := skillWithAddress(hermesbridge.Config{HermesHome: home, UIAddr: "127.0.0.1:0", UIKey: "profkey-0123456789abcd"})
	if _, err := os.Stat(deckui.Path(home)); err == nil {
		t.Fatal("installed before the address was open")
	}
	cfg.OnUIReady("127.0.0.1:17791")
	b, _ := os.ReadFile(deckui.Path(home))
	if !strings.Contains(string(b), "DECK=http://127.0.0.1:17791/h/profkey-0123456789abcd\n") || strings.Contains(string(b), "7701") {
		t.Fatalf("the skill is not written for the address that was opened:\n%.300s", b)
	}
	cfg.OnUIFailed(os.ErrPermission)
	if _, err := os.Stat(deckui.Path(home)); err == nil {
		t.Fatal("our copy stays, pointing at an address this process does not hold")
	}
	edited := []byte("someone's own skill")
	os.MkdirAll(filepath.Dir(deckui.Path(home)), 0o755)
	os.WriteFile(deckui.Path(home), edited, 0o644)
	cfg.OnUIFailed(os.ErrPermission)
	if b, _ := os.ReadFile(deckui.Path(home)); !bytes.Equal(b, edited) {
		t.Fatal("a copy that is not ours was touched")
	}
	off := skillWithAddress(hermesbridge.Config{HermesHome: home, UIAddr: ""})
	if off.OnUIReady != nil || off.OnUIFailed != nil {
		t.Fatal("with the address turned off the skill is neither installed nor removed")
	}
	for _, file := range []string{"hermes.go", "connect.go"} { // both places that start a bridge go through skillWithAddress
		src, _ := os.ReadFile(file)
		if !bytes.Contains(src, []byte("hermesbridge.New(skillWithAddress(cfg))")) || bytes.Contains(src, []byte("\tinstallSkill(cfg)\n")) {
			t.Errorf("%s starts a bridge without tying the skill to its address", file)
		}
	}
}

// A rollback runs inside the newer binary. Its skill would outlive it (the previous binary keeps a skill whose version
// is not below its own) and send the agent to routes the previous binary lacks, so the rollback takes our copy away.
// A copy that is not ours stays as it is.
func TestRollbackTakesOurSkillAway(t *testing.T) {
	ours, keyed, edited := t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := deckui.Install(ours); err != nil {
		t.Fatal(err)
	}
	if _, err := deckui.InstallAt(keyed, "127.0.0.1:7999", "KEY"); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(deckui.Path(edited)), 0o755)
	os.WriteFile(deckui.Path(edited), append(append([]byte{}, deckui.Skill...), "\nmine\n"...), 0o644)
	was := skillHomes
	skillHomes = func() []string { return []string{ours, keyed, edited, filepath.Join(t.TempDir(), "missing"), ""} }
	defer func() { skillHomes = was }()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	f := newRecoverFixture(t)
	writeUpdateState(f.data, &updateState{State: "restarting", From: "0.1.5", To: "0.2.0", FromSchema: store.SchemaVersion, PrevSha256: f.prevSha, At: time.Now().UnixMilli()})
	if act, err := recoverUpdate(f.data, f.db, f.exe); err != nil || !act.watch {
		t.Fatalf("first try: %+v %v", act, err)
	}
	for _, home := range []string{ours, keyed, edited} {
		if _, err := os.Stat(deckui.Path(home)); err != nil {
			t.Fatalf("the first try of a new version must not touch the skill: %v", err)
		}
	}
	if act, err := recoverUpdate(f.data, f.db, f.exe); err != nil || act.execOld != f.exe {
		t.Fatalf("rollback: %+v %v", act, err)
	}
	for _, home := range []string{ours, keyed} {
		if _, err := os.Stat(deckui.Path(home)); !os.IsNotExist(err) {
			t.Errorf("our skill is still at %s after the rollback: the previous binary would keep it", deckui.Path(home))
		}
	}
	if b, _ := os.ReadFile(deckui.Path(edited)); !bytes.HasSuffix(b, []byte("\nmine\n")) {
		t.Error("a copy that is not ours was removed by the rollback")
	}
	if n := strings.Count(buf.String(), "deck-ui skill removed"); n != 2 {
		t.Errorf("want one log line per removed skill, got %d: %q", n, buf.String())
	}
}

// Under go test the real Hermes folder is never listed.
func TestSkillHomesIsEmptyInTests(t *testing.T) {
	if homes := skillHomes(); len(homes) != 0 {
		t.Fatalf("a test reached real Hermes folders: %v", homes)
	}
}

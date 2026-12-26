package main

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	deckui "github.com/kyeotapp/kyeot/integrations/hermes/deck-ui"
	"github.com/kyeotapp/kyeot/internal/hermesbridge"
)

// A skill edited in place is replaced whatever version it claims, the edit is kept as a .bak, and one log line says so
// without quoting the file. An untouched one is silent.
func TestInstallSkillReplacesAnEditedCopyAndSaysSo(t *testing.T) {
	cfg := hermesbridge.Config{HermesHome: t.TempDir(), UIAddr: "127.0.0.1:0"}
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
	linked := hermesbridge.Config{HermesHome: t.TempDir(), UIAddr: "127.0.0.1:0"}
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

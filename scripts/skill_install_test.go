package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	deckui "github.com/kyeotapp/kyeot/integrations/hermes/deck-ui"
)

// The skill folder holds only SKILL.md: the netwatch example uploads a bundle kyeot's sensors own, and an older install's copy is removed.
func TestInstallHermesSkillLeavesNoExamples(t *testing.T) {
	home := t.TempDir()
	stale := filepath.Join(home, "skills", "productivity", "deck-ui", "examples", "netwatch")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "install-hermes-skill.sh")
	cmd.Env = append(os.Environ(), "HERMES_HOME="+home)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	dir := filepath.Join(home, "skills", "productivity", "deck-ui")
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatalf("missing SKILL.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "examples")); !os.IsNotExist(err) {
		t.Fatalf("examples still in the skill folder: %v", err)
	}
}

// Same rule as the adapter: a copy whose content differs is replaced after a backup, whatever version it claims; a linked copy is kept.
func TestInstallHermesSkillReplacesOtherContentAndKeepsLinks(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "skills", "productivity", "deck-ui")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "SKILL.md")
	run := func() string {
		cmd := exec.Command("sh", "install-hermes-skill.sh")
		cmd.Env = append(os.Environ(), "HERMES_HOME="+home)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return string(out)
	}
	cur := string(deckui.Skill)
	for i, other := range []string{
		cur + "\nmy own note\n",
		strings.Replace(cur, "version: "+deckui.Version(deckui.Skill), "version: 0.0.1", 1) + "\nclaims to be older\n",
		strings.Replace(cur, "version: "+deckui.Version(deckui.Skill), "version: 99.0.0", 1) + "\nclaims to be newer\n",
	} {
		if err := os.WriteFile(dest, []byte(other), 0o644); err != nil {
			t.Fatal(err)
		}
		run()
		if got, _ := os.ReadFile(dest); string(got) != cur {
			t.Fatalf("copy %d was not replaced", i)
		}
		if baks, _ := filepath.Glob(dest + ".bak-*"); len(baks) != i+1 {
			t.Fatalf("copy %d: want %d backups, got %v", i, i+1, baks)
		}
	}
	// Our own text under another version line is nobody's edit: replaced, and no fourth backup.
	os.WriteFile(dest, []byte(strings.Replace(cur, "version: "+deckui.Version(deckui.Skill), "version: 0.0.1", 1)), 0o644)
	run()
	if got, _ := os.ReadFile(dest); string(got) != cur {
		t.Fatal("our text under another version line was not replaced")
	}
	if baks, _ := filepath.Glob(dest + ".bak-*"); len(baks) != 3 {
		t.Fatalf("a release of ours was backed up: %v", baks)
	}
	src := filepath.Join(t.TempDir(), "SKILL.md")
	mine := cur + "\nmy own note\n"
	os.WriteFile(src, []byte(mine), 0o644)
	os.Remove(dest)
	if err := os.Symlink(src, dest); err != nil {
		t.Fatal(err)
	}
	run()
	if got, _ := os.ReadFile(src); string(got) != mine {
		t.Fatal("a linked copy was overwritten")
	}
}

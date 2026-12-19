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

// Same rule as the adapter: a hand-edited copy at the same version is kept, an older version is replaced after a backup.
func TestInstallHermesSkillKeepsHandEditsAndUpdatesOld(t *testing.T) {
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
	edited := cur + "\nmy own note\n"
	if err := os.WriteFile(dest, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	run()
	if got, _ := os.ReadFile(dest); string(got) != edited {
		t.Fatal("a hand-edited copy at the same version was overwritten")
	}
	old := strings.Replace(cur, "version: "+deckui.Version(deckui.Skill), "version: 0.0.1", 1)
	if err := os.WriteFile(dest, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	run()
	if got, _ := os.ReadFile(dest); string(got) != cur {
		t.Fatal("an older version was not replaced")
	}
	baks, _ := filepath.Glob(dest + ".bak-*")
	if len(baks) != 1 {
		t.Fatalf("want one backup of the old copy, got %v", baks)
	}
}

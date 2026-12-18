package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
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

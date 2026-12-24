package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A release cannot be built without notes, whatever else is ready.
func TestReleaseBuildNeedsNotes(t *testing.T) {
	const version = "999.0.0"
	cmd := exec.Command("sh", "release-build.sh", version)
	cmd.Env = append(os.Environ(), "KYEOT_RELEASE_UNSIGNED=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "no release notes") || strings.Contains(string(out), "build:") {
		t.Fatalf("err %v, output:\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join("..", "dist", version)); err == nil {
		t.Fatal("dist folder was made")
	}
}

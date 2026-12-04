package hermesbridge

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWaitLimitFollowsHermesConfig(t *testing.T) {
	home := t.TempDir()
	b := &Bridge{cfg: Config{HermesHome: home}}
	if got := b.waitLimit(false); got != 295*time.Second {
		t.Fatalf("default approval: %v", got)
	}
	if got := b.waitLimit(true); got != 3595*time.Second {
		t.Fatalf("default clarify: %v", got)
	}
	cfg := "approvals:\n  mode: manual\n  timeout: 60\nagent:\n  clarify_timeout: 120\n"
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := b.waitLimit(false); got != 55*time.Second {
		t.Fatalf("approvals.timeout 60: %v", got)
	}
	if got := b.waitLimit(true); got != 115*time.Second {
		t.Fatalf("agent.clarify_timeout 120: %v", got)
	}
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("approvals:\n  timeout: 8\nclarify:\n  timeout: 30\nagent:\n  clarify_timeout: 120\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := b.waitLimit(false); got != 4*time.Second {
		t.Fatalf("short limit closes at half: %v", got)
	}
	if got := b.waitLimit(true); got != 25*time.Second {
		t.Fatalf("clarify.timeout wins: %v", got)
	}
}

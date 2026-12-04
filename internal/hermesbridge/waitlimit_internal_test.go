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
	check := func(what string, clarify bool, wantClose, wantHermes time.Duration) {
		t.Helper()
		if c, h := b.waitLimits(clarify); c != wantClose || h != wantHermes {
			t.Fatalf("%s: close %v hermes %v, want %v %v", what, c, h, wantClose, wantHermes)
		}
	}
	write := func(cfg string) {
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check("default approval", false, 295*time.Second, 300*time.Second)
	check("default clarify", true, 3595*time.Second, 3600*time.Second)
	write("approvals:\n  mode: manual\n  timeout: 60 # one minute\nagent:\n  clarify_timeout: 120\n")
	check("approvals.timeout with a comment", false, 55*time.Second, 60*time.Second)
	check("agent.clarify_timeout", true, 115*time.Second, 120*time.Second)
	write("approvals:\n  timeout: 8\nclarify:\n  timeout: 30\nagent:\n  clarify_timeout: 120\n")
	check("short limit closes at half", false, 4*time.Second, 8*time.Second)
	check("clarify.timeout wins", true, 25*time.Second, 30*time.Second)
	write("approvals:\n  timeout: five minutes\nclarify:\n  timeout: 0\n")
	check("unreadable value uses the default", false, 295*time.Second, 300*time.Second) // Hermes: int() fails, 300
	check("zero clarify waits without limit", true, -1, -1)
	write("approvals:\n  timeout: 60\t# tab comment\nclarify:\n  timeout: \"90\" # quoted\n")
	check("tab comment", false, 55*time.Second, 60*time.Second)
	check("quoted value with a comment", true, 85*time.Second, 90*time.Second)
	write("approvals:\n  timeout: 0\nclarify:\n  timeout: soon\nagent:\n  clarify_timeout: 120\n")
	check("zero approval: Hermes gives up at once", false, time.Second, 0)
	check("unreadable clarify.timeout still wins, as in Hermes", true, 3595*time.Second, 3600*time.Second)
	for _, unset := range []string{"# unset", "null", "~", ""} {
		write("approvals:\n  timeout: " + unset + "\nclarify:\n  timeout: " + unset + "\nagent:\n  clarify_timeout: 120\n")
		check("clarify.timeout: "+unset+" falls back to agent.clarify_timeout", true, 115*time.Second, 120*time.Second)
		check("approvals.timeout: "+unset+" uses the default", false, 295*time.Second, 300*time.Second)
	}
	write("approvals:\n  timeout: 90.0\nclarify:\n  timeout: 30.9\n")
	check("float approvals.timeout is cut as int() does", false, 85*time.Second, 90*time.Second)
	check("float clarify.timeout is cut as int() does", true, 25*time.Second, 30*time.Second)
}

func TestModelLineWithOnlyACommentIsEmpty(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "config.yaml"), []byte("model: # set below\n  default: some-model\n"), 0o600)
	if got := profileModel(home); got != "some-model" {
		t.Fatalf("model %q", got)
	}
	os.WriteFile(filepath.Join(home, "config.yaml"), []byte("model: ~\n"), 0o600)
	if got := profileModel(home); got != "" {
		t.Fatalf("model %q", got)
	}
}

func TestYamlValueKeepsHashInsideQuotes(t *testing.T) {
	for in, want := range map[string]string{
		` "Team # 2" # note`: "Team # 2",
		` 'a#b'`:             "a#b",
		" 60\t# tab":         "60",
		" x#y # z":           "x#y",
		" # unset":           "",
		" null":              "",
		` "null"`:            "null",
	} {
		if got := yamlValue(in); got != want {
			t.Errorf("yamlValue(%q) = %q, want %q", in, got, want)
		}
	}
}

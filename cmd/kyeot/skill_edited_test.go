package main

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	deckui "github.com/kyeotapp/kyeot/integrations/hermes/deck-ui"
	"github.com/kyeotapp/kyeot/internal/hermesbridge"
)

// A skill edited under the same version is kept, and the log says so. An untouched one is silent.
func TestInstallSkillLogsAnEditedCopy(t *testing.T) {
	cfg := hermesbridge.Config{HermesHome: t.TempDir(), UIAddr: "127.0.0.1:0"}
	run := func() string {
		var buf bytes.Buffer
		log.SetOutput(&buf)
		defer log.SetOutput(os.Stderr)
		installSkill(cfg)
		return buf.String()
	}
	run()
	if out := run(); out != "" {
		t.Fatalf("an untouched skill logs nothing, got %q", out)
	}
	edited := append(append([]byte{}, deckui.Skill...), "\nadded rule\n"...)
	if err := os.WriteFile(deckui.Path(cfg.HermesHome), edited, 0o644); err != nil {
		t.Fatal(err)
	}
	if out := run(); !strings.Contains(out, "edited in place") {
		t.Fatalf("no line about the edited skill: %q", out)
	}
	if b, _ := os.ReadFile(deckui.Path(cfg.HermesHome)); !bytes.Equal(b, edited) {
		t.Fatal("the edited skill was replaced")
	}
}

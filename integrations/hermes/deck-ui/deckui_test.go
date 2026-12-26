package deckui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/guide"
)

func TestVersionMovesWithContent(t *testing.T) {
	v := Version(Skill)
	sum := sha256.Sum256(Body(Skill))
	got := hex.EncodeToString(sum[:])
	want, ok := BodyHashes[v]
	if !ok {
		t.Fatalf("version %s is not in BodyHashes. Add a line: %q: %q", v, v, got)
	}
	if want != got {
		t.Fatalf("SKILL.md content differs from version %s. Bump version and add the new version to BodyHashes (current hash %s)", v, got)
	}
	for old := range BodyHashes {
		if Compare(old, v) > 0 {
			t.Fatalf("SKILL.md version %s is lower than the already used version %s", v, old)
		}
	}
}

// SKILL.md is built from the preamble and the start page. A hand edit, or a page changed without `go generate`, fails here.
func TestSkillIsGenerated(t *testing.T) {
	want, err := Generated()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(Skill, want) {
		t.Fatal("integrations/hermes/deck-ui/SKILL.md differs from what the pages generate. Do not edit it by hand: change pages/preamble.md or internal/guide/pages/start.md, run `go generate ./integrations/hermes/deck-ui`, then add the new hash to BodyHashes")
	}
	if Version(Skill) != SkillVersion {
		t.Fatalf("version %q, want %q", Version(Skill), SkillVersion)
	}
	for _, want := range []string{"\nname: deck-ui\n", "DECK=http://" + defaultAddr, "curl -s http://" + defaultAddr + "/guide/<page>", "→ guide/new-screen"} {
		if !bytes.Contains(Skill, []byte(want)) {
			t.Errorf("SKILL.md lacks %q", want)
		}
	}
	if bytes.Contains(Skill, []byte("```call")) {
		t.Error("SKILL.md holds an unrendered call block")
	}
}

// Hermes puts only the first 57 characters of the description in its system prompt; they must say when to read the skill.
func TestDescriptionStartsWithWhenToRead(t *testing.T) {
	const head = "Kyeot (곁) app: tabs, screens, notes, routines. Start here"
	if n := len([]rune(head)); n != 57 {
		t.Fatalf("the head is %d characters, Hermes shows 57", n)
	}
	if !strings.HasPrefix(description, head) || !bytes.Contains(Skill, []byte("\ndescription: \""+head)) {
		t.Fatalf("the description must start with %q: %q", head, description)
	}
}

func TestVersionOnlyInFrontMatter(t *testing.T) {
	skill := []byte("---\nname: x\nversion: 1.0.0\n---\n\nversion: 9.9.9\n")
	if v := Version(skill); v != "1.0.0" {
		t.Fatalf("version %q", v)
	}
	if !bytes.Contains(Body(skill), []byte("version: 9.9.9")) || bytes.Contains(Body(skill), []byte("1.0.0")) {
		t.Fatalf("body %q", Body(skill))
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.1.0", "1.2.0", -1}, {"1.10.0", "1.9.0", 1}, {"1.2", "1.2.0", 0}, {"", "1.0.0", -1}, {"2.0.0", "1.9.9", 1},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func withVersion(v string) []byte {
	return versionLine.ReplaceAll(Skill, []byte("version: "+v))
}

// Hermes asks approval for inline scripts, which pulls a hidden (quiet) task into the chat list.
// The warning lives in the preamble (pages/preamble.md), which is in every installed SKILL.md; no page a bridge serves may show such a call.
func TestDeckCallsNeedNoApproval(t *testing.T) {
	for _, s := range []string{"No inline scripts", "python3 - <<'EOF'", "python3 -c", "node -e", "asks the user to approve"} {
		if !strings.Contains(Preamble(), s) || !bytes.Contains(Skill, []byte(s)) {
			t.Errorf("the preamble does not warn about inline scripts: missing %q", s)
		}
	}
	base := "http://" + defaultAddr
	for _, name := range append(guide.Pages(), OwnPages()...) {
		page, err := Page(name, base)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, b := range guide.Blocks(page) {
			for _, line := range strings.Split(b.Body, "\n") {
				calls := strings.Contains(line, "$DECK") || strings.Contains(line, defaultAddr)
				if calls && (strings.Contains(line, "<<") || strings.Contains(line, "python3 -c") || strings.Contains(line, "node -e")) {
					t.Errorf("%s: an example calls the deck from an inline script: %s", name, line)
				}
			}
		}
	}
}

func backups(t *testing.T, home string) []string {
	t.Helper()
	m, _ := filepath.Glob(Path(home) + ".bak-*")
	return m
}

func TestInstall(t *testing.T) {
	t.Run("no Hermes", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), ".hermes")
		if got, err := Install(home); err != nil || got != Skipped {
			t.Fatalf("got %q %v", got, err)
		}
		if _, err := os.Stat(home); err == nil {
			t.Fatal("created a Hermes folder")
		}
		if got, _ := Install(""); got != Skipped {
			t.Fatalf("empty path %q", got)
		}
	})
	t.Run("no skill", func(t *testing.T) {
		home := t.TempDir()
		if got, err := Install(home); err != nil || got != Installed {
			t.Fatalf("got %q %v", got, err)
		}
		if b, _ := os.ReadFile(Path(home)); !bytes.Equal(b, Skill) {
			t.Fatal("content differs")
		}
		if got, _ := Install(home); got != Current {
			t.Fatalf("on reinstall %q", got)
		}
		if len(backups(t, home)) != 0 {
			t.Fatal("left a backup though content was the same")
		}
	})
	// The copy is judged by content. An older version, the same version with a line added, and a copy that claims a
	// newer version are all replaced: the agent can edit the file and its version line.
	t.Run("other content is replaced whatever its version", func(t *testing.T) {
		for _, v := range []string{"1.1.0", Version(Skill), "99.0.0"} {
			home := t.TempDir()
			theirs := append(withVersion(v), "\nline added by the agent\n"...)
			os.MkdirAll(filepath.Dir(Path(home)), 0o755)
			os.WriteFile(Path(home), theirs, 0o644)
			other := filepath.Join(filepath.Dir(Path(home)), "references", "reading-picks.md")
			os.MkdirAll(filepath.Dir(other), 0o755)
			os.WriteFile(other, []byte("the agent's own file"), 0o644)
			if got, err := Install(home); err != nil || got != Updated {
				t.Fatalf("%s: got %q %v", v, got, err)
			}
			if b, _ := os.ReadFile(Path(home)); !bytes.Equal(b, Skill) {
				t.Fatalf("%s: was not replaced by ours", v)
			}
			bk := backups(t, home)
			if len(bk) != 1 {
				t.Fatalf("%s: backup %v", v, bk)
			}
			if b, _ := os.ReadFile(bk[0]); !bytes.Equal(b, theirs) {
				t.Fatalf("%s: backup is not the replaced content", v)
			}
			if fi, _ := os.Stat(bk[0]); fi.Mode().Perm() != 0o600 {
				t.Fatalf("%s: backup mode %v, want 0600", v, fi.Mode().Perm())
			}
			if !strings.HasPrefix(filepath.Base(bk[0]), "SKILL.md.bak-") {
				t.Fatal("backup name is SKILL.md — Hermes would read it as a skill")
			}
			if b, _ := os.ReadFile(other); string(b) != "the agent's own file" {
				t.Fatalf("%s: touched another file in the skill folder", v)
			}
			if got, _ := Install(home); got != Current || len(backups(t, home)) != 1 {
				t.Fatalf("%s: a second start writes nothing: %q %v", v, got, backups(t, home))
			}
		}
	})
	t.Run("backups: same as the newest is not kept twice, only three stay", func(t *testing.T) {
		home := t.TempDir()
		clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		now = func() time.Time { clock = clock.Add(time.Minute); return clock }
		defer func() { now = time.Now }()
		os.MkdirAll(filepath.Dir(Path(home)), 0o755)
		edit := func(text string) {
			t.Helper()
			os.WriteFile(Path(home), []byte(text), 0o644)
			if got, err := Install(home); err != nil || got != Updated {
				t.Fatalf("%q: got %q %v", text, got, err)
			}
		}
		edit("edit 1")
		edit("edit 1") // the agent writes the same thing again after every start
		if bk := backups(t, home); len(bk) != 1 {
			t.Fatalf("the same content was backed up twice: %v", bk)
		}
		for _, text := range []string{"edit 2", "edit 3", "edit 4", "edit 5"} {
			edit(text)
		}
		bk := backups(t, home)
		if len(bk) != backupsKept {
			t.Fatalf("want %d backups, got %v", backupsKept, bk)
		}
		for i, want := range []string{"edit 1", "edit 4", "edit 5"} { // the first copy that differed, and the newest two
			if b, _ := os.ReadFile(bk[i]); string(b) != want {
				t.Fatalf("backup %d is %q, want %q", i, b, want)
			}
		}
	})
	t.Run("linked copy", func(t *testing.T) {
		home := t.TempDir()
		src := filepath.Join(t.TempDir(), "SKILL.md")
		os.WriteFile(src, withVersion("1.0.0"), 0o644)
		os.MkdirAll(filepath.Dir(Path(home)), 0o755)
		os.Symlink(src, Path(home))
		if got, err := Install(home); err != nil || got != Kept {
			t.Fatalf("got %q %v", got, err)
		}
		if fi, _ := os.Lstat(Path(home)); fi.Mode()&os.ModeSymlink == 0 {
			t.Fatal("broke the link")
		}
		if b, _ := os.ReadFile(src); !bytes.Equal(b, withVersion("1.0.0")) {
			t.Fatal("wrote through the link")
		}
	})
	// A linked folder (a dotfiles checkout) is someone else's tree: nothing is created or replaced in it.
	t.Run("linked folder", func(t *testing.T) {
		for _, linked := range []string{"skills", "skills/productivity", "skills/productivity/deck-ui"} {
			home, real := t.TempDir(), t.TempDir()
			os.MkdirAll(filepath.Dir(filepath.Join(home, linked)), 0o755)
			if err := os.Symlink(real, filepath.Join(home, linked)); err != nil {
				t.Fatal(err)
			}
			if got, err := Install(home); err != nil || got != LinkedDir {
				t.Fatalf("%s: got %q %v", linked, got, err)
			}
			if left, _ := os.ReadDir(real); len(left) != 0 {
				t.Fatalf("%s: wrote into the link target: %v", linked, left)
			}
			os.MkdirAll(filepath.Dir(Path(home)), 0o755)
			os.WriteFile(Path(home), []byte("their copy"), 0o644)
			if got, err := Install(home); err != nil || got != LinkedDir {
				t.Fatalf("%s with a copy: got %q %v", linked, got, err)
			}
			if b, _ := os.ReadFile(Path(home)); string(b) != "their copy" {
				t.Fatalf("%s: replaced a copy behind a linked folder", linked)
			}
		}
	})
}

package deckui

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"
)

// The file release 1.2.53 installed, as it is in the history of this repository.
//
//go:embed testdata/SKILL-1.2.53.md
var skill1253 []byte

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// An untouched older release of ours is replaced without a backup, also the copy a profile got (address with a key),
// so an older and a newer binary taking turns leave nothing behind. One line added by anyone makes it a copy to keep.
func TestOurOlderReleaseIsReplacedWithoutBackup(t *testing.T) {
	if len(BodyHashes) < 50 {
		t.Fatalf("only %d released hashes: the list of past releases must not shrink", len(BodyHashes))
	}
	for v, h := range BodyHashes {
		if !sha256Hex.MatchString(h) {
			t.Errorf("BodyHashes[%s] is not a sha256", v)
		}
	}
	keyed := bytes.ReplaceAll(skill1253, []byte(defaultAddr), []byte(defaultAddr+"/h/OLDKEY")) // what 1.2.53 wrote for a profile
	for name, old := range map[string][]byte{"default": skill1253, "profile": keyed} {
		home := t.TempDir()
		os.MkdirAll(filepath.Dir(Path(home)), 0o755)
		os.WriteFile(Path(home), old, 0o644)
		if got, err := Install(home); err != nil || got != Updated {
			t.Fatalf("%s: got %q %v", name, got, err)
		}
		if b, _ := os.ReadFile(Path(home)); !bytes.Equal(b, Skill) {
			t.Fatalf("%s: the older release was not replaced", name)
		}
		if bk := backups(t, home); len(bk) != 0 {
			t.Errorf("%s: an untouched release of ours was backed up: %v", name, bk)
		}
	}
	home := t.TempDir()
	os.MkdirAll(filepath.Dir(Path(home)), 0o755)
	edited := append(append([]byte{}, skill1253...), "\na line of the user's\n"...)
	os.WriteFile(Path(home), edited, 0o644)
	if got, err := Install(home); err != nil || got != Updated {
		t.Fatalf("edited: got %q %v", got, err)
	}
	if bk := backups(t, home); len(bk) != 1 {
		t.Fatalf("an edited older release must be kept as a backup: %v", bk)
	} else if b, _ := os.ReadFile(bk[0]); !bytes.Equal(b, edited) {
		t.Fatal("the backup is not the edited copy")
	}
}

// Copies that take turns are each backed up once: the same content is looked for in every backup, not only the newest,
// so X Y X Y does not fill the three places and push a person's copy out.
func TestTakingTurnsDoesNotFillTheBackups(t *testing.T) {
	home := t.TempDir()
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	now = func() time.Time { clock = clock.Add(time.Minute); return clock }
	defer func() { now = time.Now }()
	os.MkdirAll(filepath.Dir(Path(home)), 0o755)
	var first []string
	for i, text := range []string{"the user's", "X", "Y", "X", "Y", "X", "Y"} {
		os.WriteFile(Path(home), []byte(text), 0o644)
		if got, err := Install(home); err != nil || got != Updated {
			t.Fatalf("%q: got %q %v", text, got, err)
		}
		if i == 2 {
			first = backupFiles(Path(home))
		}
	}
	names := backupFiles(Path(home))
	var kept []string
	for _, n := range names {
		b, _ := os.ReadFile(n)
		kept = append(kept, string(b))
	}
	if !slices.Equal(kept, []string{"the user's", "X", "Y"}) {
		t.Fatalf("want each copy once, got %v", kept)
	}
	if !slices.Equal(names, first) { // the names carry the time: a copy seen before is not written again
		t.Fatalf("a copy already backed up was written again: %v, at first %v", names, first)
	}
}

// Backups made within one second all stay, from Install and from Remove: a rename would silently replace a backup
// that already has the name.
func TestBackupsInTheSameSecondAllStay(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	now = func() time.Time { return at }
	defer func() { now = time.Now }()
	home := t.TempDir()
	dest := Path(home)
	os.MkdirAll(filepath.Dir(dest), 0o755)
	want := []string{"copy 0", "copy 1", "copy 2"}
	for i, text := range want {
		os.WriteFile(dest, []byte(text), 0o644)
		if i < 2 {
			if res, err := Install(home); err != nil || res != Updated {
				t.Fatalf("%s: %s %v", text, res, err)
			}
			continue
		}
		if res, err := Remove(home); err != nil || res != MovedOld {
			t.Fatalf("%s: %s %v", text, res, err)
		}
	}
	for round := range 2 { // twice more through Remove alone, the path that used to add one x and stop
		text := "removed " + string(rune('a'+round))
		want = append(want, text)
		os.WriteFile(dest, []byte(text), 0o644)
		if res, err := Remove(home); err != nil || res != MovedOld {
			t.Fatalf("%s: %s %v", text, res, err)
		}
	}
	var kept []string
	for _, n := range backupFiles(dest) {
		b, _ := os.ReadFile(n)
		kept = append(kept, string(b))
	}
	if !slices.Equal(kept, want) {
		t.Fatalf("backups of one second, oldest first: got %v, want %v", kept, want)
	}
}

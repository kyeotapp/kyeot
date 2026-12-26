package deckui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestForPutsKeyInEveryAddress(t *testing.T) {
	got := string(For("abcDEF_123-x"))
	if strings.Count(string(Skill), "127.0.0.1:7701") == 0 {
		t.Fatal("skill has no on-Mac address")
	}
	if strings.Count(got, "127.0.0.1:7701") != strings.Count(got, "127.0.0.1:7701/h/abcDEF_123-x") {
		t.Fatal("address without key remains")
	}
	if !bytes.Equal(For(""), Skill) || !bytes.Equal(unkeyed([]byte(got)), Skill) {
		t.Fatal("skill without key must equal the original")
	}
}

func TestInstallKeyReplacesOurCopyWithOldKey(t *testing.T) {
	home := t.TempDir()
	if res, err := InstallKey(home, "oldkey"); err != nil || res != Installed {
		t.Fatalf("%s %v", res, err)
	}
	if res, _ := InstallKey(home, "oldkey"); res != Current {
		t.Fatalf("same key %s", res)
	}
	if res, err := InstallKey(home, "newkey"); err != nil || res != Updated {
		t.Fatalf("our copy differing only by key must be replaced: %s %v", res, err)
	}
	got, _ := os.ReadFile(Path(home))
	if !bytes.Contains(got, []byte("7701/h/newkey")) || bytes.Contains(got, []byte("oldkey")) {
		t.Fatal("was not changed to the new key")
	}
	if bk, _ := filepath.Glob(Path(home) + ".bak-*"); len(bk) != 0 {
		t.Fatalf("our own copy with another key needs no backup: %v", bk)
	}
	edited := append(append([]byte{}, got...), "\nedited line\n"...)
	os.WriteFile(Path(home), edited, 0o644)
	if res, _ := InstallKey(home, "newkey"); res != Updated {
		t.Fatalf("an edited copy is replaced, whatever its version: %s", res)
	}
	if now, _ := os.ReadFile(Path(home)); !bytes.Equal(now, got) {
		t.Fatal("the edited copy was not replaced by the profile's skill")
	}
	if bk, _ := filepath.Glob(Path(home) + ".bak-*"); len(bk) != 1 {
		t.Fatalf("want one backup of the edited copy: %v", bk)
	}
}

func TestRemove(t *testing.T) {
	old := []byte(strings.Replace(string(Skill), "version: "+Version(Skill), "version: 0.0.1", 1))
	newer := []byte(strings.Replace(string(Skill), "version: "+Version(Skill), "version: 99.0.0", 1))
	edited := append(append([]byte{}, Skill...), "\nedited line\n"...)
	cases := []struct {
		name    string
		content []byte
		link    bool
		want    string
		gone    bool
	}{
		{"current version", Skill, false, Removed, true},
		{"profile key", For("k1"), false, Removed, true},
		{"old version", old, false, MovedOld, true},
		{"hand-edited same version", edited, false, MovedOld, true},
		{"claims a newer version", newer, false, MovedOld, true},
		{"link", Skill, true, Kept, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			dest := Path(home)
			os.MkdirAll(filepath.Dir(dest), 0o755)
			bak := dest + ".bak-20250101-000000"
			os.WriteFile(bak, []byte("old backup"), 0o644)
			if c.link {
				src := filepath.Join(home, "src.md")
				os.WriteFile(src, c.content, 0o644)
				os.Symlink(src, dest)
			} else {
				os.WriteFile(dest, c.content, 0o644)
			}
			res, err := Remove(home)
			if err != nil || res != c.want {
				t.Fatalf("%s %v, want %s", res, err, c.want)
			}
			_, err = os.Lstat(dest)
			if gone := os.IsNotExist(err); gone != c.gone {
				t.Fatalf("removed? %v, want %v", gone, c.gone)
			}
			if b, _ := os.ReadFile(bak); string(b) != "old backup" {
				t.Fatal("touched .bak")
			}
			if c.want == MovedOld {
				m, _ := filepath.Glob(dest + ".bak-*")
				if len(m) != 2 {
					t.Fatalf("the copy was not moved to .bak: %v", m)
				}
				moved := m[1]
				if b, _ := os.ReadFile(moved); !bytes.Equal(b, c.content) {
					t.Fatalf("%s does not hold the copy as it was", moved)
				}
				if fi, _ := os.Stat(moved); fi.Mode().Perm() != 0o600 {
					t.Fatalf("%s: mode %v, want 0600", moved, fi.Mode().Perm())
				}
			}
		})
	}
	if res, err := Remove(t.TempDir()); err != nil || res != Skipped {
		t.Fatalf("Skipped expected when absent: %s %v", res, err)
	}
}

func TestRemoveKeepsSkillBehindLinkedFolder(t *testing.T) {
	home, real := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(home, "skills"), 0o755)
	os.Symlink(real, filepath.Join(home, "skills", "productivity"))
	if res, err := Install(home); err != nil || res != LinkedDir {
		t.Fatalf("install through a linked folder: %s %v", res, err)
	}
	os.MkdirAll(filepath.Join(real, "deck-ui"), 0o755)
	if err := os.WriteFile(filepath.Join(real, "deck-ui", "SKILL.md"), Skill, 0o644); err != nil { // as an older kyeot left it
		t.Fatal(err)
	}
	if res, err := Remove(home); err != nil || res != Kept {
		t.Fatalf("skill under linked folder: %s %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(real, "deck-ui", "SKILL.md")); err != nil {
		t.Fatal("deleted the skill on the link target side")
	}
}

// The installed skill names the address its bridge really listens on, everywhere it names one: the DECK= line and the
// start page's commands. The checked-in file keeps the default.
func TestSkillCarriesTheBridgesOwnAddress(t *testing.T) {
	if !bytes.Contains(Skill, []byte("DECK=http://"+defaultAddr+"\n")) {
		t.Fatal("the checked-in skill has no DECK= line for the default address")
	}
	for _, c := range []struct{ addr, key, want string }{
		{"127.0.0.1:17791", "", "127.0.0.1:17791"},
		{"127.0.0.1:17791", "k1", "127.0.0.1:17791/h/k1"},
		{"[::1]:17791", "", "[::1]:17791"},
		{"", "k1", defaultAddr + "/h/k1"},
		{"", "", defaultAddr},
	} {
		skill, err := At(c.addr, c.key)
		if err != nil {
			t.Fatalf("At(%q, %q): %v", c.addr, c.key, err)
		}
		got := string(skill)
		if !strings.Contains(got, "DECK=http://"+c.want+"\n") || !strings.Contains(got, "curl -s http://"+c.want+"/guide/<page>") {
			t.Errorf("At(%q, %q): the DECK= line or the start page does not use %s", c.addr, c.key, c.want)
		}
		if n, own := strings.Count(got, "http://"), strings.Count(got, "http://"+c.want); n != own || (!strings.Contains(c.want, "7701") && strings.Contains(got, "7701")) {
			t.Errorf("At(%q, %q): %d of %d addresses are not the bridge's own", c.addr, c.key, n-own, n)
		}
		if !bytes.Equal(unkeyed([]byte(got)), Skill) {
			t.Errorf("At(%q, %q) is not recognized as our copy", c.addr, c.key)
		}
	}
	home := t.TempDir()
	if res, err := InstallAt(home, "127.0.0.1:17791", "k1"); err != nil || res != Installed {
		t.Fatalf("%s %v", res, err)
	}
	if b, _ := os.ReadFile(Path(home)); !bytes.Equal(b, mustAt(t, "127.0.0.1:17791", "k1")) {
		t.Fatal("the installed copy is not written for the address")
	}
	if res, _ := InstallAt(home, "127.0.0.1:17791", "k1"); res != Current {
		t.Fatalf("same address again: %s", res)
	}
	if res, _ := InstallAt(home, "127.0.0.1:17792", "k1"); res != Updated {
		t.Fatalf("the address moved: %s", res)
	}
	if baks, _ := filepath.Glob(Path(home) + ".bak-*"); len(baks) != 0 {
		t.Fatalf("our own copy at another address needs no backup: %v", baks)
	}
	if res, err := Remove(home); err != nil || res != Removed {
		t.Fatalf("our copy at another address is ours to remove: %s %v", res, err)
	}
}

func mustAt(t *testing.T, addr, key string) []byte {
	t.Helper()
	skill, err := At(addr, key)
	if err != nil {
		t.Fatal(err)
	}
	return skill
}

// An address that is not a loopback IP with a fixed port is refused, never quietly written as the default.
func TestSkillRefusesAnAddressThatIsNotLoopback(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "localhost:8800", "example.com:80", "10.0.0.5:7701", "127.0.0.1:80/x y", "127.0.0.1", ":7701", "127.0.0.1:65536", "[::1]:99999", "[0:0:0:0:0:0:0:1]:7701"} { // public-ok
		if skill, err := At(addr, ""); err == nil {
			t.Errorf("At(%q) made a skill (%d bytes), want an error", addr, len(skill))
		}
		home := t.TempDir()
		if res, err := InstallAt(home, addr, ""); err == nil {
			t.Errorf("InstallAt(%q): %s, want an error", addr, res)
		}
		if _, err := os.Stat(Path(home)); err == nil {
			t.Errorf("InstallAt(%q) wrote a skill", addr)
		}
	}
}

// RemoveOurs is for a bridge that could not open its address: our copy goes, whatever address or key it carries, and
// a copy that is not ours, a link and a missing file stay untouched.
func TestRemoveOursLeavesWhatIsNotOurs(t *testing.T) {
	home := t.TempDir()
	if _, err := InstallAt(home, "127.0.0.1:17791", "k1"); err != nil {
		t.Fatal(err)
	}
	if res, err := RemoveOurs(home); err != nil || res != Removed {
		t.Fatalf("our copy: %s %v", res, err)
	}
	if _, err := os.Stat(Path(home)); err == nil {
		t.Fatal("our copy is still there")
	}
	if res, _ := RemoveOurs(home); res != Skipped {
		t.Fatalf("nothing there: %s", res)
	}
	os.MkdirAll(filepath.Dir(Path(home)), 0o755)
	edited := append(append([]byte{}, Skill...), "\nmine\n"...)
	os.WriteFile(Path(home), edited, 0o644)
	if res, _ := RemoveOurs(home); res != Kept {
		t.Fatalf("an edited copy: %s", res)
	}
	if b, _ := os.ReadFile(Path(home)); !bytes.Equal(b, edited) {
		t.Fatal("an edited copy was touched")
	}
	if m, _ := filepath.Glob(Path(home) + ".bak-*"); len(m) != 0 {
		t.Fatalf("made a backup: %v", m)
	}
}

// The first copy that differed is never rotated away; a backup is not written through a link; a skill path that is not
// a regular file is left alone; the installed file is readable by its owner only.
func TestBackupsKeepTheFirstAndNeverFollowLinks(t *testing.T) {
	home := t.TempDir()
	dest := Path(home)
	os.MkdirAll(filepath.Dir(dest), 0o755)
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	now = func() time.Time { return at }
	defer func() { now = time.Now }()
	for i := range 6 {
		at = at.Add(time.Minute)
		os.WriteFile(dest, fmt.Appendf(nil, "copy %d", i), 0o644)
		if res, err := Install(home); err != nil || res != Updated {
			t.Fatalf("copy %d: %s %v", i, res, err)
		}
	}
	names := backupFiles(dest)
	var kept []string
	for _, n := range names {
		b, _ := os.ReadFile(n)
		kept = append(kept, string(b))
	}
	if !slices.Equal(kept, []string{"copy 0", "copy 4", "copy 5"}) {
		t.Fatalf("want the first copy and the newest two, got %v", kept)
	}
	if fi, _ := os.Stat(dest); fi.Mode().Perm() != 0o600 {
		t.Fatalf("the installed skill is %v, want 0600", fi.Mode().Perm())
	}

	at = at.Add(time.Minute)
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("precious"), 0o644)
	if err := os.Symlink(victim, dest+".bak-"+at.Format("20060102-150405")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dest, []byte("copy 6"), 0o644)
	Install(home)
	if b, _ := os.ReadFile(victim); string(b) != "precious" {
		t.Fatalf("the backup was written through a link: %q", b)
	}

	odd := t.TempDir()
	if err := os.MkdirAll(Path(odd), 0o755); err != nil { // a folder where the file belongs
		t.Fatal(err)
	}
	if res, err := Install(odd); err != nil || res != Irregular {
		t.Fatalf("a skill path that is not a regular file: %s %v", res, err)
	}
	if fi, _ := os.Stat(Path(odd)); !fi.IsDir() {
		t.Fatal("the folder was replaced")
	}
}

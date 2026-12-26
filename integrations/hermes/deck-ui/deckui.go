// Package deckui embeds the Hermes screen skill (SKILL.md) in the binary and installs it into the Hermes folder.
// It also holds what a Hermes bridge adds to the agent pages of internal/guide: its own pages and the curl form of calls.
package deckui

//go:generate go run ./gen

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed SKILL.md
var Skill []byte

var versionLine = regexp.MustCompile(`(?m)^version:\s*(\S+)\s*$`)

// frontMatter is the end offset of the first --- block, or 0 if absent.
func frontMatter(skill []byte) int {
	if !bytes.HasPrefix(skill, []byte("---\n")) {
		return 0
	}
	end := bytes.Index(skill[4:], []byte("\n---"))
	if end < 0 {
		return 0
	}
	return 4 + end
}

// Version is the version value in the SKILL.md front matter, or "" if absent.
func Version(skill []byte) string {
	m := versionLine.FindSubmatch(skill[:frontMatter(skill)])
	if m == nil {
		return ""
	}
	return string(m[1])
}

// Body is the content without the front matter's version line; used to check that version and content move together.
func Body(skill []byte) []byte {
	n := frontMatter(skill)
	return append(versionLine.ReplaceAll(skill[:n:n], nil), skill[n:]...)
}

// Install results
const (
	Skipped   = "skipped"    // no Hermes folder
	Installed = "installed"  // not present, installed
	Updated   = "updated"    // content differed and was replaced; the old copy is kept as .bak-<time> unless it was ours
	Current   = "current"    // same content
	Kept      = "kept"       // the file is a link to a copy someone maintains, left alone
	LinkedDir = "linked-dir" // the skills folder or the deck-ui folder is a link, nothing written
)

// Path is the skill file location under hermesHome.
func Path(hermesHome string) string {
	return filepath.Join(hermesHome, "skills", "productivity", "deck-ui", "SKILL.md")
}

// defaultAddr is the on-Mac address the skill body calls; non-default profiles get /h/<key> appended.
const defaultAddr = "127.0.0.1:7701"

var profileAddr = regexp.MustCompile(`127\.0\.0\.1:7701/h/[A-Za-z0-9_-]+`)

// For is the skill for a profile that takes a key; an empty key returns Skill unchanged.
func For(key string) []byte {
	if key == "" {
		return Skill
	}
	return bytes.ReplaceAll(Skill, []byte(defaultAddr), []byte(defaultAddr+"/h/"+key))
}

// unkeyed is the body with the profile key removed; used to recognize our copy that differs only by key.
func unkeyed(skill []byte) []byte {
	return profileAddr.ReplaceAll(skill, []byte(defaultAddr))
}

// Install installs the skill into hermesHome, or replaces a copy whose content is not ours.
func Install(hermesHome string) (string, error) {
	return InstallKey(hermesHome, "")
}

// InstallKey is like Install but installs the skill with the profile key.
// The installed copy is judged by content, never by its version line: the agent that reads the file can also write to it,
// and one line raising the version would otherwise keep an edited copy forever. A copy that differs is kept as
// .bak-<time> and replaced. The one way to keep a hand-made copy is a link: a linked file or folder is never written.
// Other files in the folder are not touched.
func InstallKey(hermesHome, key string) (string, error) {
	skill := For(key)
	if hermesHome == "" {
		return Skipped, nil
	}
	if fi, err := os.Stat(hermesHome); err != nil || !fi.IsDir() {
		return Skipped, nil
	}
	dest := Path(hermesHome)
	if behindLink(hermesHome) {
		return LinkedDir, nil
	}
	if fi, err := os.Lstat(dest); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return Kept, nil // dev copy linked to the source
	}
	old, err := os.ReadFile(dest)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		return Installed, write(dest, skill)
	case err != nil:
		return "", err
	case bytes.Equal(old, skill):
		return Current, nil
	case bytes.Equal(unkeyed(old), Skill):
		return Updated, write(dest, skill) // ours with another key: nothing of anyone's to keep
	}
	if err := backup(dest, old); err != nil {
		return "", err
	}
	return Updated, write(dest, skill)
}

// behindLink reports a link on the way from hermesHome to the skill file's folder (skills, productivity or deck-ui):
// writing there would change files that live somewhere else, such as a dotfiles checkout.
func behindLink(hermesHome string) bool {
	dir := hermesHome
	for _, part := range []string{"skills", "productivity", "deck-ui"} {
		dir = filepath.Join(dir, part)
		if fi, err := os.Lstat(dir); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

// backupsKept is how many .bak-* copies of the skill file stay.
const backupsKept = 3

var now = time.Now

// backup keeps old beside dest as .bak-<time>, readable by the user only: an edited copy may quote anything.
// The same content as the newest backup is not written again, and only the newest backupsKept stay.
func backup(dest string, old []byte) error {
	names, _ := filepath.Glob(dest + ".bak-*") // sorted by name, which is by time
	if n := len(names); n > 0 {
		if last, err := os.ReadFile(names[n-1]); err == nil && bytes.Equal(last, old) {
			return nil
		}
	}
	name := dest + ".bak-" + now().Format("20060102-150405")
	if len(names) > 0 && name <= names[len(names)-1] {
		name = names[len(names)-1] + "x" // a second backup in the same second still sorts last
	}
	if err := os.WriteFile(name, old, 0o600); err != nil {
		return fmt.Errorf("백업 %s: %w", name, err)
	}
	names = append(names, name)
	for _, extra := range names[:max(0, len(names)-backupsKept)] {
		os.Remove(extra)
	}
	return nil
}

// Remove results
const (
	Removed  = "removed"   // unchanged from our install, removed
	MovedOld = "moved-old" // old version, moved to .bak-<time>
)

// Remove deletes the skill we installed. The current version (including key-only differences) is deleted; an old version is moved to .bak.
// Symlinks, hand-edited same versions, and newer versions are Kept. Absent is Skipped. .bak files are left alone.
func Remove(hermesHome string) (string, error) {
	if hermesHome == "" {
		return Skipped, nil
	}
	dest := Path(hermesHome)
	fi, err := os.Lstat(dest)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Skipped, nil
	case err != nil:
		return "", err
	case fi.Mode()&fs.ModeSymlink != 0 || !fi.Mode().IsRegular():
		return Kept, nil
	}
	home, herr := filepath.EvalSymlinks(hermesHome)
	if real, err := filepath.EvalSymlinks(filepath.Dir(dest)); err != nil || herr != nil || real != filepath.Dir(Path(home)) {
		return Kept, nil // if the folder is a link (dotfiles etc.), don't delete the source side
	}
	old, err := os.ReadFile(dest)
	if err != nil {
		return "", err
	}
	switch {
	case bytes.Equal(unkeyed(old), Skill):
		if err := os.Remove(dest); err != nil {
			return "", err
		}
		os.Remove(filepath.Dir(dest)) // only removed when empty
		return Removed, nil
	case Version(old) != "" && Compare(Version(old), Version(Skill)) < 0:
		bak := dest + ".bak-" + now().Format("20060102-150405")
		if err := os.Rename(dest, bak); err != nil {
			return "", err
		}
		os.Chmod(bak, 0o600)
		return MovedOld, nil
	}
	return Kept, nil
}

func write(dest string, skill []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".SKILL.md.*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(skill); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// Compare compares "1.2.0"-style versions; unreadable fields count as 0.
func Compare(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		x, y := part(as, i), part(bs, i)
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func part(s []string, i int) int {
	if i >= len(s) {
		return 0
	}
	n, _ := strconv.Atoi(s[i])
	return n
}

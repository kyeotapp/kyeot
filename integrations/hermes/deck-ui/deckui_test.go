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

// sha256 of SKILL.md per version, without the version line. When the content changes, bump version and add a line here.
var bodyHashes = map[string]string{
	"1.2.0":  "4bb4b21e4b9577ecc7ed5cff7a69327fc95936c79c9175b60def947c8fcd63b8",
	"1.2.1":  "1f79ecfdfb2b682ed1ac7e487bbb1127d6d8386e78a5fb237c200ee5aae3180a",
	"1.2.2":  "9e2d841ca1128e92827ca276e14dccd9eece9d0d602efe9cae1ad5a0c9b66623",
	"1.2.3":  "b1c9382f3d94ed61784c257eae5a273cc87bc7a80f8071cdcb4c6c4fd55eb282",
	"1.2.4":  "241ebe35e9db6d42a88a70457b7d64b4c6e1d0dc5ed530fd9cfdab0bffa3241e",
	"1.2.5":  "a21db6fdf5f535b4aa6cc12b0eb3c1797c0bebed9d01ad90887437ba78425237",
	"1.2.6":  "5e70953041e5ee4c08c6df92867bd19210820990739e4171268ef4fa7dc5833e",
	"1.2.7":  "bb5b21be573b2f4fb908d93edee76f44b93ae9669d50b766cab80a6f4e3a7d08",
	"1.2.8":  "1d81b174cffbe36c0f49362e4fd58c69d99fd361c8dc4973098c7b654261f4f2",
	"1.2.9":  "4bd6efaac97054a8475c8fa1c61f29509230b346736cde3d728d293d112d2a56",
	"1.2.10": "deb7f50d855fa12bdd4aabbfa165be7b903eeafff21c5f6143cee944de0aefc1",
	"1.2.11": "8d6e6fe7db1f2210a91f379b590c9fa57b6e857293127e3951d92be24d6f3ffa",
	"1.2.12": "9a43bc957f7ed3898f1e0f9205c4f90b1fa73c13ae792f4e914bcf7b8a48449c",
	"1.2.13": "464e24b04295b07e53cd66ec1bcbe0e3a9239e8795c095921ea3f7de8243d210",
	"1.2.14": "e1efc2f15c5ef93132081b9582e407e7f2dc817bac3a5db55761a55b268c4aa1",
	"1.2.15": "620d8f55d53e107b324aa04d0159b71b5db6403473edcd951b8008affaf8b69d",
	"1.2.16": "810579da4040acedd60ac0d165b368fcc433624fe359d71e172fbd2515e66ef0",
	"1.2.17": "760ec261a8703bd8a524e89e00d481fc55537abc8034e9309987e400d84ffb1d",
	"1.2.18": "008a28aeca72fd423fe7f1f91db3360283d7d2f25d2262a59b50d27f7ec61512",
	"1.2.19": "a79ddc3a1fe3a519db7965ec42257bb5fb3690cb101566585775174a3680f50b",
	"1.2.20": "30393c7481be83df50e37704bf0343d25f430b6aba233c719c857051048db487",
	"1.2.21": "c78803eb0817beb907b69b6a6f21025f319b53b5e7047766552a9feb49695483",
	"1.2.22": "37974b13e0ec7c6da74019411ea81dd95898352adbd917c3df70bc2c581060bf",
	"1.2.23": "10197c2d4aba3b8d716b9bfb7dd81e6785064af75accc8b531d9b5ee3fd07f04",
	"1.2.24": "90d47d47b330060895b61788d4ba26643be24c98bbcf13629372efab822fc6ea",
	"1.2.25": "436bd423cb0d2f07a3b687329e505c1f99435c30bd7e0e1a5062606e1f99dd5e",
	"1.2.26": "dd761bbf484f57cf03bc69e16245c7d28ecccadd8f0283b6b74306871d1f02a2",
	"1.2.27": "4bef3ef0ee5f2f587c144ef9390427d34867771d18c49f70045db084d7797a5c",
	"1.2.28": "530d201667862ac92133e8451899ca3c71244f3173839a10994143fede705d30",
	"1.2.29": "54405de64ab039052ec9354ef5cdaf8f1f8b63ce2e5ad86707aff32c4586bbf1",
	"1.2.30": "16fde0c1bb7ca143596eb68244b3419fe27ab21f6393a17946976dd8bc39c7e9",
	"1.2.31": "2defae5cc98abb74a0c55f44f8f18fc57615b4b557a48eb66fb2aecdc8eb69f6",
	"1.2.32": "4c8e416d15734f4e57516c666acb13e8689294732be58a8c272c2569e77bcf6e",
	"1.2.33": "88d8afceef31d89e16891f6ab3ff417b96684b0c345ac0a19bfa46adca79fbf0",
	"1.2.34": "76736e8b177db7e9085c8f8e160b26509b504eeb3b8af752988fd70be698702b",
	"1.2.35": "778aee8fac7f9105d54534b9ed2c5e8ce3601dad13559aca012cbc454265957b",
	"1.2.36": "09183b5b96d1ce48bf19759087b76facb634713f605b092dc0790651af1af45e",
	"1.2.37": "8c774b62786cdd3b238efb2b614d4765996777bf16df2759e508bdc7ff648a48",
	"1.2.38": "4d3bac64e93f4888767effebc6be61b94c43b461f6574f5af449d4239377ed55",
	"1.2.39": "de95b18e3b22f9a28d9f6c4750d3d9394cf3bcb94226eb0e5681f1caacb73789",
	"1.2.40": "1d8d8f58b897436e65ca90cec80732974e26bb941dee4cde3b61129ca3972dca",
	"1.2.41": "72215e8051c8d6415ad775b69ae606b5a2eedbecd6ecef1dc0ff0a10d117bd06",
	"1.2.42": "c808c00bbc959e2f1826600c401385807e88b11f21e3b0bcc44e785b1656c0cd",
	"1.2.43": "790369ad9e17d1aa171ef4b50db249b8753847739b6a2fcd584b2df15cf8c6cb",
	"1.2.44": "a48bdf30c9e5035257e9b16f6556a373b215d8376894333bccf6feb32e34d57e",
	"1.2.45": "87a315fe30ecc29885b62e13f3315410afd14056844aa73077682d0364ed3a97",
	"1.2.46": "f5abfb475abc2a690d166bb40dbc5a7044cfd5dd941c3a0c7fed3c64a7946684",
	"1.2.47": "3b2dc470f9218637be6311089cacde37d12c54b87b7ca47f5e539172e6eb8bd9",
	"1.2.48": "047aeaac72cccf685415b3a59841424be591c1491535173acb4103fd4b9cb5c4",
	"1.2.49": "c65dfb6232d03dca660dd5c486e27707972cf6ff9382087ecb9cf2256e6557fa",
	"1.2.50": "81d6e28324d0e0fea0468f6cf1ed8925f22d1a05334f80c358d9c71732d4fddf",
	"1.2.51": "28705fd46223914c0c8f2831b63122689f1874cd3e9864d96a3b47c2ab701551",
	"1.2.52": "94e175d584aca3660344907109b767c65a0b05b192d251c46f115aa1a5209e2d",
	"1.2.53": "6ffc59e8883d4b8ad321d5c04bdc3214d42b42f9189cbe7fb32055c585f84726",
	"2.0.0":  "c66ea14d0fd929ef4b29baab72385970c756c5dcc8d3606d7526ef04896e11f5",
}

func TestVersionMovesWithContent(t *testing.T) {
	v := Version(Skill)
	sum := sha256.Sum256(Body(Skill))
	got := hex.EncodeToString(sum[:])
	want, ok := bodyHashes[v]
	if !ok {
		t.Fatalf("version %s is not in bodyHashes. Add a line: %q: %q", v, v, got)
	}
	if want != got {
		t.Fatalf("SKILL.md content differs from version %s. Bump version and add the new version to bodyHashes (current hash %s)", v, got)
	}
	for old := range bodyHashes {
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
		t.Fatal("integrations/hermes/deck-ui/SKILL.md differs from what the pages generate. Do not edit it by hand: change pages/preamble.md or internal/guide/pages/start.md, run `go generate ./integrations/hermes/deck-ui`, then add the new hash to bodyHashes")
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
			t.Fatalf("want the newest %d backups, got %v", backupsKept, bk)
		}
		for i, want := range []string{"edit 3", "edit 4", "edit 5"} {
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

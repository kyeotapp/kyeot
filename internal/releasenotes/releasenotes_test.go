package releasenotes

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const good = "## Changes\n\n- New thing\n\n## 바뀐 점\n\n- 새 기능이 생겼어요.\n"

func TestList(t *testing.T) {
	body := "## What's Changed\n* feat: reading marks stay by @someone in https://github.com/kyeotapp/kyeot/pull/15\n* fix: **bold** `code` [link](https://x.test) \u202eevil\u202c by @a in https://x\n- third\n* 4\n* 5\n* 6\n\nplain line\n"
	if got, want := List(body), []string{"feat: reading marks stay", "fix: bold code link evil", "third", "4", "5"}; !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
	if sec := List("intro\n* not this\n## 바뀐 점\n- 읽음 표시를 기억해요\n## What's Changed\n* pr list\n"); !slices.Equal(sec, []string{"읽음 표시를 기억해요"}) {
		t.Fatalf("section: %q", sec)
	}
	if long := List("* " + strings.Repeat("가", 300)); len([]rune(long[0])) != MaxRunes {
		t.Fatalf("long line %d", len([]rune(long[0])))
	}
}

func TestByLang(t *testing.T) {
	body := "## Changes\n- Bars take pending cells\n## 바뀐 점\n- 아직 안 센 칸을 빗금으로 그려요\n## What's Changed\n* pr by @a in https://x\n"
	got := ByLang(body)
	if !slices.Equal(got["en"], []string{"Bars take pending cells"}) || !slices.Equal(got["ko"], []string{"아직 안 센 칸을 빗금으로 그려요"}) || len(got) != 2 {
		t.Fatalf("by lang: %q", got)
	}
	if !slices.Equal(List(body), []string{"Bars take pending cells"}) {
		t.Fatalf("List keeps the first section: %q", List(body))
	}
	if ByLang("* only a list\n") != nil {
		t.Fatal("no headings, no languages")
	}
}

func TestCheck(t *testing.T) {
	if p := Check(good); len(p) != 0 {
		t.Fatalf("good notes: %q", p)
	}
	for name, body := range map[string]string{
		"empty":           "",
		"generated only":  "**Full Changelog**: https://github.com/kyeotapp/kyeot/compare/v0.1.12...v0.1.13",
		"pull list only":  "## What's Changed\n* feat: x by @a in https://x\n",
		"no Korean":       "## Changes\n- New thing\n",
		"no English":      "## 바뀐 점\n- 새 기능이 생겼어요\n",
		"empty section":   "## Changes\n\n## 바뀐 점\n- 새 기능이 생겼어요\n",
		"heading typo":    strings.Replace(good, "## Changes", "## Change", 1),
		"six lines":       strings.Replace(good, "- New thing\n", strings.Repeat("- New thing\n", 6), 1),
		"wrapped line":    strings.Replace(good, "- New thing\n", "- New thing\n  goes on\n", 1),
		"too long":        strings.Replace(good, "New thing", strings.Repeat("a", 201), 1),
		"unfinished":      strings.Replace(good, "New thing", "TODO", 1),
		"only a link":     strings.Replace(good, "New thing", "https://x.test", 1),
		"not 해요 style":    strings.Replace(good, "생겼어요", "생겼다", 1),
		"Korean on top":   "## 바뀐 점\n- 새 기능이 생겼어요\n## Changes\n- New thing\n",
		"sections merged": "## Changes\n- New thing\n- 새 기능이 생겼어요\n",
	} {
		if len(Check(body)) == 0 {
			t.Errorf("%s: passed", name)
		}
	}
}

// Bumping VERSION without writing release-notes/<version>.md fails here, before anything is built.
func TestVersionHasNotes(t *testing.T) {
	root := filepath.Join("..", "..")
	v, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "release-notes", strings.TrimSpace(string(v))+".md")); err != nil {
		t.Errorf("VERSION has no release notes: %v", err)
	}
	files, _ := filepath.Glob(filepath.Join(root, "release-notes", "*.md"))
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range Check(string(body)) {
			t.Errorf("%s: %s", filepath.Base(f), p)
		}
	}
}

package deckui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
)

// wordsForTheUser are quotes on a `reason` line that are not the server's: what the agent may or may not say to the person.
var wordsForTheUser = []string{
	"Open the preview and add it to your tabs", "미리보기를 열어 보고 탭에 추가해 주세요",
	"Open the preview and press Save", "미리보기를 열어 보고 저장을 눌러 주세요",
	"I made it", "it is added", "it is changed",
}

var (
	quoted      = regexp.MustCompile(`"([^"\n]+)"|「([^」\n]+)」`)
	filled      = regexp.MustCompile(`…|\d+|<[^>]*>`) // where a quote leaves words out or shows an example value
	reasonTable = regexp.MustCompile("^\\s*\\| `reason`")
)

// serverAnswers finds what a page quotes from a server answer. The marking is the one the pages already use: a quote
// ("…" or 「…」) on a line that names `reason`, or in the first cell of a table whose first heading names `reason`.
// A quote may leave words out with …, and shows a number or a <name> where the server fills one in; the parts between
// are returned.
func serverAnswers(text string) []string {
	var out []string
	inTable := false
	for _, line := range strings.Split(text, "\n") {
		isRow := strings.HasPrefix(strings.TrimSpace(line), "|")
		switch {
		case reasonTable.MatchString(line):
			inTable = true
			continue
		case !isRow:
			inTable = false
		}
		from := line
		if inTable {
			cells := strings.Split(strings.TrimSpace(line), "|")
			if len(cells) < 2 {
				continue
			}
			from = cells[1]
		} else if !strings.Contains(line, "`reason`") {
			continue
		}
		for _, m := range quoted.FindAllStringSubmatch(from, -1) {
			q := m[1] + m[2]
			if strings.HasPrefix(q, "$") || strings.ContainsAny(q, "{}") { // a piece of JSON, not a sentence
				continue
			}
			for _, part := range filled.Split(q, -1) {
				if part = strings.TrimSpace(part); part != "" {
					out = append(out, part)
				}
			}
		}
	}
	return out
}

// Pages quote the server's answers word for word, and an agent matches on them ("a reason that starts …"). When the
// server changes such a sentence the page must change with it: every quoted answer has to be in the Go sources that
// write reasons.
func TestQuotedServerAnswersAreWhatTheServerSays(t *testing.T) {
	var src strings.Builder
	for _, dir := range []string{"../../../internal/server", "../../../internal/uicatalog"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			src.Write(b)
		}
	}
	if src.Len() < 100_000 {
		t.Fatalf("only %d bytes of server sources read", src.Len())
	}
	docs := map[string]string{}
	for _, n := range guide.Pages() {
		docs["internal/guide/pages/"+n+".md"], _ = guide.Source(n)
	}
	for _, n := range guide.ComponentNotes() {
		docs["internal/guide/components/"+n+".md"], _ = guide.ComponentNote(n)
	}
	for _, n := range guide.TemplateNotes() {
		docs["internal/guide/templates/"+n+".md"], _ = guide.TemplateNote(n)
	}
	for _, d := range hermesDocs() {
		docs[d.Path] = d.Text
	}
	found := 0
	for path, text := range docs {
		for _, q := range serverAnswers(text) {
			if contains(wordsForTheUser, q) {
				continue
			}
			found++
			if !strings.Contains(src.String(), q) {
				t.Errorf("%s quotes the server answer %q, and no Go file under internal/server or internal/uicatalog writes it. "+
					"The server's sentence changed, or the quote is wrong: make them equal. If these are words for the person, not the server's, add them to wordsForTheUser", path, q)
			}
		}
	}
	if found < 10 {
		t.Errorf("only %d quoted server answers found: the pages no longer mark them the way serverAnswers reads", found)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

package guide_test

import (
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

func readDoc(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("../../docs/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func pageSource(t *testing.T, name string) string {
	t.Helper()
	text, ok := guide.Source(name)
	if !ok {
		t.Fatalf("no page %s", name)
	}
	return text
}

var codeName = regexp.MustCompile("`([^`]+)`")

// firstCells are the names in backticks in the first cell of each row of the table under the row head.
func firstCells(t *testing.T, text, head string) []string {
	t.Helper()
	_, rest, ok := strings.Cut(text, "\n"+head)
	if !ok {
		t.Fatalf("no table %q", head)
	}
	var out []string
	for _, line := range strings.Split(rest, "\n")[1:] {
		if !strings.HasPrefix(line, "|") {
			break
		}
		for _, m := range codeName.FindAllStringSubmatch(strings.Split(line, "|")[1], -1) {
			out = append(out, m[1])
		}
	}
	return out
}

func sameNames(t *testing.T, where string, got []string, want []string) {
	t.Helper()
	slices.Sort(got)
	for i, n := range got {
		if !slices.Contains(want, n) {
			t.Errorf("%s lists %q, which the catalog does not have", where, n)
		}
		if i > 0 && got[i-1] == n {
			t.Errorf("%s lists %q twice", where, n)
		}
	}
	for _, n := range want {
		if !slices.Contains(got, n) {
			t.Errorf("%s lacks %q of the catalog", where, n)
		}
	}
}

func TestComponentTablesMatchCatalog(t *testing.T) {
	var cat struct {
		Components map[string]json.RawMessage `json:"components"`
	}
	if err := json.Unmarshal(uicatalog.Raw, &cat); err != nil {
		t.Fatal(err)
	}
	want := slices.Sorted(maps.Keys(cat.Components))
	sameNames(t, "the components page", firstCells(t, pageSource(t, "components"), "| `type` |"), want)
	sameNames(t, "agent-ui.md", firstCells(t, readDoc(t, "agent-ui.md"), "| Part |"), want)
	sameNames(t, "agent-ui.ko.md", firstCells(t, readDoc(t, "agent-ui.ko.md"), "| 부품 |"), want)
}

func TestDeckTablesMatchCatalog(t *testing.T) {
	want := slices.Sorted(maps.Keys(uicatalog.DeckData()))
	sameNames(t, "connect-your-agent.md", firstCells(t, readDoc(t, "connect-your-agent.md"), "| Path | Slot |"), want)
	sameNames(t, "connect-your-agent.ko.md", firstCells(t, readDoc(t, "connect-your-agent.ko.md"), "| 경로 | 자리 |"), want)

	const picked = "deck.costs.picked."
	page := firstCells(t, pageSource(t, "data"), "| Path | Slot |")
	at := slices.Index(page, picked+"*") // the card of period lists these
	if at < 0 {
		t.Fatal("the data page does not name " + picked + "*")
	}
	page = slices.Delete(page, at, at+1)
	note, _ := guide.ComponentNote("period")
	for _, n := range firstCells(t, note, "| Name | Slot |") {
		page = append(page, picked+n)
	}
	sameNames(t, "the data page with the card of period", page, want)
}

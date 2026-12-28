package uicatalog

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func costsSpec(blocks string) []byte {
	return []byte(`{"version":1,"id":"money","title":"Money","icon":"chart.bar","blocks":[` + blocks + `]}`)
}

func TestCostsBlocksHaveIcons(t *testing.T) {
	for _, b := range []string{"costs", "period", "budget"} {
		if rules.Blocks[b] == "" {
			t.Errorf("no icon rule for %s", b)
		}
	}
}

// A number field left out of deckNumberFields would be told as text, a false note to the agent.
func TestDeckCostNumbersAreNumbers(t *testing.T) {
	for path, d := range cat.DeckData {
		if !strings.HasPrefix(path, "deck.costs.") || d.Kind != "items" {
			continue
		}
		for _, f := range d.Fields {
			if want := slices.Contains([]string{"value", "decimals", "mark"}, f); want != slices.Contains(deckNumberFields, path+"."+f) {
				t.Errorf("%s.%s: number %v", path, f, want)
			}
		}
	}
	for block, want := range map[string]string{
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.picked.counts.0.value"}}`:         "",
		`{"type":"bars","items":{"$data":"deck.costs.picked.groups.1.items"}}`:                     "",
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.picked.groups.1.items.0.value"}}`: "",
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.picked.label"}}`:                  "is text, but that place takes a number",
		`{"type":"stat","label":{"$data":"deck.costs.picked.cost"},"value":1}`:                     "is a number, but that place takes text",
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.picked.total"}}`:                  "no value `deck.costs.picked.total`",
	} {
		got := strings.Join(BlankNotes(costsSpec(block)), " / ")
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: want %q, got %q", block, want, got)
		}
	}
}

func TestCostsPropsAreChecked(t *testing.T) {
	ranges := func(mark string) string {
		return fmt.Sprintf(`{"type":"bars","items":[],"ranges":[{"key":"d","label":"D","items":[],"mark":%s},{"key":"w","label":"W"}]}`, mark)
	}
	ref := `{"$data":"shop.x"}`
	for _, ok := range []string{
		`{"type":"stat","label":` + ref + `,"value":1,"compareLabel":` + ref + `}`,
		`{"type":"bars","title":` + ref + `,"range":` + ref + `,"items":[],"mark":0}`,
		`{"type":"bars","items":[],"mark":` + ref + `}`, ranges("3"),
		`{"type":"hbars","title":` + ref + `,"items":[],"showTotal":true}`,
		`{"type":"stats","items":[{"label":"a","value":1,"text":"3.8M","decimals":1}]}`,
		`{"type":"period"},{"type":"budget"}`,
	} {
		if _, err := Validate(costsSpec(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		`{"type":"stat","label":1,"value":1}`, `{"type":"stat","label":"a","value":1,"unit":` + ref + `}`,
		`{"type":"bars","items":[],"mark":-1}`, `{"type":"bars","items":[],"mark":1.5}`, `{"type":"bars","items":[],"mark":"1"}`,
		ranges("-1"), ranges("1.5"), ranges(`"1"`), ranges("[1]"),
		`{"type":"hbars","items":[],"showTotal":"yes"}`,
		`{"type":"stats","items":[{"label":"a","value":1,"decimals":11}]}`,
		`{"type":"period","days":3}`, `{"type":"budget","value":1}`,
	} {
		if _, err := Validate(costsSpec(bad)); err == nil {
			t.Errorf("%s: should be refused", bad)
		}
	}
	screen := []json.RawMessage{costsSpec(`{"type":"bars","items":{"$data":"shop.days"},"mark":{"$data":"shop.today"}},{"type":"stats","items":{"$data":"shop.counts"}}`)}
	for data, want := range map[string]string{
		`{"days":[{"label":"a","value":1}],"today":0,"counts":[{"label":"a","value":1,"text":"1x"}]}`: "",
		`{"days":[{"label":"a","value":1}],"counts":[]}`:                                              "", // no cell to mark today
		`{"days":[{"label":"a","value":1}],"today":"0","counts":[]}`:                                  "shop.today",
		`{"days":[{"label":"a","value":1}],"counts":[{"label":"a","value":1,"text":1}]}`:              "is not text",
	} {
		got := fmt.Sprint(DataWarnings(screen, "shop", []byte(data)))
		if (want == "") != (got == "[]") || !strings.Contains(got, want) {
			t.Errorf("%s: want %q, got %s", data, want, got)
		}
	}
}

func TestViewShowsStatsText(t *testing.T) {
	v := look(t, `[{"type":"stats","items":[{"label":"Tokens","value":3800000,"unit":"tokens","text":"3.8M"}]}]`, nil)
	if got := v.Blocks[0].Shows[0]; got != "Tokens | 3.8M" {
		t.Errorf("shows %q", got)
	}
}

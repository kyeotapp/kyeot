package uicatalog

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

func blankSpec(blocks string) json.RawMessage {
	return json.RawMessage(`{"version":1,"id":"t","title":"t","icon":"star","blocks":[` + blocks + `]}`)
}

// Each bad cell is named with its place, whether the row comes from a bundle or is written into the spec; its good twin is silent.
func TestBlankRows(t *testing.T) {
	for name, tc := range map[string]struct{ typ, extra, key, good, bad, want string }{
		"number as text":    {"bars", "", "items", `[{"label":"a","value":1200}]`, `[{"label":"a","value":"1,200"}]`, "items.0.value`: \"1,200\" is not a JSON number"},
		"stats value":       {"stats", "", "items", `[{"label":"a","value":1}]`, `[{"label":"a","value":"1"}]`, "items.0.value`"},
		"scatter y":         {"scatter", "", "items", `[{"x":1,"y":2}]`, `[{"x":1,"y":"2"}]`, "items.0.y`"},
		"done as text":      {"checklist", "", "items", `[{"title":"a","done":true}]`, `[{"title":"a","done":"true"}]`, "items.0.done`: \"true\" is not true or false"},
		"state as number":   {"status", "", "items", `[{"label":"a","state":"ok"}]`, `[{"label":"a","state":1}]`, "items.0.state`: 1 is not text"},
		"title as object":   {"list", "", "items", `[{"title":"a"}]`, `[{"title":{"ko":"a"}}]`, "items.0.title`: {\"ko\":\"a\"} is not text or a number"},
		"series point":      {"line", `"labels":["a","b"],`, "series", `[{"name":"a","values":[1,null]}]`, `[{"name":"a","values":[1,"2"]}]`, "series.0.values`: [1] \"2\" is not a JSON number"},
		"series not a list": {"line", `"labels":["a","b"],`, "series", `[{"name":"a","values":[1]}]`, `[{"name":"a","values":5}]`, "series.0.values`: 5 is not a list"},
		"spark point":       {"spark", `"label":"a","value":1,`, "values", `[1,null,2]`, `[1,"2"]`, "values`: [1] \"2\""},
		"range stat label":  {"bars", `"items":[],`, "ranges", `[{"key":"d","label":"d","stats":[{"label":"a","value":1}]},{"key":"w","label":"w"}]`, `[{"key":"d","label":"d","stats":[{"label":5,"value":1}]},{"key":"w","label":"w"}]`, "ranges.0.stats.0.label`: 5 is not text"},
		"stats block label": {"stats", "", "items", `[{"label":2026,"value":1}]`, `[{"label":2026,"value":"1"}]`, "items.0.value`"},
		"no such day":       {"calendar", "", "items", `[{"date":"2026-11-24","value":1}]`, `[{"date":"2026-11-31","value":1}]`, "items.0.date`: \"2026-11-31\" is not a real"},
		"agenda day":        {"agenda", "", "items", `[{"date":"2026-11-24","title":"a"}]`, `[{"date":"2026-02-30","title":"a"}]`, "items.0.date`"},
		"inside a range":    {"bars", `"items":[],`, "ranges", `[{"key":"d","label":"d","items":[{"label":"a","value":1}]},{"key":"w","label":"w","items":[]}]`, `[{"key":"d","label":"d","items":[{"label":"a","value":"1"}]},{"key":"w","label":"w","items":[]}]`, "ranges.0.items.0.value`"},
	} {
		inline := func(v string) json.RawMessage {
			return blankSpec(`{"type":"` + tc.typ + `",` + tc.extra + `"` + tc.key + `":` + v + `}`)
		}
		ref := inline(`{"$data":"b.` + tc.key + `"}`)
		bundle := func(v string) json.RawMessage { return json.RawMessage(`{"` + tc.key + `":` + v + `}`) }
		for _, sp := range []json.RawMessage{ref, inline(tc.good), inline(tc.bad)} {
			if _, err := Validate(sp); err != nil {
				t.Fatalf("%s must stay accepted: %v", name, err)
			}
		}
		if w := DataWarnings([]json.RawMessage{ref}, "b", bundle(tc.good)); len(w) != 0 {
			t.Errorf("%s: good bundle warned: %v", name, w)
		}
		if w := BlankNotes(inline(tc.good)); len(w) != 0 {
			t.Errorf("%s: good spec warned: %v", name, w)
		}
		w := DataWarnings([]json.RawMessage{ref}, "b", bundle(tc.bad))
		if len(w) != 1 || !strings.Contains(w[0].Reason, "`b."+tc.want) || !w[0].AgentOnly {
			t.Errorf("%s: want one agent-only %q, got %+v", name, tc.want, w)
		}
		if n := BlankNotes(inline(tc.bad)); len(n) != 1 || !strings.Contains(n[0], "blocks[0]: `"+tc.typ+"."+tc.want) {
			t.Errorf("%s: spec notes: want %q, got %v", name, tc.want, n)
		}
	}
}

func TestBlankRowsOtherDates(t *testing.T) {
	ref := blankSpec(`{"type":"calendar","items":{"$data":"b.days"}}`)
	for _, d := range []string{`"11/24"`, `null`, `20261124`} {
		if w := DataWarnings([]json.RawMessage{ref}, "b", json.RawMessage(`{"days":[{"date":`+d+`,"value":1}]}`)); len(w) != 1 || !strings.Contains(w[0].Reason, "YYYY-MM-DD") {
			t.Errorf("date %s: %+v", d, w)
		}
	}
	if n := BlankNotes(blankSpec(`{"type":"calendar","items":[{"date":"11/24","value":1}]}`)); len(n) != 0 {
		t.Errorf("Warnings already names it: %v", n)
	}
}

// One line per field, with the number of rows, so a bundle of bad rows does not fill the reason.
func TestBlankRowsCount(t *testing.T) {
	ref := blankSpec(`{"type":"hbars","items":{"$data":"b.rows"}}`)
	w := DataWarnings([]json.RawMessage{ref}, "b", json.RawMessage(`{"rows":[{"label":"a","value":"1"},{"label":"b","value":2},{"label":"c","value":"3"},{"label":"d","value":null}]}`))
	if len(w) != 1 || !strings.Contains(w[0].Reason, "(and 1 more rows)") {
		t.Fatalf("got %+v", w)
	}
}

func TestBlankCellThroughData(t *testing.T) {
	ref := blankSpec(`{"type":"stats","items":[{"label":"a","value":{"$data":"b.n"}}]}`)
	if w := DataWarnings([]json.RawMessage{ref}, "b", json.RawMessage(`{"n":"1,200"}`)); len(w) != 1 || !strings.Contains(w[0].Reason, "`b.n`") {
		t.Errorf("text in a stats value: %+v", w)
	}
	if w := DataWarnings([]json.RawMessage{ref}, "b", json.RawMessage(`{"n":1200}`)); len(w) != 0 {
		t.Errorf("number: %+v", w)
	}
}

func TestDeckPaths(t *testing.T) {
	for block, want := range map[string]string{
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.today"}}`:                                                 "",
		`{"type":"bars","items":{"$data":"deck.costs.daily"}}`:                                                             "",
		`{"type":"stats","items":[{"label":"a","value":{"$data":"deck.costs.daily.0.value"}}]}`:                            "",
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.toady"}}`:                                                 "no value `deck.costs.toady`",
		`{"type":"stat","label":"a","value":{"$data":"deck"}}`:                                                             "no value `deck`",
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.daily.0.cost"}}`:                                          "no value `deck.costs.daily.0.cost`",
		`{"type":"stats","items":[{"label":"a","value":{"$data":"deck.task.today"}}]}`:                                     "no value `deck.task.today`",
		`{"type":"heading","text":"a","link":{"sheet":[{"type":"stat","label":"a","value":{"$data":"deck.costs.moth"}}]}}`: "no value `deck.costs.moth`",
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.daily"}}`:                                                 "is a list, but that place takes a number",
		`{"type":"bars","items":{"$data":"deck.costs.today"}}`:                                                             "is a number, but that place takes a list",
		`{"type":"list","items":{"$data":"deck.routines.upcoming"}}`:                                                       "",
		`{"type":"timeline","items":{"$data":"deck.routines.upcoming"}}`:                                                   "",
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.daily.0.value"}}`:                                         "",
		`{"type":"stat","label":"a","value":{"$data":"deck.routines.upcoming.0.value"}}`:                                   "is text, but that place takes a number",
		`{"type":"bars","items":{"$data":"deck.routines.upcoming"}}`:                                                       "that place takes rows with label",
		`{"type":"calendar","items":{"$data":"deck.costs.daily"}}`:                                                         "that place takes rows with date",
		`{"type":"line","labels":{"$data":"deck.costs.daily"},"series":[]}`:                                                "that place takes plain values",
		`{"type":"stats","items":[{"label":"a","value":{"$data":"deck.costs.daily"}}]}`:                                    "is a list, but that place takes a number",
	} {
		sp := blankSpec(block)
		if _, err := Validate(sp); err != nil {
			t.Fatalf("%s must stay accepted: %v", block, err)
		}
		n := strings.Join(BlankNotes(sp), "\n")
		if (want == "") != (n == "") || !strings.Contains(n, want) {
			t.Errorf("%s: want %q, got %q", block, want, n)
		}
	}
}

// Sheets are checked as well, whether a block, a row or a table row opens them, and in rows that come from a bundle.
func TestBlankInSheets(t *testing.T) {
	const cal, bars = `[{"type":"calendar","items":[{"date":"11/24","value":1}]}]`, `[{"type":"bars","items":[{"label":"a","value":"1,200"}]}]`
	for name, tc := range map[string]struct{ block, want string }{
		"date in a block's sheet": {`{"type":"heading","text":"a","link":{"sheet":` + cal + `}}`, "`calendar.items.0.date`"},
		"row link":                {`{"type":"list","items":[{"title":"a","link":{"sheet":` + bars + `}}]}`, "in `list.items.0.link.sheet.0`, `bars.items.0.value`"},
		"date in a row link":      {`{"type":"list","items":[{"title":"a","link":{"sheet":` + cal + `}}]}`, "`calendar.items.0.date`"},
		"table row link":          {`{"type":"table","columns":["a"],"rows":[["x"]],"rowLinks":[{"sheet":` + bars + `}]}`, "`bars.items.0.value`"},
	} {
		sp := blankSpec(tc.block)
		if _, err := Validate(sp); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := BlankNotes(sp); len(n) != 1 || !strings.Contains(n[0], tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, n)
		}
	}
	w := DataWarnings([]json.RawMessage{blankSpec(`{"type":"list","items":{"$data":"b.rows"}}`)}, "b", json.RawMessage(`{"rows":[{"title":"a","link":{"sheet":`+bars+`}}]}`))
	if len(w) != 1 || !strings.Contains(w[0].Reason, "in `b.rows.0.link.sheet.0`") || !w[0].AgentOnly {
		t.Errorf("row link in a bundle: %+v", w)
	}
}

func TestBundlesDrawnBehindEntry(t *testing.T) {
	entry := `{"type":"text","text":"a","hideWhenFilled":"b.rules"}`
	block := `{"type":"stat","label":"a","value":{"$data":"b.n"},"showWhenFilled":"b.rules"}`
	if BundlesDrawn(blankSpec(entry + "," + block))["b"] || !BundlesDrawn(blankSpec(block))["b"] {
		t.Error("showWhenFilled hides only while an entry block holds the place")
	}
}

func TestNearName(t *testing.T) {
	for _, tc := range []struct{ name, want string }{{"revenu", "revenue"}, {"revenues", "revenue"}, {"weather", ""}, {"sales-2026", ""}, {"abd", ""}, {"revenue", ""}} {
		if got := NearName(tc.name, []string{"revenue", "sales-2025", "abc"}); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestBundlesNamedAndDrawn(t *testing.T) {
	sp := blankSpec(`{"type":"stat","label":"a","value":{"$data":"one.n"}},{"type":"refresh","data":"two"},{"type":"refresh","bundles":["three"]},{"type":"text","text":"a","hideWhenData":"four"},{"type":"stat","label":"a","value":{"$data":"deck.costs.today"}},{"type":"stat","label":"a","value":{"$data":"five.n"},"hideWhenEmpty":true}`)
	if n := BundlesNamed(sp); len(n) != 5 || !n["five"] || !n["one"] || !n["two"] || !n["three"] || !n["four"] {
		t.Errorf("named %v", n)
	}
	if d := BundlesDrawn(sp); len(d) != 2 || !d["one"] || d["five"] {
		t.Errorf("drawn %v", d)
	}
}

// Every sample we hand out is silent: templates and their bundles, app samples, first tabs, the computer tab, spec examples in the docs.
func TestSamplesHaveNoBlankNotes(t *testing.T) {
	specs := map[string]json.RawMessage{}
	for _, c := range loadContracts(t) {
		raw, _ := json.Marshal(c.Value)
		if w := DataWarnings(c.all(), c.Bundle, raw); len(w) != 0 {
			t.Errorf("%s bundle: %v", c.ID, w)
		}
		for i, sp := range c.all() {
			specs[c.ID+strings.Repeat("+", i)] = sp
			for name, shown := range BundlesDrawn(sp) {
				if shown && name != c.Bundle {
					t.Errorf("%s draws %s, which it does not come with", c.ID, name)
				}
			}
		}
	}
	for _, s := range Starters() {
		specs["starter "+s.ID] = s.Raw
	}
	read := func(path string) []byte {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	specs["computer"] = read("../sensor/system/testdata/computer.json")
	var app struct{ Screens []json.RawMessage }
	if json.Unmarshal(read("testdata/app_samples.json"), &app) != nil || len(app.Screens) == 0 {
		t.Fatal("no app samples")
	}
	for i, sp := range app.Screens {
		specs["app sample "+string(rune('a'+i))] = sp
	}
	docs := 0
	for _, path := range []string{"../../docs/agent-ui.md", "../../docs/agent-ui.ko.md", "../../docs/connect-your-agent.md", "../../docs/connect-your-agent.ko.md"} {
		for i, block := range regexp.MustCompile("(?s)```json\n(.*?)```").FindAllStringSubmatch(string(read(path)), -1) {
			for j, cand := range append([]string{block[1]}, strings.Split(block[1], "\n")...) {
				var top map[string]json.RawMessage
				if json.Unmarshal([]byte(cand), &top) != nil {
					continue
				}
				sp := json.RawMessage(cand)
				if s, ok := top["screen"]; ok {
					sp = s
				}
				if _, err := Validate(sp); err == nil {
					docs++
					specs[path+" "+string(rune('a'+i))+string(rune('a'+j))] = sp
				}
			}
		}
	}
	if docs < 4 { // the agent pages have their own check (guidelint)
		t.Fatalf("only %d doc specs", docs)
	}
	for name, sp := range specs {
		if n := BlankNotes(sp); len(n) != 0 {
			t.Errorf("%s: %v", name, n)
		}
	}
}

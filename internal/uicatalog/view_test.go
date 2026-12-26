package uicatalog

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func look(t *testing.T, blocks string, data map[string]string, screens ...string) View {
	t.Helper()
	raw := json.RawMessage(`{"version":1,"id":"gym","title":"Gym","icon":"star","blocks":` + blocks + `}`)
	if _, err := Validate(raw); err != nil {
		t.Fatalf("spec: %v", err)
	}
	d := map[string]json.RawMessage{}
	for k, v := range data {
		d[k] = json.RawMessage(v)
	}
	return Look(raw, d, screens)
}

// found are the checks as "name result", without those that pass or cannot be told.
func found(v View) (out []string) {
	for _, c := range v.Checks {
		if c.Result == "fix" || c.Result == "look" {
			out = append(out, c.Check+" "+c.Result)
		}
	}
	return out
}

func TestLookFindsWhatIsWrong(t *testing.T) {
	long := strings.Repeat("긴 제목 ", 12)
	for _, c := range []struct{ name, blocks, data, want string }{
		{"bundle never put", `[{"type":"list","items":{"$data":"gym.rows"},"emptyText":"x"}]`, ``, "data fix"},
		{"path not there", `[{"type":"stat","label":"Runs","value":{"$data":"gym.runs"}}]`, `{"rows":[]}`, "data fix"},
		{"title cut", `[{"type":"list","items":[{"title":"` + long + `"}]}]`, `{}`, "long-text fix"},
		{"cut on a small phone", `[{"type":"list","items":[{"title":"가나다라마바사아자차카타파하가나다라마"}]}]`, `{}`, "narrow look"},
		{"cut with large text", `[{"type":"list","items":[{"title":"가나다라마바사아자차카타파하가나다라iii"}]}]`, `{}`, "large-type look"},
		{"no words for empty", `[{"type":"list","items":{"$data":"gym.rows"}}]`, `{"rows":[]}`, "empty look"},
		{"many rows", `[{"type":"list","items":{"$data":"gym.rows"},"emptyText":"x"}]`, `{"rows":[` + strings.TrimSuffix(strings.Repeat(`{"title":"a"},`, 21), ",") + `]}`, "many look"},
		{"screen not there", `[{"type":"list","items":[{"title":"a","link":{"to":"nowhere"}}]}]`, `{}`, "no-link fix"},
		{"a row that looks like an input", `[{"type":"list","items":[{"title":"+ 메모 적기"}]}]`, `{}`, "taps fix"},
		{"a button that promises to write", `[{"type":"button","label":"기록 추가","say":"add"}]`, `{}`, "taps fix"},
		{"a check nobody can press", `[{"type":"checklist","items":[{"title":"Run","done":false}]}]`, `{}`, "taps look"},
		{"two primary buttons", `[{"type":"button","label":"A","say":"a","kind":"primary"},{"type":"button","label":"B","say":"b","kind":"primary"}]`, `{}`, "emphasis fix"},
		{"three text sizes", `[{"type":"heading","text":"H"},{"type":"text","text":"a"},{"type":"text","text":"b","size":"sub"}]`, `{}`, "type-sizes look"},
		{"title twice", `[{"type":"heading","text":"Gym"}]`, `{}`, "wording look"},
		{"joined values", `[{"type":"list","items":[{"title":"Run","subtitle":"3 km · 20 min"}]}]`, `{}`, "wording look"},
		{"emoji", `[{"type":"heading","text":"🔥 Streak"}]`, `{}`, "wording look"},
		{"long button", `[{"type":"button","label":"` + strings.Repeat("이번 주 계획 ", 6) + `","say":"a"}]`, `{}`, "long-text fix"},
		{"part an older app lacks", `[{"type":"list","notes":true,"items":{"$data":"gym.rows"},"emptyText":"x"}]`, `{"rows":[]}`, "old-app look"},
	} {
		data := map[string]string{}
		if c.data != "" {
			data["gym"] = c.data
		}
		if got := found(look(t, c.blocks, data)); !slices.Contains(got, c.want) {
			t.Errorf("%s: want %q in %v", c.name, c.want, got)
		}
	}
}

func TestLookIsQuietOnAGoodScreen(t *testing.T) {
	v := look(t, `[
		{"type":"stats","items":[{"label":"Runs","value":{"$data":"gym.runs"}},{"label":"Best","value":12}]},
		{"type":"list","title":"Today","items":{"$data":"gym.rows"},"emptyText":"Nothing planned yet"},
		{"type":"button","label":"Plan with me","say":"plan my week","kind":"primary"},
		{"type":"refresh","say":"refresh gym"}]`,
		map[string]string{"gym": `{"runs":3,"rows":[{"title":"Run","subtitle":"30 minutes","link":{"sheet":[{"type":"text","text":"Slow pace"}]}}]}`})
	if got := found(v); len(got) != 0 {
		t.Fatalf("found %+v", v.Checks)
	}
	for _, name := range CheckNames {
		if !slices.ContainsFunc(v.Checks, func(c Check) bool { return c.Check == name }) {
			t.Errorf("silent about %s", name)
		}
	}
	list := v.Blocks[1]
	if !slices.Contains(list.Shows, "Run | 30 minutes") || list.Rows != 1 || list.Empty != "Nothing planned yet" {
		t.Fatalf("list %+v", list)
	}
	if p := list.Press[0]; p.Does != "sheet" || !strings.Contains(p.Then, "Slow pace") {
		t.Fatalf("the row's press %+v", p)
	}
	if p := v.Blocks[2].Press[0]; p.Does != "chat" || !strings.Contains(p.Then, "nothing changes on this screen") {
		t.Fatalf("a say button %+v", p)
	}
}

func TestLookChecksSheetsAndPicks(t *testing.T) {
	v := look(t, `[
		{"type":"pick","items":{"$data":"gym.kinds"}},
		{"type":"stat","label":"Runs","value":{"$data":"gym.count"},"link":{"sheet":[{"type":"button","label":"체크하기 저장","say":"x"}]}}]`,
		map[string]string{"gym": `{"kinds":[{"key":"a","label":"A","count":7},{"key":"b","label":"B","count":9}],"count":1}`})
	if !slices.Contains(v.Blocks[1].Shows, "Runs") || !slices.Contains(v.Blocks[1].Shows, "7") {
		t.Fatalf("below a pick the first choice is shown: %+v", v.Blocks[1])
	}
	if !slices.ContainsFunc(v.Checks, func(i Check) bool { return i.Check == "taps" && strings.Contains(i.At, ".sheet[0]") }) {
		t.Fatalf("a sheet's button is checked too: %+v", v.Checks)
	}
}

// The app's own samples are the baseline: a rule that calls them broken is a wrong rule.
func TestLookPassesTheAppSamples(t *testing.T) {
	raw, err := os.ReadFile("testdata/app_samples.json")
	if err != nil {
		t.Fatal(err)
	}
	var file any
	json.Unmarshal(raw, &file)
	n := 0
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			if _, ok := x["blocks"].([]any); ok {
				n++
				spec, _ := json.Marshal(x)
				for _, i := range Look(spec, nil, nil).Checks {
					if i.Result == "fix" && !strings.Contains(i.Note, "never put") && i.Check != "no-link" {
						t.Errorf("%v %+v", x["id"], i)
					}
				}
				return
			}
			for _, k := range sortedKeys(x) {
				walk(x[k])
			}
		}
	}
	walk(file)
	t.Logf("%d samples", n)
}

func TestFitsLines(t *testing.T) {
	for _, c := range []struct {
		s     string
		width float64
		lines int
		want  bool
	}{
		{"가나다", 42, 1, true}, // 3 x 16 x 0.865 - 0.3 = 41.2
		{"가나다", 39, 1, false},
		{"가나 다라", 30, 2, true},
		{"가나 다라 마바", 30, 2, false},
		{"", 0, 1, true},
	} {
		if got := fitsLines(c.s, bodyText, 1, c.width, c.lines); got != c.want {
			t.Errorf("%q in %v x %d: %v", c.s, c.width, c.lines, got)
		}
	}
}

func TestEveryCheckIsInTheGuides(t *testing.T) {
	for _, f := range []string{"../../docs/connect-your-agent.md", "../../docs/connect-your-agent.ko.md"} {
		doc, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range CheckNames {
			if !strings.Contains(string(doc), "`"+c+"`") {
				t.Errorf("%s has no row for %s", f, c)
			}
		}
	}
}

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
		{"a compare name cut", `[{"type":"compare","aLabel":"` + long + `","aValue":1,"bLabel":"b","bValue":2}]`, `{}`, "long-text fix"},
		{"a status note that takes the name's room", `[{"type":"status","items":[{"label":"홈 서버","state":"ok","note":"` + long + `"}]}]`, `{}`, "long-text fix"},
		{"an alert cut", `[{"type":"list","items":[{"title":"a","alert":{"text":"` + long + long + `","tone":"warn"}}]}]`, `{}`, "long-text fix"},
		{"a cut row in a hidden block", `[{"type":"text","text":"x"},{"type":"list","hideWhenFilled":"gym.on","items":[{"title":"` + long + `"}]}]`, `{"on":true}`, "long-text fix"},
		{"a false button in a hidden block", `[{"type":"text","text":"x"},{"type":"button","hideWhenFilled":"gym.on","label":"기록 추가","say":"add"}]`, `{"on":true}`, "taps fix"},
		{"values joined in a value", `[{"type":"keyvalue","items":[{"label":"Cost","value":"8.40 USD · 49%"}]}]`, `{}`, "wording look"},
		{"values joined in a cell", `[{"type":"table","columns":["a"],"rows":[["8.40 USD · 49%"]]}]`, `{}`, "wording look"},
		{"nothing left when empty", `[{"type":"list","hideWhenEmpty":true,"items":{"$data":"gym.rows"}},{"type":"divider"}]`, `{"rows":[{"title":"a"}]}`, "empty fix"},
		{"a fixed color lost in the dark", `[{"type":"stat","label":"a","value":1,"color":"#101010"}]`, `{}`, "theme fix"},
		{"a fixed color lost in the light, in a row", `[{"type":"list","items":{"$data":"gym.rows"},"emptyText":"x"}]`, `{"rows":[{"title":"a","value":"1","color":"#FFF2A0"}]}`, "theme fix"},
		{"two blocks colored", `[{"type":"stat","label":"a","value":1,"color":"blue"},{"type":"progress","label":"b","value":1,"goal":2,"color":"teal"}]`, `{}`, "emphasis look"},
		{"hidden by its data and empty", `[{"type":"button","label":"Start","say":"go","hideWhenData":"gym"},{"type":"list","hideWhenEmpty":true,"items":{"$data":"gym.rows"}}]`, `{"rows":[]}`, "empty fix"},
		{"a check mark typed", `[{"type":"list","items":[{"title":"Run","subtitle":"✓ 30 minutes"}]}]`, `{}`, "wording look"},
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

// Labels about reading or removing what is there promise no writing; the ones that do are still caught.
func TestButtonsThatPromiseToWrite(t *testing.T) {
	for label, want := range map[string]bool{
		"Delete done": false, "완료한 일 지우기": false, "기록 보기": false, "Show done": false, "Check prices": false, "메모 정리하기": false,
		"Ask to add a habit": false, "추가로 물어보기": false, "추가 질문": false, "입력 도와줘": false, "체크리스트 열기": false,
		"기록 갱신": false, "최고 기록": false, "Record high": false, "Log in": false,
		"Add expense": true, "지출 추가": true, "적어 두기": true, "기록해 보기": true, "오늘 한 일 적어 보기": true, "완료": true, "완료하기": true,
		"Done!": true, "Log a run": true, "Review and save": true, "Add and view": true, "정리해서 저장": true, "요약 저장": true, "Check-in": true,
	} {
		v := look(t, `[{"type":"button","label":"`+label+`","say":"x"}]`, nil)
		if got := slices.Contains(found(v), "taps fix"); got != want {
			t.Errorf("%s: %v", label, got)
		}
	}
}

// ok is only for what was measured or cannot be cut. A new part must be put in layouts, or every screen with it says unknown.
func TestLongTextIsNotOkWhereNobodyMeasured(t *testing.T) {
	for typ := range cat.Components {
		if _, ok := layouts[typ]; !ok && typ != "use" {
			t.Errorf("%s is not in layouts", typ)
		}
	}
	v := look(t, `[{"type":"bars","items":[{"label":"a","value":1}]}]`, nil)
	for _, name := range []string{"long-text", "narrow", "large-type"} {
		if !slices.ContainsFunc(v.Checks, func(c Check) bool { return c.Check == name && c.Result == "unknown" }) {
			t.Errorf("%s of a chart: %+v", name, v.Checks)
		}
	}
	v = look(t, `[{"type":"timeline","items":[{"title":"`+strings.Repeat("긴 제목 ", 30)+`"}]}]`, nil)
	if !slices.Contains(v.Checks, Check{Check: "long-text", Result: "ok"}) {
		t.Errorf("a timeline wraps: %+v", v.Checks)
	}
}

// ok from bundle data says it is about today's rows, and the server's own findings do not take that away.
func TestOkSaysItIsAboutTheDataNow(t *testing.T) {
	v := look(t, `[{"type":"list","items":{"$data":"gym.rows"},"emptyText":"x"}]`, map[string]string{"gym": `{"rows":[{"title":"a"}]}`})
	v.Tell(Check{Check: "refresh", Result: "look"})
	for _, name := range nowOnly {
		if !slices.ContainsFunc(v.Checks, func(c Check) bool {
			return c.Check == name && c.Result == "ok" && strings.Contains(c.Note, "it has now")
		}) {
			t.Errorf("%s: %+v", name, v.Checks)
		}
	}
}

func TestHiddenBlocksAreCheckedNotShown(t *testing.T) {
	v := look(t, `[{"type":"text","text":"x"},{"type":"button","hideWhenFilled":"gym.on","label":"Go","open":"nowhere"}]`, map[string]string{"gym": `{"on":true}`})
	if b := v.Blocks[1]; b.Hidden == "" || b.Shows != nil || b.Press != nil {
		t.Errorf("told as if on the screen: %+v", b)
	}
	if !slices.Contains(found(v), "no-link fix") {
		t.Errorf("its link was not checked: %+v", v.Checks)
	}
}

func TestChecksSayHowManyMore(t *testing.T) {
	row := `{"title":"` + strings.Repeat("긴 제목 ", 12) + `"}`
	v := look(t, `[{"type":"list","items":[`+strings.TrimSuffix(strings.Repeat(row+",", 13), ",")+`]}]`, nil)
	v.Tell(Check{Check: "refresh", Result: "look"})
	n, said := 0, false
	for _, c := range v.Checks {
		if c.Check == "long-text" {
			n++
			said = said || strings.Contains(c.Note, "and 3 more")
		}
	}
	if n != maxPerCheck || !said {
		t.Errorf("%d listed, told of the rest: %v", n, said)
	}
}

// Colors the card of both modes shows, and colors that tell chart marks apart, are fine.
func TestColorsThatAreFine(t *testing.T) {
	v := look(t, `[{"type":"stat","label":"a","value":1,"color":"#E0562B"},{"type":"bars","color":"teal","items":[{"label":"a","value":1,"color":"blue"},{"label":"b","value":1,"color":"coral"}]}]`, nil)
	for _, c := range v.Checks {
		if (c.Check == "theme" || c.Check == "emphasis") && (c.Result == "fix" || c.Result == "look") {
			t.Errorf("%+v", c)
		}
	}
}

// The report is made under the server's lock: a row with no room left for its name must be told, not hang.
func TestNoRoomLeftEnds(t *testing.T) {
	long := strings.Repeat("긴 제목 ", 40)
	for _, blocks := range []string{
		`[{"type":"rank","unit":"` + long + `","items":[{"label":"이름","value":1}]}]`,
		`[{"type":"status","items":[{"label":"이름","state":"ok","tags":["` + long + `"]}]}]`,
		`[{"type":"list","items":[{"title":"이름","value":"1","tags":["` + long + `"]}]}]`,
	} {
		raw := `{"version":1,"id":"gym","title":"Gym","icon":"star","blocks":` + blocks + `}`
		if got := found(Look([]byte(raw), nil, nil)); !slices.Contains(got, "long-text fix") {
			t.Errorf("%s: %v", blocks[:20], got)
		}
	}
}

// Each of these once took the server's lock for tens of seconds: every row's sheet reads every row again.
func TestTooMuchToReadIsSaid(t *testing.T) {
	blocks := strings.TrimSuffix(strings.Repeat(`{"type":"list","items":{"$data":"gym.rows"}},`, 2500), ",")
	for name, data := range map[string]string{
		"a sheet a row":      strings.TrimSuffix(strings.Repeat(`{"title":"a","link":{"sheet":[{"type":"list","items":{"$data":"gym.rows"}}]}},`, 3000), ","),
		"a very large sheet": `{"title":"a","link":{"sheet":[` + blocks + `]}}`,
	} {
		v := look(t, `[{"type":"list","items":{"$data":"gym.rows"},"emptyText":"x"}]`, map[string]string{"gym": `{"rows":[` + data + `]}`})
		if name == "a sheet a row" && !slices.ContainsFunc(v.Checks, func(c Check) bool { return c.Check == "taps" && c.Result == "unknown" }) {
			t.Errorf("%s: %+v", name, v.Checks)
		}
	}
}

// What the app does not draw is not measured, and a faint line is meant.
func TestPartsTheAppLeavesOut(t *testing.T) {
	long := strings.Repeat("긴 제목 ", 12)
	v := look(t, `[{"type":"status","showNote":false,"items":[{"label":"홈 서버","state":"ok","note":"`+long+`"}]},
		{"type":"refresh","style":"icon","label":"`+long+`","say":"again"},
		{"type":"divider","color":"#E5E5EA"},{"type":"divider","color":"#E5E5EA"}]`, nil)
	if got := found(v); len(got) != 0 {
		t.Errorf("%+v", v.Checks)
	}
}

func TestNumbersAreToldAsTheAppWritesThem(t *testing.T) {
	data := map[string]string{"gym": `{"cost":1234.5,"rows":[{"label":"a","value":0.5}],"refs":[{"label":"a","value":{"$data":"gym.cost"}}]}`}
	for blocks, want := range map[string]string{
		`{"type":"stat","label":"a","value":{"$data":"gym.cost"},"unit":"USD"}`:                                                                "a | $1,235",
		`{"type":"stat","label":"a","value":{"$data":"gym.gone"},"unit":"USD"}`:                                                                "a | —",
		`{"type":"stat","label":"a","value":{"$data":"deck.costs.today"},"unit":"USD"}`:                                                        "a | (a value of the app)",
		`{"type":"progress","label":"a","value":3,"goal":5,"unit":"회","decimals":1}`:                                                           "a | 3 회 | 5 회",
		`{"type":"compare","aLabel":"a","aValue":1.5,"bLabel":"b","bValue":2,"unit":"kg"}`:                                                     "a | 1.50 kg | b | 2 kg",
		`{"type":"spark","label":"a","value":{"$data":"gym.gone"},"values":{"$data":"gym.none"},"emptyText":"later"}`:                          "a",
		`{"type":"rank","unit":"USD","items":{"$data":"gym.rows"}}`:                                                                            "a | $0.500",
		`{"type":"hbars","unit":"개","items":[{"label":"a","value":null}]}`:                                                                     "a | 0 개",
		`{"type":"bars","unit":"개","items":[{"label":"a","value":null}]}`:                                                                      "a | —",
		`{"type":"stats","decimals":1,"items":[{"label":"a","value":2.25,"unit":"kg"},{"label":"b","value":2.25,"decimals":0},{"label":"c"}]}`: "a | 2.3 kg; b | 2; c | —",
		`{"type":"keyvalue","decimals":1,"items":[{"label":2024,"value":2.25},{"label":"b","value":"2.25"}]}`:                                  "2,024 | 2.3; b | 2.25",
		`{"type":"list","items":[{"title":2024,"value":1234.5}]}`:                                                                              "2024 | 1,235",
		`{"type":"table","columns":["a"],"decimals":1,"rows":[[1234.5],["x"]]}`:                                                                "a; 1,234.5; x",
		`{"type":"table","columns":[2026],"decimals":1,"rows":[["x"]]}`:                                                                        "2,026.0; x",
		`{"type":"hbars","unit":"USD","items":{"$data":"gym.refs"}}`:                                                                           "a | $1,235",
		`{"type":"hbars","unit":"USD","items":[{"label":"a","value":{"$data":"deck.costs.today"}}]}`:                                           "a | (a value of the app)",
		`{"type":"bars","items":[{"label":"a","value":{"$data":"deck.costs.today"}}]}`:                                                         "a | (a value of the app)",
		`{"type":"stats","items":[{"label":"a","unit":"USD","value":{"$data":"deck.costs.today"}}]}`:                                           "a | (a value of the app)",
		`{"type":"line","title":"t","unit":"kg","labels":["a"],"series":[{"name":"x","values":[1]}]}`:                                          "t; kg",
	} {
		v := look(t, "["+blocks+"]", data)
		if s := strings.Join(v.Blocks[0].Shows, "; "); s != want && strings.ReplaceAll(s, "; ", " | ") != want {
			t.Errorf("%s shows %q, want %q", blocks, s, want)
		}
	}
}

// A block that stays although it is empty says what stands there, and a screen of such blocks is not blank.
func TestKeptWhenEmpty(t *testing.T) {
	v := look(t, `[{"type":"list","hideWhenEmpty":true,"items":{"$data":"reading.saved"},"emptyText":"later"},{"type":"list","hideWhenEmpty":true,"items":{"$data":"reading.read"}}]`, map[string]string{"reading": `{"saved":[],"read":[]}`})
	for i, want := range []string{"later", "「읽었어요」를 누른 글이 여기 모여요"} {
		if b := v.Blocks[i]; b.Hidden != "" || b.Empty != want || !slices.Contains(b.Shows, want) {
			t.Errorf("%+v", b)
		}
	}
	if got := found(v); len(got) != 0 {
		t.Errorf("%+v", v.Checks)
	}
}

func TestPicksTheAppDoesNotDraw(t *testing.T) {
	two := `"topics":[{"key":"d","label":"D"},{"key":"e","label":"E"}]`
	for data, want := range map[string]bool{
		`{` + two + `}`: false,
		`{"categoriesEnabled":false,` + two + `}`:  true,
		`{"topics":[{"key":"d","label":"D"}]}`:     false, // with all topics, two
		`{"topics":[{"key":"all","label":"All"}]}`: true,
		`{"topics":[]}`: true,
	} {
		v := look(t, `[{"type":"text","text":"x"},{"type":"pick","items":{"$data":"reading.topics"}}]`, map[string]string{"reading": data})
		if got := v.Blocks[1].Hidden != ""; got != want {
			t.Errorf("%s: hidden %v", data, got)
		}
	}
	v := look(t, `[{"type":"text","text":"x"},{"type":"pick","items":{"$data":"b.p"}}]`, map[string]string{"b": `{"p":[{"key":"a","label":"A"}]}`})
	if v.Blocks[1].Hidden == "" {
		t.Error("one choice is drawn")
	}
}

func TestSheetUnderAPickReadsTheBundle(t *testing.T) {
	v := look(t, `[{"type":"pick","items":{"$data":"b.p"}},{"type":"button","label":"Go","sheet":[{"type":"list","items":{"$data":"b.r"}}]}]`,
		map[string]string{"b": `{"r":[{"title":"BASE"}],"p":[{"key":"a","label":"A","r":[{"title":"PICKED"}]},{"key":"c","label":"C"}]}`})
	if then := v.Blocks[1].Press[0].Then; !strings.Contains(then, "BASE") {
		t.Error(then)
	}
}

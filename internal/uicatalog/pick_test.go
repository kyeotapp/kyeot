package uicatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidatePick(t *testing.T) {
	scr := func(b ...string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + strings.Join(b, ",") + `]}`)
	}
	ok := map[string][]string{
		"data ref":       {`{"type":"pick","label":"앱","items":{"$data":"apps.list"}}`},
		"literal labels": {`{"type":"pick","items":[{"label":"곁"},{"key":"memo","label":"메모장"}]}`},
		"twenty":         {`{"type":"pick","items":[` + picks(20) + `]}`},
		"with others":    {`{"type":"pick","items":{"$data":"apps.list"}}`, `{"type":"stat","label":"x","value":{"$data":"apps.total"}}`},
	}
	for name, b := range ok {
		if _, err := Validate(scr(b...)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string][]string{
		"no items":     {`{"type":"pick"}`},
		"one choice":   {`{"type":"pick","items":[{"label":"곁"}]}`},
		"too many":     {`{"type":"pick","items":[` + picks(21) + `]}`},
		"no label":     {`{"type":"pick","items":[{"key":"a"},{"key":"b","label":"b"}]}`},
		"label long":   {`{"type":"pick","items":[{"label":"가나다라마바사아자차카타파하가나다라마바사"},{"label":"b"}]}`},
		"same key":     {`{"type":"pick","items":[{"key":"a","label":"x"},{"key":"a","label":"y"}]}`},
		"same label":   {`{"type":"pick","items":[{"label":"x"},{"label":"x"}]}`},
		"extra field":  {`{"type":"pick","items":[{"label":"x","totals":{}},{"label":"y"}]}`},
		"two on a tab": {`{"type":"pick","items":{"$data":"a.l"}}`, `{"type":"pick","items":{"$data":"b.l"}}`},
	}
	for name, b := range bad {
		if _, err := Validate(scr(b...)); err == nil {
			t.Errorf("%s: must not pass", name)
		}
	}
}

func picks(n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = `{"label":"x` + strings.Repeat("y", i) + `"}`
	}
	return strings.Join(out, ",")
}

// A pick's data choices carry their own values beside key and label, so only the choice shape is warned about.
func TestDataWarningsPick(t *testing.T) {
	screen := json.RawMessage(`{"version":1,"id":"my-apps","title":"내 앱","blocks":[{"type":"pick","items":{"$data":"apps.list"}},{"type":"stat","label":"x","value":{"$data":"apps.total"}}]}`)
	check := func(value string) string {
		var out []string
		for _, w := range DataWarnings([]json.RawMessage{screen}, "apps", []byte(value)) {
			out = append(out, w.Reason)
		}
		return strings.Join(out, "\n")
	}
	if w := check(`{"total":1,"list":[{"key":"a","label":"곁","total":1},{"key":"b","label":"메모장","total":2}]}`); w != "" {
		t.Errorf("choices with their own values must not warn: %s", w)
	}
	if w := check(`{"total":1,"list":[]}`); w != "" {
		t.Errorf("one app keeps an empty list without a warning: %s", w)
	}
	if w := check(`{"total":1,"list":[{"total":1},{"label":"b"}]}`); !strings.Contains(w, "[0].label 은 1~20자") {
		t.Errorf("a choice without label must warn, got %q", w)
	}
	if w := check(`{"total":1,"list":[{"label":"a","total":1},{"label":"b","totl":2}]}`); !strings.Contains(w, "`apps.list.1.totl` 는 pick 아래 부품이 읽지 않는 키다. 읽는 키는 total") {
		t.Errorf("a misspelt choice key must warn, got %q", w)
	}
	if w := check(`{"total":1,"list":[{"label":"a","total":1},{"label":"b","total":"two"}]}`); !strings.Contains(w, "`apps.list.1.total` 자리는 숫자인데 온 값은 글이다") {
		t.Errorf("a choice value of the wrong kind must warn where the block reads it, got %q", w)
	}
	if w := check(`{"total":1,"list":[{"label":"a"},{"label":"b"}]}`); w != "" {
		t.Errorf("a key the choices leave out is shared from the outer bundle: %s", w)
	}
}

// Screens that pick from the same list share the pick, so a key read by either is not unused on the other.
func TestDataWarningsPickShared(t *testing.T) {
	main := json.RawMessage(`{"version":1,"id":"my-apps","title":"내 앱","blocks":[{"type":"pick","items":{"$data":"apps.list"}},{"type":"stat","label":"x","value":{"$data":"apps.total"}}]}`)
	reviews := json.RawMessage(`{"version":1,"id":"my-apps-reviews","title":"리뷰","blocks":[{"type":"pick","items":{"$data":"apps.list"}},{"type":"list","items":{"$data":"apps.reviews"}}]}`)
	value := []byte(`{"total":1,"reviews":[],"list":[{"label":"a","total":1,"reviews":[]},{"label":"b","total":2,"reviews":[],"totl":3}]}`)
	var got []string
	for _, w := range DataWarnings([]json.RawMessage{main, reviews}, "apps", value) {
		got = append(got, w.Screen+" "+w.Path)
	}
	want := []string{"my-apps apps.list.1.totl", "my-apps-reviews apps.list.1.totl"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v, want %v", got, want)
	}
}

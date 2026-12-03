package uicatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateAgenda(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"calendar","blocks":[` + b + `]}`)
	}
	ok := map[string]string{
		"data ref": `{"type":"agenda","items":{"$data":"schedule.items"}}`,
		"empty":    `{"type":"agenda","items":[]}`,
		"rows": `{"type":"agenda","title":"일정","items":[` +
			`{"date":"2026-12-04","time":"15:00","title":"견적서 보내기","kind":"todo","source":"부탁한 일","note":"부가세 따로","done":false},` +
			`{"date":"2026-12-04","title":"백업 확인","kind":"routine"},` +
			`{"date":"2026-12-05","title":"회의","link":{"sheet":[{"type":"text","text":"x"}]}}]}`,
	}
	for name, b := range ok {
		if _, err := Validate(scr(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"no items":    `{"type":"agenda"}`,
		"no title":    `{"type":"agenda","items":[{"date":"2026-12-04"}]}`,
		"empty title": `{"type":"agenda","items":[{"date":"2026-12-04","title":""}]}`,
		"bad kind":    `{"type":"agenda","items":[{"date":"2026-12-04","title":"x","kind":"meeting"}]}`,
		"done text":   `{"type":"agenda","items":[{"date":"2026-12-04","title":"x","done":"yes"}]}`,
		"time long":   `{"type":"agenda","items":[{"date":"2026-12-04","title":"x","time":"` + strings.Repeat("가", 41) + `"}]}`,
		"extra field": `{"type":"agenda","items":[{"date":"2026-12-04","title":"x","where":"home"}]}`,
		"bad prop":    `{"type":"agenda","items":[],"days":7}`,
	}
	for name, b := range bad {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s: must not pass", name)
		}
	}
	if w := Warnings(scr(`{"type":"agenda","items":[{"date":"12/4","title":"x"}]}`)); len(w) != 1 || !strings.Contains(w[0], "agenda 날짜") {
		t.Errorf("a non-ISO date must warn: %v", w)
	}
}

func TestDataWarningsAgenda(t *testing.T) {
	screen := json.RawMessage(`{"version":1,"id":"schedule","title":"일정","blocks":[{"type":"agenda","items":{"$data":"schedule.items"}}]}`)
	check := func(value string) string {
		var out []string
		for _, w := range DataWarnings([]json.RawMessage{screen}, "schedule", []byte(value)) {
			out = append(out, w.Reason)
		}
		return strings.Join(out, "\n")
	}
	if w := check(`{"items":[{"date":"2026-12-04","title":"회의","kind":"event"}]}`); w != "" {
		t.Errorf("good rows warned: %s", w)
	}
	if w := check(`{"items":[{"date":"2026-12-04","title":"회의","kind":"party"}]}`); !strings.Contains(w, "kind") {
		t.Errorf("a wrong kind must warn: %q", w)
	}
	if w := check(`{"items":[{"title":"회의"}]}`); !strings.Contains(w, "date") {
		t.Errorf("a row without date must warn: %q", w)
	}
}

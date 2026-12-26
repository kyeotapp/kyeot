package uicatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestListFold(t *testing.T) {
	for name, b := range map[string]string{
		"open":      `{"type":"list","title":"추천 글","fold":"open","items":{"$data":"reading.picks"}}`,
		"closed":    `{"type":"list","title":"추천 글","fold":"closed","items":[]}`,
		"with link": `{"type":"list","title":"추천 글","fold":"open","items":[],"link":{"to":"costs"},"remove":"「{title}」 지워 줘"}`,
		"notes off": `{"type":"list","title":"추천 글","fold":"open","notes":false,"items":[]}`,
	} {
		if _, err := Validate([]byte(`{"version":1,"id":"a","title":"a","icon":"star","blocks":[` + b + `]}`)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, b := range map[string]string{
		"other value": `{"type":"list","title":"추천 글","fold":"half","items":[]}`,
		"bool":        `{"type":"list","title":"추천 글","fold":true,"items":[]}`,
		"no title":    `{"type":"list","fold":"open","items":[]}`,
		"blank title": `{"type":"list","title":" ","fold":"open","items":[]}`,
		"notes":       `{"type":"list","title":"메모","fold":"open","notes":true,"items":{"$data":"memo.items"}}`,
		"on table":    `{"type":"table","title":"표","fold":"open","columns":["a"],"rows":[]}`,
	} {
		if _, err := Validate([]byte(`{"version":1,"id":"a","title":"a","icon":"star","blocks":[` + b + `]}`)); err == nil {
			t.Errorf("%s: passed", name)
		} else if name != "other value" && name != "bool" && !strings.Contains(err.Error(), "fold") {
			t.Errorf("%s: the reason does not name fold: %v", name, err)
		}
	}
}

func TestViewTellsFoldButton(t *testing.T) {
	raw := json.RawMessage(`{"version":1,"id":"a","title":"a","icon":"star","blocks":[{"type":"list","title":"추천 글","fold":"closed","items":[{"title":"글"}]}]}`)
	b, _ := json.Marshal(Look(raw, nil, nil))
	if !strings.Contains(string(b), "the fold button on the title row") {
		t.Fatalf("no fold button in the report: %s", b)
	}
	raw = json.RawMessage(`{"version":1,"id":"a","title":"a","icon":"star","blocks":[{"type":"list","title":"추천 글","fold":"open","items":[],"emptyTitleOnly":true}]}`)
	b, _ = json.Marshal(Look(raw, nil, nil))
	if strings.Contains(string(b), "the fold button on the title row") {
		t.Fatalf("an empty list has no fold button: %s", b)
	}
}

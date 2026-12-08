package uicatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestListReason(t *testing.T) {
	scr := func(item string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[{"type":"list","items":[` + item + `]}]}`)
	}
	if _, err := Validate(scr(`{"title":"a","subtitle":"AI, 블로그","reason":"「작은 팀의 디자인 시스템」과 비슷해요"}`)); err != nil {
		t.Fatalf("reason refused: %v", err)
	}
	for name, item := range map[string]string{
		"number":  `{"title":"a","reason":3}`,
		"long":    `{"title":"a","reason":"` + strings.Repeat("가", 201) + `"}`,
		"newline": `{"title":"a","reason":"a\nb"}`,
	} {
		if _, err := Validate(scr(item)); err == nil {
			t.Errorf("%s: reason accepted", name)
		}
	}
}

// The reading tab with auto picks, fed an older bundle that has no auto row and empty picks.
func TestReadingAutoOldBundleQuiet(t *testing.T) {
	spec := json.RawMessage(`{"version":1,"id":"reading","title":"읽을거리","blocks":[
		{"type":"pick","label":"주제","items":{"$data":"reading.topics"}},
		{"type":"list","title":"추천 글","hideWhenEmpty":true,"items":{"$data":"reading.picks"}},
		{"type":"list","title":"저장한 글","items":{"$data":"reading.saved"}},
		{"type":"list","hideWhenEmpty":true,"items":{"$data":"reading.auto"}},
		{"type":"list","title":"읽은 글","hideWhenEmpty":true,"items":{"$data":"reading.read"}}]}`)
	old := []byte(`{"picks":[],"saved":[{"title":"a","subtitle":"b"}],"read":[],"rules":[],"topics":[]}`)
	w := DataWarnings([]json.RawMessage{spec}, "reading", old)
	for _, x := range w {
		if !x.AgentOnly {
			t.Fatalf("old bundle warned the person: %v", x)
		}
	}
	if len(w) != 1 || w[0].Path != "reading.auto" {
		t.Fatalf("the agent should hear only that reading.auto is missing: %v", w)
	}
	on := []byte(`{"picks":[{"title":"x","subtitle":"AI, 블로그","reason":"「a」와 비슷해요"}],"saved":[],"read":[],"topics":[],"auto":[]}`)
	if w := DataWarnings([]json.RawMessage{spec}, "reading", on); len(w) > 0 {
		t.Fatalf("auto on warned: %v", w)
	}
}

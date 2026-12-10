package uicatalog

import "testing"

func TestValidateTitleRowProps(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + b + `]}`)
	}
	ok := map[string]string{
		"entry row":    `{"type":"list","title":"추천 글","items":{"$data":"reading.picks"},"emptyTitleOnly":true,"titleStatus":"꺼짐","emptyText":"자동 추천이 꺼져 있어요","link":{"to":"reading-auto","as":"sheet"},"hideWhenFilled":"reading.rules"}`,
		"only false":   `{"type":"list","title":"추천 글","items":[],"emptyTitleOnly":false}`,
		"status alone": `{"type":"list","title":"추천 글","items":[],"titleStatus":"켜짐"}`,
		"status 20":    `{"type":"list","title":"추천 글","items":[],"titleStatus":"가가가가가가가가가가가가가가가가가가가가"}`,
	}
	for name, b := range ok {
		if _, err := Validate(scr(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"only text":      `{"type":"list","title":"추천 글","items":[],"emptyTitleOnly":"yes"}`,
		"only number":    `{"type":"list","title":"추천 글","items":[],"emptyTitleOnly":1}`,
		"status number":  `{"type":"list","title":"추천 글","items":[],"titleStatus":5}`,
		"status empty":   `{"type":"list","title":"추천 글","items":[],"titleStatus":""}`,
		"status newline": `{"type":"list","title":"추천 글","items":[],"titleStatus":"꺼짐\n켜짐"}`,
		"status long":    `{"type":"list","title":"추천 글","items":[],"titleStatus":"가가가가가가가가가가가가가가가가가가가가가"}`,
		"status object":  `{"type":"list","title":"추천 글","items":[],"titleStatus":{"$data":"reading.state"}}`,
		"on button":      `{"type":"button","label":"켜기","say":"켜 줘","titleStatus":"꺼짐"}`,
	}
	for name, b := range bad {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

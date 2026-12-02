package uicatalog

import "testing"

func TestValidateTags(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + b + `]}`)
	}
	ok := map[string]string{
		"text tags":   `{"type":"list","items":[{"title":"a","tags":["x",1]}]}`,
		"label color": `{"type":"list","items":[{"title":"iOS 1.0.1","tags":[{"label":"심사 중","color":"warn"},{"label":"베타"}]}]}`,
		"rank tags":   `{"type":"rank","items":[{"label":"a","value":1,"tags":["x"]}]}`,
	}
	for name, b := range ok {
		if _, err := Validate(scr(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"not array":  `{"type":"list","items":[{"title":"a","tags":"x"}]}`,
		"no label":   `{"type":"list","items":[{"title":"a","tags":[{"color":"ok"}]}]}`,
		"other key":  `{"type":"list","items":[{"title":"a","tags":[{"label":"x","tone":"ok"}]}]}`,
		"bad color":  `{"type":"list","items":[{"title":"a","tags":[{"label":"x","color":"red"}]}]}`,
		"null tag":   `{"type":"list","items":[{"title":"a","tags":[null]}]}`,
		"array tag":  `{"type":"list","items":[{"title":"a","tags":[["x"]]}]}`,
		"label list": `{"type":"list","items":[{"title":"a","tags":[{"label":["x"]}]}]}`,
	}
	for name, b := range bad {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s: must not pass", name)
		}
	}
}

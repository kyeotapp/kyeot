package uicatalog

import (
	"strings"
	"testing"
)

func TestValidateListRemove(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + b + `]}`)
	}
	ok := map[string]string{
		"with title":  `{"type":"list","title":"저장한 글","items":{"$data":"reading.saved"},"remove":"저장한 글에서 「{title}」 빼 줘"}`,
		"no remove":   `{"type":"list","items":[]}`,
		"title twice": `{"type":"list","items":[],"remove":"{title} 지워 줘. {title}"}`,
	}
	for name, b := range ok {
		if _, err := Validate(scr(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"no title":    `{"type":"list","items":[],"remove":"이 글 지워 줘"}`,
		"not text":    `{"type":"list","items":[],"remove":true}`,
		"too long":    `{"type":"list","items":[],"remove":"{title}` + strings.Repeat("가", 2001) + `"}`,
		"other block": `{"type":"table","columns":["a"],"rows":[],"remove":"{title}"}`,
	}
	for name, b := range bad {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s: must not pass", name)
		}
	}
}

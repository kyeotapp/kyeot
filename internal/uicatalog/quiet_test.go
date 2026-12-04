package uicatalog

import (
	"strings"
	"testing"
)

func TestValidateQuietButtonAndEmptyText(t *testing.T) {
	scr := func(b ...string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + strings.Join(b, ",") + `]}`)
	}
	ok := map[string]string{
		"quiet say":          `{"type":"button","label":"읽었어요","say":"읽었어","quiet":true}`,
		"quiet false":        `{"type":"button","label":"x","say":"y","quiet":false}`,
		"quiet in a sheet":   `{"type":"button","label":"x","sheet":[{"type":"button","label":"저장하기","say":"저장해 줘","quiet":true}]}`,
		"empty text":         `{"type":"list","title":"저장한 글","items":{"$data":"reading.saved"},"emptyText":"링크를 보내 주면 여기에 모아 둬요"}`,
		"empty text literal": `{"type":"list","items":[],"emptyText":"아직 없어요"}`,
	}
	for name, b := range ok {
		if _, err := Validate(scr(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"quiet open":         `{"type":"button","label":"x","open":"detail","quiet":true}`,
		"quiet sheet":        `{"type":"button","label":"x","sheet":[{"type":"text","text":"y"}],"quiet":true}`,
		"quiet not bool":     `{"type":"button","label":"x","say":"y","quiet":"yes"}`,
		"undo without quiet": `{"type":"button","label":"x","say":"y","undo":"z"}`,
		"empty text long":    `{"type":"list","items":[],"emptyText":"` + strings.Repeat("가", 2001) + `"}`,
		"empty text table":   `{"type":"table","columns":["a"],"rows":[],"emptyText":"x"}`,
	}
	for name, b := range bad {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s: must not pass", name)
		}
	}
}

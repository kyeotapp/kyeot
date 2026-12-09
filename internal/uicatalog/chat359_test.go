package uicatalog

import "testing"

func TestValidateButtonChat(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + b + `]}`)
	}
	if _, err := Validate(scr(`{"type":"button","label":"숫자 추가","say":"숫자 칸을 더해 줘","chat":true,"size":"small","hideWhenFilled":"metrics.cards"}`)); err != nil {
		t.Errorf("chat with say: %v", err)
	}
	for name, b := range map[string]string{
		"chat alone":      `{"type":"button","label":"숫자 추가","chat":true}`,
		"chat with quiet": `{"type":"button","label":"숫자 추가","say":"더해 줘","quiet":true,"undo":"빼 줘","chat":true}`,
		"chat with open":  `{"type":"button","label":"숫자 추가","say":"더해 줘","open":"other","chat":true}`,
		"chat with sheet": `{"type":"button","label":"숫자 추가","say":"더해 줘","sheet":[{"type":"divider"}],"chat":true}`,
		"chat not bool":   `{"type":"button","label":"숫자 추가","say":"더해 줘","chat":"yes"}`,
	} {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s: must not pass", name)
		}
	}
}

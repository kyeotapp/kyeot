package uicatalog

import "testing"

func TestValidate269Props(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + b + `]}`)
	}
	ok := map[string]string{
		"line ranges":       `{"type":"line","labels":["a","b"],"series":[{"name":"r","values":[1,2]}],"range":"w","ranges":[{"key":"d","label":"일"},{"key":"w","label":"주","labels":["x","y"],"series":[{"name":"r","values":[1,-2]}],"head":{"label":"평가 금액","value":12524000,"unit":"원","change":"+97,400 8.4%"},"stats":[{"label":"거래","value":3,"unit":"건"}]}]}`,
		"bars ranges":       `{"type":"bars","items":[{"label":"a","value":1}],"ranges":[{"key":"d","label":"일"},{"key":"m","label":"달","items":[{"label":"b","value":2}]}]}`,
		"button say beside": `{"type":"button","label":"자세히 보기","say":"상세 보여 줘","open":"detail"}`,
		"hbars stack":       `{"type":"hbars","style":"stack","items":[{"label":"현금","value":1,"color":"neutral","note":"수익률 +3%"}]}`,
		"list big alert":    `{"type":"list","valueSize":"big","items":[{"title":"a","value":"+12.1%","valueTone":"sign","alert":{"text":"주문 실패","tone":"danger"}}]}`,
		"hide when empty":   `{"type":"list","hideWhenEmpty":true,"items":{"$data":"x.y"}}`,
		"hide when data":    `{"type":"button","label":"채워 줘","say":"채워 줘","hideWhenData":"revenue-2"}`,
		"table tones links": `{"type":"table","columns":["이름","누적"],"rows":[["a","+1%"],["b","-2%"]],"toneBySign":true,"toneColumns":["누적"],"rowLinks":[{"to":"costs"},null]}`,
		"calendar diverge":  `{"type":"calendar","scale":"diverging","colorDown":"coral","items":[{"date":"2026-11-01","value":-3}]}`,
		"link as sheet":     `{"type":"list","link":{"to":"detail","as":"sheet"},"items":[{"title":"a","link":{"to":"x1"}}]}`,
		"inline sheet":      `{"type":"table","columns":["a"],"rows":[["x"]],"rowLinks":[{"sheet":[{"type":"stat","label":"승률","value":64,"unit":"%"}],"title":"이동평균"}]}`,
		"button open":       `{"type":"button","label":"자세히 보기","open":"detail"}`,
		"button open sheet": `{"type":"button","label":"자세히 보기","open":"detail","as":"sheet"}`,
		"button sheet":      `{"type":"button","label":"자세히 보기","sheet":[{"type":"text","text":"x"},{"type":"button","label":"더","open":"detail"}]}`,
		"heatmap entries":   `{"type":"heatmap","scale":"diverging","columns":["a","b"],"rows":[{"label":"r","values":[1,-1],"entries":[[{"title":"x"}],null]}]}`,
	}
	for name, b := range ok {
		if _, err := Validate(scr(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"one range":          `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d","label":"일"}]}`,
		"range key twice":    `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d","label":"일"},{"key":"d","label":"주"}]}`,
		"range no label":     `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d"},{"key":"w","label":"주"}]}`,
		"range label long":   `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d","label":"일일일일일일일일일일일"},{"key":"w","label":"주"}]}`,
		"range unknown":      `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d","label":"일","items":[]},{"key":"w","label":"주"}]}`,
		"range series field": `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d","label":"일","series":[{"nom":"x"}]},{"key":"w","label":"주"}]}`,
		"range stats five":   `{"type":"bars","items":[],"ranges":[{"key":"d","label":"일","stats":[{"label":"a"},{"label":"a"},{"label":"a"},{"label":"a"},{"label":"a"}]},{"key":"w","label":"주"}]}`,
		"head no value":      `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d","label":"일","head":{"label":"x"}},{"key":"w","label":"주"}]}`,
		"head value text":    `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d","label":"일","head":{"value":"1"}},{"key":"w","label":"주"}]}`,
		"link as bad":        `{"type":"list","link":{"to":"detail","as":"popup"},"items":[]}`,
		"sheet and to":       `{"type":"list","link":{"to":"detail","sheet":[{"type":"divider"}]},"items":[]}`,
		"sheet empty":        `{"type":"list","link":{"sheet":[]},"items":[]}`,
		"sheet bad block":    `{"type":"list","link":{"sheet":[{"type":"map"}]},"items":[]}`,
		"sheet in sheet":     `{"type":"list","link":{"sheet":[{"type":"heading","text":"x","link":{"sheet":[{"type":"divider"}]}}]},"items":[]}`,
		"button sheet in":    `{"type":"button","label":"x","sheet":[{"type":"button","label":"y","sheet":[{"type":"divider"}]}]}`,
		"sheet three deep":   `{"type":"list","link":{"sheet":[{"type":"button","label":"a","sheet":[{"type":"button","label":"b","sheet":[{"type":"divider"}]}]}]},"items":[]}`,
		"sheet panel":        `{"type":"button","label":"x","sheet":[{"type":"costs"}]}`,
		"sheet period":       `{"type":"button","label":"x","sheet":[{"type":"period"}]}`,
		"sheet budget":       `{"type":"list","items":[{"title":"a","link":{"sheet":[{"type":"budget"}]}}]}`,
		"range data ref":     `{"type":"bars","items":[],"ranges":[{"key":"d","label":"일","items":{"$data":"x.d"}},{"key":"w","label":"주"}]}`,
		"button open sheet2": `{"type":"button","label":"x","open":"detail","sheet":[{"type":"divider"}]}`,
		"head data ref":      `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d","label":"일","head":{"value":{"$data":"x.v"}}},{"key":"w","label":"주"}]}`,
		"button none":        `{"type":"button","label":"x"}`,
		"button open bad":    `{"type":"button","label":"x","open":"../x"}`,
		"button as no open":  `{"type":"button","label":"x","say":"a","as":"sheet"}`,
		"hbars style":        `{"type":"hbars","style":"pie","items":[]}`,
		"value tone":         `{"type":"list","items":[{"title":"a","valueTone":"green"}]}`,
		"alert tone":         `{"type":"list","items":[{"title":"a","alert":{"text":"x","tone":"ok"}}]}`,
		"alert no text":      `{"type":"list","items":[{"title":"a","alert":{"tone":"warn"}}]}`,
		"alert extra":        `{"type":"list","items":[{"title":"a","alert":{"text":"x","color":"red"}}]}`,
		"hide not bool":      `{"type":"list","hideWhenEmpty":"yes","items":[]}`,
		"hide data upper":    `{"type":"button","label":"x","say":"a","hideWhenData":"Revenue"}`,
		"hide data dot":      `{"type":"button","label":"x","say":"a","hideWhenData":"a.b"}`,
		"hide data long":     `{"type":"button","label":"x","say":"a","hideWhenData":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`,
		"hide data bool":     `{"type":"button","label":"x","say":"a","hideWhenData":true}`,
		"row link bad":       `{"type":"table","columns":["a"],"rows":[["x"]],"rowLinks":[{"to":"../x"}]}`,
		"scale enum":         `{"type":"calendar","scale":"log","items":[]}`,
		"heat entry bad":     `{"type":"heatmap","columns":["a"],"rows":[{"label":"r","values":[1],"entries":[[{"note":"no title"}]]}]}`,
	}
	for name, b := range bad {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s: must not pass", name)
		}
	}
}

func TestCommonPropInParts(t *testing.T) {
	_, err := ValidatePart([]byte(`{"version":1,"id":"alerts","title":"알림","params":{"hide":{"kind":"bool"}},"blocks":[{"type":"list","hideWhenEmpty":{"$param":"hide"},"items":[]}]}`))
	if err != nil {
		t.Fatalf("a common prop takes a $param: %v", err)
	}
}

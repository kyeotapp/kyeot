package uicatalog

import "testing"

func TestLineGuidesAndMarks(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + b + `]}`)
	}
	ok := map[string]string{
		"line all":    `{"type":"line","labels":["a","b"],"series":[{"name":"r","values":[1,2]}],"guides":[{"value":1.8,"label":"+1.8"},{"value":-1.8}],"marks":[{"series":"r","index":1,"filled":true}],"markLegend":{"filled":"체결","hollow":"건너뜀"}}`,
		"area marks":  `{"type":"area","labels":["a"],"series":[{"name":"r","values":[1]}],"marks":[{"series":"r","index":0,"filled":false}],"markLegend":{"hollow":"건너뜀"}}`,
		"data refs":   `{"type":"line","labels":{"$data":"z.labels"},"series":{"$data":"z.series"},"guides":{"$data":"z.guides"},"marks":{"$data":"z.marks"}}`,
		"range marks": `{"type":"line","labels":["a","b"],"series":[{"name":"r","values":[1,2]}],"ranges":[{"key":"d","label":"일"},{"key":"w","label":"주","marks":[{"series":"r","index":0,"filled":true}]}]}`,
	}
	for name, b := range ok {
		if _, err := Validate(scr(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"guide field":      `{"type":"line","labels":["a"],"series":[],"guides":[{"value":1,"nom":"x"}]}`,
		"mark field":       `{"type":"line","labels":["a"],"series":[],"marks":[{"series":"r","index":0,"size":3}]}`,
		"legend field":     `{"type":"line","labels":["a"],"series":[],"markLegend":{"both":"x"}}`,
		"legend not text":  `{"type":"line","labels":["a"],"series":[],"markLegend":{"filled":1}}`,
		"legend array":     `{"type":"line","labels":["a"],"series":[],"markLegend":["x"]}`,
		"legend null":      `{"type":"line","labels":["a"],"series":[],"markLegend":null}`,
		"range mark field": `{"type":"line","labels":["a"],"series":[],"ranges":[{"key":"d","label":"일"},{"key":"w","label":"주","marks":[{"x":1}]}]}`,
		"bars no guides":   `{"type":"bars","items":[],"guides":[{"value":1}]}`,
	}
	for name, b := range bad {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
}

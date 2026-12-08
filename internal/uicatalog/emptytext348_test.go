package uicatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateChartEmptyText(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + b + `]}`)
	}
	ok := map[string]string{
		"spark":       `{"type":"spark","label":"어제 설치","value":{"$data":"usage.installs.value"},"values":{"$data":"usage.installs.values"},"emptyText":"내일 첫 값이 나와요"}`,
		"line":        `{"type":"line","labels":[],"series":[],"emptyText":"내일부터 추이를 그려요"}`,
		"data label":  `{"type":"spark","label":{"$data":"usage.cards.0.label"},"unit":{"$data":"usage.cards.0.unit"},"value":{"$data":"usage.cards.0.value"},"values":{"$data":"usage.cards.0.values"},"hideWhenEmpty":true,"emptyText":"내일 첫 값이 나와요"}`,
		"area ranges": `{"type":"area","labels":{"$data":"usage.trend.labels"},"series":{"$data":"usage.trend.series"},"ranges":{"$data":"usage.trend.ranges"},"emptyText":"내일부터 추이를 그려요"}`,
	}
	for name, b := range ok {
		if _, err := Validate(scr(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"not text":    `{"type":"spark","label":"x","value":1,"values":[1],"emptyText":true}`,
		"too long":    `{"type":"area","labels":[],"series":[],"emptyText":"` + strings.Repeat("가", 2001) + `"}`,
		"on bars":     `{"type":"bars","items":[],"emptyText":"x"}`,
		"on stat":     `{"type":"stat","label":"x","value":1,"emptyText":"x"}`,
		"on gauge":    `{"type":"gauge","label":"x","value":1,"max":2,"emptyText":"x"}`,
		"data better": `{"type":"spark","label":"x","value":1,"values":[1],"better":{"$data":"usage.cards.0.better"}}`,
		"null text":   `{"type":"line","labels":[],"series":[],"emptyText":null}`,
	}
	for name, b := range bad {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s: must not pass", name)
		}
	}
}

// The first day of a tracker: a null value or a missing trend is what emptyText is for, so the person sees no shape warning.
func TestChartEmptyTextFirstDayWarnsNobody(t *testing.T) {
	spec := json.RawMessage(`{"version":1,"id":"usage","title":"t","blocks":[
		{"type":"spark","label":"어제 설치","value":{"$data":"usage.installs.value"},"values":{"$data":"usage.installs.values"},"emptyText":"내일 첫 값이 나와요"},
		{"type":"area","labels":{"$data":"usage.trend.labels"},"series":{"$data":"usage.trend.series"},"emptyText":"내일부터 추이를 그려요"}]}`)
	for name, b := range map[string]string{
		"null value":   `{"installs":{"value":null,"values":[]},"trend":{"labels":[],"series":[]}}`,
		"no trend yet": `{"installs":{"value":null,"values":[null]},"trend":{}}`,
	} {
		for _, x := range DataWarnings([]json.RawMessage{spec}, "usage", []byte(b)) {
			if !x.AgentOnly {
				t.Errorf("%s warned the person: %v", name, x)
			}
		}
	}
	plain := json.RawMessage(`{"version":1,"id":"usage","title":"t","blocks":[{"type":"spark","label":"x","value":{"$data":"usage.installs.value"},"values":{"$data":"usage.installs.values"}}]}`)
	if w := DataWarnings([]json.RawMessage{plain}, "usage", []byte(`{"installs":{"value":null,"values":[]}}`)); len(w) == 0 || w[0].AgentOnly {
		t.Errorf("a null value without emptyText must still warn the person: %v", w)
	}
	if w := DataWarnings([]json.RawMessage{spec}, "usage", []byte(`{"installs":{"value":"12","values":[]},"trend":{"labels":[],"series":[]}}`)); len(w) == 0 || w[0].AgentOnly {
		t.Errorf("a wrong kind must still warn the person: %v", w)
	}
}

package uicatalog

import (
	"encoding/json"
	"testing"
)

func TestValidateFilledProps(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + b + `]}`)
	}
	ok := map[string]string{
		"hide when filled": `{"type":"list","hideWhenFilled":"reading.rules","items":[{"title":"자동 추천 켜기","link":{"to":"reading-auto","as":"sheet"}}]}`,
		"show when filled": `{"type":"list","hideWhenEmpty":true,"showWhenFilled":"reading.rules","emptyText":"찾고 있어요","items":{"$data":"reading.picks"}}`,
		"deep path":        `{"type":"list","hideWhenFilled":"reading.topics.0.picks","items":[]}`,
		"sent text":        `{"type":"button","label":"끄기","say":"꺼 줘","quiet":true,"undo":"켜 줘","sentText":"자동 추천을 껐어요"}`,
		"small pill":       `{"type":"button","label":"✦ 비슷한 글 자동 추천 켜기","size":"small","note":"하루 한 번, 새로 저장한 글이 있을 때만 찾아요","open":"reading-auto","as":"sheet","hideWhenFilled":"reading.rules"}`,
		"normal size":      `{"type":"button","label":"켜기","size":"normal","say":"켜 줘"}`,
		"note at limit":    `{"type":"button","label":"켜기","note":"가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가","say":"켜 줘"}`,
	}
	for name, b := range ok {
		if _, err := Validate(scr(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]string{
		"filled bundle only": `{"type":"list","hideWhenFilled":"reading","items":[]}`,
		"filled bad bundle":  `{"type":"list","hideWhenFilled":"Reading.rules","items":[]}`,
		"filled empty key":   `{"type":"list","hideWhenFilled":"reading..rules","items":[]}`,
		"filled space":       `{"type":"list","showWhenFilled":"reading.my rules","items":[]}`,
		"filled bool":        `{"type":"list","showWhenFilled":true,"items":[]}`,
		"sent no quiet":      `{"type":"button","label":"끄기","say":"꺼 줘","sentText":"껐어요"}`,
		"sent long":          `{"type":"button","label":"끄기","say":"꺼 줘","quiet":true,"undo":"켜 줘","sentText":"가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가"}`,
		"sent newline":       `{"type":"button","label":"끄기","say":"꺼 줘","quiet":true,"undo":"켜 줘","sentText":"껐어요\n다시"}`,
		"sent empty":         `{"type":"button","label":"끄기","say":"꺼 줘","quiet":true,"undo":"켜 줘","sentText":""}`,
		"size unknown":       `{"type":"button","label":"켜기","size":"tiny","say":"켜 줘"}`,
		"note empty":         `{"type":"button","label":"켜기","note":"","say":"켜 줘"}`,
		"note newline":       `{"type":"button","label":"켜기","note":"하루 한 번\n저장할 때만","say":"켜 줘"}`,
		"note long":          `{"type":"button","label":"켜기","note":"가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가가","say":"켜 줘"}`,
	}
	for name, b := range bad {
		if _, err := Validate(scr(b)); err == nil {
			t.Errorf("%s: must not pass", name)
		}
	}
}

// The reading tab whose turn-on row is part of the screen: the old auto list is left alone and nothing warns the person.
func TestReadingEntryRowOldBundles(t *testing.T) {
	spec := json.RawMessage(`{"version":1,"id":"reading","title":"읽을거리","blocks":[
		{"type":"pick","label":"주제","items":{"$data":"reading.topics"}},
		{"type":"list","title":"추천 글","hideWhenEmpty":true,"showWhenFilled":"reading.rules","emptyText":"찾고 있어요","items":{"$data":"reading.picks"},
			"link":{"title":"자동 추천","sheet":[{"type":"keyvalue","hideWhenEmpty":true,"items":{"$data":"reading.rules"}}]}},
		{"type":"list","title":"저장한 글","items":{"$data":"reading.saved"}},
		{"type":"list","hideWhenFilled":"reading.rules","items":[{"title":"자동 추천 켜기","link":{"to":"reading-auto","as":"sheet"}}]},
		{"type":"list","title":"읽은 글","hideWhenEmpty":true,"items":{"$data":"reading.read"}}]}`)
	if _, err := Validate(spec); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]string{
		"342 auto row": `{"picks":[],"saved":[{"title":"a"}],"read":[],"rules":[],"topics":[],"auto":[{"title":"자동 추천 켜기","link":{"to":"reading-auto","as":"sheet"}}]}`,
		"empty auto":   `{"picks":[],"saved":[{"title":"a"}],"read":[],"topics":[],"auto":[]}`,
		"on, no picks": `{"picks":[],"saved":[],"read":[],"topics":[],"rules":[{"label":"추천 방식","value":"저장한 글과 비슷한 글"}]}`,
	} {
		for _, x := range DataWarnings([]json.RawMessage{spec}, "reading", []byte(b)) {
			if !x.AgentOnly {
				t.Errorf("%s warned the person: %v", name, x)
			}
			if x.Path == "reading.auto" {
				t.Errorf("%s: nothing reads auto any more: %v", name, x)
			}
		}
	}
}

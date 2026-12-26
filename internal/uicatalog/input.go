package uicatalog

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

var inputTo = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}\.[A-Za-z0-9_-]{1,64}$`)

// Inputs lists the lists ("bundle.list") the input parts of a spec write to.
func Inputs(raw json.RawMessage) (to []string) {
	var s struct {
		Blocks []struct {
			Type string `json:"type"`
			To   string `json:"to"`
		} `json:"blocks"`
	}
	json.Unmarshal(raw, &s)
	for _, b := range s.Blocks {
		if b.Type == "input" && b.To != "" {
			to = append(to, b.To)
		}
	}
	return to
}

// checkInput checks that each input writes to a list a list part on this screen draws, one input per list.
func checkInput(blocks []json.RawMessage) error {
	var lists, seen []string
	for _, b := range blocks {
		var x struct {
			Type  string `json:"type"`
			Items struct {
				Data string `json:"$data"`
			} `json:"items"`
		}
		if json.Unmarshal(b, &x) == nil && x.Type == "list" && x.Items.Data != "" {
			lists = append(lists, x.Items.Data)
		}
	}
	for i, b := range blocks {
		var x struct{ Type, To string }
		if json.Unmarshal(b, &x) != nil || x.Type != "input" {
			continue
		}
		switch {
		case !inputTo.MatchString(x.To) || x.To[:min(5, len(x.To))] == "deck.":
			return fmt.Errorf("blocks[%d]: input.to 는 묶음 이름.목록 이름(예: memo.items)이어야 한다", i)
		case !slices.Contains(lists, x.To):
			return fmt.Errorf("blocks[%d]: input.to 의 %q 를 읽는 list 가 이 화면에 없다. {\"type\": \"list\", \"items\": {\"$data\": %q}} 를 아래에 둔다", i, x.To, x.To)
		case slices.Contains(seen, x.To):
			return fmt.Errorf("blocks[%d]: %q 에 적는 input 이 둘이다", i, x.To)
		}
		seen = append(seen, x.To)
	}
	return nil
}

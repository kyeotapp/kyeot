package uicatalog

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var notesPath = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}\.[A-Za-z0-9_-]{1,64}$`)

type notesBlock struct {
	Type   string          `json:"type"`
	Notes  bool            `json:"notes"`
	Remove json.RawMessage `json:"remove"`
	Items  json.RawMessage `json:"items"`
}

func (b notesBlock) path() string {
	var ref struct {
		Data string `json:"$data"`
	}
	json.Unmarshal(b.Items, &ref)
	return ref.Data
}

// NoteLists names the lists ("bundle.list") of a spec that the user keeps notes in.
func NoteLists(raw json.RawMessage) (paths []string) {
	var s struct {
		Blocks []json.RawMessage `json:"blocks"`
	}
	json.Unmarshal(raw, &s)
	for _, raw := range s.Blocks {
		var b notesBlock
		if json.Unmarshal(raw, &b) == nil && b.Type == "list" && b.Notes {
			paths = append(paths, b.path())
		}
	}
	return paths
}

// checkNotes checks that a notes list reads one list of a bundle, sends the agent no delete message, and is the only one on the screen:
// the screen's new-note button writes to it.
func checkNotes(blocks []json.RawMessage) error {
	var seen []string
	for i, raw := range blocks {
		var b notesBlock
		if json.Unmarshal(raw, &b) != nil || b.Type != "list" || !b.Notes {
			continue
		}
		p := b.path()
		switch {
		case !notesPath.MatchString(p) || strings.HasPrefix(p, "deck."):
			return fmt.Errorf("blocks[%d]: list.notes 는 items 가 {\"$data\": \"묶음.목록\"}(예: memo.items)일 때만 쓴다", i)
		case b.Remove != nil:
			return fmt.Errorf("blocks[%d]: list.notes 와 remove 는 함께 못 쓴다. 지우기는 서버가 바로 저장한다", i)
		case len(seen) > 0 && !slices.Contains(seen, p):
			return fmt.Errorf("blocks[%d]: list.notes 는 한 화면에 하나만 둔다", i)
		case len(seen) > 0:
			return fmt.Errorf("blocks[%d]: %q 를 읽는 list.notes 가 둘이다", i, p)
		}
		seen = append(seen, p)
	}
	return nil
}

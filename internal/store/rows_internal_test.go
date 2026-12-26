package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestTypedRowOpensTheFirstAddress(t *testing.T) {
	var r struct {
		Title, Subtitle string
		Link            struct{ Sheet []struct{ Type, URL string } }
	}
	json.Unmarshal(TypedRow("읽을 것 https://www.example.com/a?b=1.", nil), &r)
	if r.Title != "읽을 것 https://www.example.com/a?b=1." || r.Subtitle != "example.com" || len(r.Link.Sheet) != 1 || r.Link.Sheet[0].URL != "https://www.example.com/a?b=1" {
		t.Fatalf("%+v", r)
	}
	if got := string(TypedRow("just text", map[string]any{"title": "old", "id": "7", "own": "id:7"})); got != `{"id":"7","title":"just text"}` {
		t.Fatalf("an edit keeps the agent's other fields: %s", got)
	}
}

func TestTypedRowKeepsARichSheet(t *testing.T) {
	const at = `https://e.example/a`
	rich := decode(json.RawMessage(`{"title":"A","link":{"sheet":[{"type":"text","text":"summary"},{"type":"link","title":"x","url":"` + at + `"}]}}`)).(map[string]any)
	plain := decode(json.RawMessage(`{"title":"A","link":{"sheet":[{"type":"link","title":"x","url":"` + at + `"}]}}`)).(map[string]any)
	for name, c := range map[string]struct {
		base       map[string]any
		text       string
		rich, link bool
	}{
		"same address":      {rich, "B\n" + at, true, true},
		"no address":        {rich, "B", true, true},
		"another address":   {rich, "B https://e.example/b", false, true},
		"plain link erased": {plain, "B", false, false},
	} {
		got := string(TypedRow(c.text, c.base))
		if strings.Contains(got, "summary") != c.rich || strings.Contains(got, `"link"`) != c.link {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestUserRowLimits(t *testing.T) {
	s, _ := openFile(t)
	agent := markAgent(t, s)
	row := json.RawMessage(`{"title":"x"}`)
	for i := range MaxTypedRows {
		if err := s.SetUserRow(Owner, agent, "memo", "items", fmt.Sprintf("note:%08d", i), "x", row, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetUserRow(Owner, agent, "memo", "items", "note:one-more", "x", row, false); !errors.Is(err, ErrTooManyRows) {
		t.Fatalf("over the limit: %v", err)
	}
	if err := s.SetUserRow(Owner, agent, "memo", "items", "note:00000000", "x", row, false); err != nil {
		t.Fatalf("an edit at the limit: %v", err)
	}
	if err := s.SetUserRow(Owner, agent, "memo", "big", "note:00000000", strings.Repeat("x", MaxTypedBytes+1), row, false); !errors.Is(err, ErrTooManyRows) {
		t.Fatalf("too much text: %v", err)
	}
	for i := range MaxDeletedRows + 5 {
		if err := s.SetUserRow(Owner, agent, "memo", "items", fmt.Sprintf("title:%d", i), "", nil, false); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.UserRows(agent)
	if err != nil || len(all["memo"]) != MaxTypedRows+MaxDeletedRows {
		t.Fatalf("%d rows, %v", len(all["memo"]), err)
	}
}

package store

import (
	"encoding/json"
	"errors"
	"fmt"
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

func TestUserRowLimits(t *testing.T) {
	s, _ := openFile(t)
	agent := markAgent(t, s)
	row := json.RawMessage(`{"title":"x"}`)
	for i := range MaxTypedRows {
		if err := s.SetUserRow(Owner, agent, "memo", "items", fmt.Sprintf("note:%08d", i), row); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetUserRow(Owner, agent, "memo", "items", "note:one-more", row); !errors.Is(err, ErrTooManyRows) {
		t.Fatalf("over the limit: %v", err)
	}
	if err := s.SetUserRow(Owner, agent, "memo", "items", "note:00000000", row); err != nil {
		t.Fatalf("an edit at the limit: %v", err)
	}
	for i := range MaxDeletedRows + 5 {
		if err := s.SetUserRow(Owner, agent, "memo", "items", fmt.Sprintf("title:%d", i), nil); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.UserRows(agent)
	if err != nil || len(all["memo"]) != MaxTypedRows+MaxDeletedRows {
		t.Fatalf("%d rows, %v", len(all["memo"]), err)
	}
}

package store

import (
	"encoding/json"
	"testing"
)

const readingBundle = `{"saved":[{"title":"A","link":{"title":"A","sheet":[{"type":"text","text":"a"},{"type":"link","title":"원문","url":"https://a.example/x?q=1&r=2"}]}},{"title":"B","link":"https://b.example"}],"read":[{"title":"C"}],"archive":[{"title":"C"}],"topics":[{"key":"all","label":"전체"},{"key":"ai","saved":[{"title":"A","link":{"sheet":[{"type":"link","url":"https://a.example/x?q=1&r=2"}]}}],"read":[]}],"n":1.50}`

func TestRowKey(t *testing.T) {
	for _, c := range []struct{ row, want string }{
		{`{"title":"A","link":{"sheet":[{"type":"text"},{"type":"link","url":"u1"}]}}`, "u1"},
		{`{"title":"A","link":"u2"}`, "u2"},
		{`{"title":"A","link":{"url":"u3"}}`, "u3"},
		{`{"title":"A","url":"u4"}`, "u4"},
		{`{"title":"A","link":{"to":"screen"}}`, "title:A"},
		{`{"subtitle":"x"}`, ""},
		{`"text"`, ""},
	} {
		var v any
		json.Unmarshal([]byte(c.row), &v)
		if got := RowKey(v); got != c.want {
			t.Errorf("%s: %q, want %q", c.row, got, c.want)
		}
	}
}

func TestApplyMarks(t *testing.T) {
	read := Mark{Key: "https://a.example/x?q=1&r=2", To: "read", Among: []string{"saved", "read"}}
	got := string(ApplyMarks(json.RawMessage(readingBundle), []Mark{read}))
	want := `{"archive":[{"title":"C"}],"n":1.50,"read":[{"link":{"sheet":[{"text":"a","type":"text"},{"title":"원문","type":"link","url":"https://a.example/x?q=1&r=2"}],"title":"A"},"title":"A"},{"title":"C"}],"saved":[{"link":"https://b.example","title":"B"}],"topics":[{"key":"all","label":"전체"},{"key":"ai","read":[{"link":{"sheet":[{"type":"link","url":"https://a.example/x?q=1&r=2"}]},"title":"A"}],"saved":[]}]}`
	if got != want {
		t.Fatalf("read moves the row in every copy, numbers and & stay as written\n got %s\nwant %s", got, want)
	}

	back := Mark{Key: "title:C", To: "saved", Among: []string{"saved", "read"}}
	got = string(ApplyMarks(json.RawMessage(readingBundle), []Mark{back}))
	if want := `{"archive":[{"title":"C"}],"n":1.50,"read":[],"saved":[{"title":"C"},{"link":{"sheet":[{"text":"a","type":"text"},{"title":"원문","type":"link","url":"https://a.example/x?q=1&r=2"}],"title":"A"},"title":"A"},{"link":"https://b.example","title":"B"}],"topics":[{"key":"all","label":"전체"},{"key":"ai","read":[],"saved":[{"link":{"sheet":[{"type":"link","url":"https://a.example/x?q=1&r=2"}]},"title":"A"}]}]}`; got != want {
		t.Fatalf("back to saved goes to the front, archive is not among\n got %s\nwant %s", got, want)
	}

	drop := Mark{Key: "https://b.example", Among: []string{"saved", "read", "archive"}}
	got = string(ApplyMarks(json.RawMessage(readingBundle), []Mark{drop}))
	var v struct{ Saved []any }
	json.Unmarshal([]byte(got), &v)
	if len(v.Saved) != 1 {
		t.Fatalf("drop removes the row: %s", got)
	}

	if got := ApplyMarks(json.RawMessage(readingBundle), []Mark{{Key: "nothing", To: "read", Among: []string{"saved"}}}); len(got) == 0 {
		t.Fatal("a mark for a missing row changes nothing")
	}
	same := `{"saved":[{"title":"T","subtitle":"1"},{"title":"T","subtitle":"2"}],"read":[{"title":"T","subtitle":"1"}]}`
	if got := string(ApplyMarks(json.RawMessage(same), []Mark{{Key: "title:T", To: "read", Among: []string{"saved"}}})); got != `{"read":[{"subtitle":"1","title":"T"},{"subtitle":"2","title":"T"}],"saved":[]}` {
		t.Fatalf("rows sharing a key all move, a copy already in to is not doubled: %s", got)
	}
	if got := string(ApplyMarks(json.RawMessage(`{"saved":[{"title":"T"}],"read":"x"}`), []Mark{{Key: "title:T", To: "read", Among: []string{"saved"}}})); got != `{"read":"x","saved":[{"title":"T"}]}` {
		t.Fatalf("to that is not a list leaves the row where it is: %s", got)
	}
	if got := string(ApplyMarks(json.RawMessage(`not json`), []Mark{read})); got != "not json" {
		t.Fatalf("bad json comes back unchanged: %s", got)
	}
	if got := string(ApplyMarks(json.RawMessage(readingBundle), nil)); got != readingBundle {
		t.Fatal("no marks: the bytes as stored")
	}
}

func TestMarksOverData(t *testing.T) {
	s, _ := openFile(t)
	agent := markAgent(t, s)
	if err := s.PutData(agent, "reading", json.RawMessage(readingBundle), nil); err != nil {
		t.Fatal(err)
	}
	key := "https://a.example/x?q=1&r=2"
	if prev, err := s.SetMark(Owner, agent, "reading", key, &Mark{Key: key, To: "read", Among: []string{"saved", "read"}}); err != nil || prev != nil {
		t.Fatal(prev, err)
	}
	firstIn := func(list string) string {
		d, err := s.Data(agent)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string][]any
		json.Unmarshal(d["reading"].Value, &v)
		if len(v[list]) == 0 {
			return ""
		}
		return RowKey(v[list][0])
	}
	if firstIn("read") != key {
		t.Fatal("marked row shows first in read")
	}
	if err := s.PutData(agent, "reading", json.RawMessage(readingBundle), nil); err != nil {
		t.Fatal(err)
	}
	if firstIn("read") != key {
		t.Fatal("the agent's next put keeps the mark")
	}
	if prev, err := s.SetMark(Owner, agent, "reading", key, nil); err != nil || prev == nil || prev.To != "read" || len(prev.Among) != 2 {
		t.Fatal("clearing returns the mark it replaced", prev, err)
	}
	if firstIn("saved") != key {
		t.Fatal("cleared mark: the row is back where the agent put it")
	}
	s.SetMark(Owner, agent, "reading", key, &Mark{Key: key, To: "read", Among: []string{"saved", "read"}})
	if err := s.RemoveData(agent, "reading"); err != nil {
		t.Fatal(err)
	}
	s.PutData(agent, "reading", json.RawMessage(readingBundle), nil)
	if firstIn("saved") != key {
		t.Fatal("removing the bundle forgets its marks")
	}
}

func TestMarksKeepNewest(t *testing.T) {
	s, _ := openFile(t)
	agent := markAgent(t, s)
	for i := range MaxMarks + 3 {
		k := string(rune('a'+i%26)) + string(rune(i))
		s.SetMark(Owner, agent, "reading", k, &Mark{Key: k, To: "read", Among: []string{"saved"}})
	}
	var n int
	s.db.QueryRow(`SELECT count(*) FROM list_marks`).Scan(&n)
	if n != MaxMarks {
		t.Fatalf("%d marks kept, want %d", n, MaxMarks)
	}
}

func TestSettleMarks(t *testing.T) {
	s, _ := openFile(t)
	agent := markAgent(t, s)
	a, b := `{"link":"https://a.example/"}`, `{"link":"https://b.example/"}`
	put := func(v string) string { return `{"saved":[` + v + `],"read":[]}` }
	settle := func(before, next string) map[string]Mark {
		t.Helper()
		all, _ := s.Marks(agent)
		if err := s.SettleMarks(agent, "reading", json.RawMessage(before), json.RawMessage(next), all["reading"]); err != nil {
			t.Fatal(err)
		}
		all, _ = s.Marks(agent)
		out := map[string]Mark{}
		for _, m := range all["reading"] {
			out[m.Key] = m
		}
		return out
	}
	drop := func(k string) { s.SetMark(Owner, agent, "reading", k, &Mark{Key: k, Among: []string{"saved", "read"}}) }
	drop("https://a.example/")
	if _, ok := settle(put(b), put(a+","+b))["https://a.example/"]; ok {
		t.Fatal("a row new to the agent's copy is saved again: the drop goes")
	}
	drop("https://b.example/")
	if _, ok := settle(put(a), put(a))["https://b.example/"]; ok {
		t.Fatal("a row no longer in the bundle leaves no mark behind")
	}
	s.SetMark(Owner, agent, "reading", "https://a.example/", &Mark{Key: "https://a.example/", To: "read", Among: []string{"saved", "read"}})
	if _, ok := settle(put(a), `{"saved":[],"read":[`+a+`]}`)["https://a.example/"]; !ok {
		t.Fatal("the agent moving the row itself keeps the move")
	}
}

func markAgent(t *testing.T, s *Store) string {
	t.Helper()
	ag, _, err := s.CreateAgent(Owner, "Agent A")
	if err != nil {
		t.Fatal(err)
	}
	return ag.ID
}

func TestKeepMoved(t *testing.T) {
	a, b := `{"link":"https://a.example/","n":1.50}`, `{"link":"https://b.example/"}`
	moved := Mark{Key: "https://a.example/", To: "saved", Among: []string{"picks"}}
	stored := `{"picks":[` + a + `],"saved":[` + b + `],"other":[` + a + `],"topics":[{"key":"ai","picks":[` + a + `],"saved":[]},{"key":"dev","picks":[],"saved":[]}]}`
	seen := moved
	seen.Seen = true
	drop := Mark{Key: moved.Key, Among: []string{"picks", "saved"}}
	for _, c := range []struct {
		name, next, want string
		mark             Mark
	}{
		{"picks replaced from an old copy: back where it was, topic copy too, topics matched by key",
			`{"picks":[],"saved":[` + b + `],"topics":[{"key":"dev","picks":[],"saved":[]},{"key":"ai","picks":[],"saved":[]}]}`,
			`{"picks":[` + a + `],"saved":[` + b + `],"topics":[{"key":"dev","picks":[],"saved":[]},{"key":"ai","picks":[` + a + `],"saved":[]}]}`, moved},
		{"picks left out altogether", `{"saved":[]}`, `{"picks":[` + a + `],"saved":[]}`, moved},
		{"still in picks", `{"picks":[` + a + `],"saved":[]}`, `{"picks":[` + a + `],"saved":[]}`, moved},
		{"the agent put it in another list", `{"picks":[],"saved":[],"read":[` + a + `]}`, `{"picks":[],"saved":[],"read":[` + a + `]}`, moved},
		{"a copy in a list the mark does not touch, there all along", `{"picks":[],"other":[` + a + `]}`, `{"other":[` + a + `],"picks":[` + a + `]}`, moved},
		{"left out after reading it", `{"picks":[],"saved":[]}`, `{"picks":[],"saved":[]}`, seen},
		{"dropped by the user", `{"picks":[],"saved":[]}`, `{"picks":[],"saved":[]}`, drop},
		{"picks is not a list", `{"picks":"x","saved":[]}`, `{"picks":"x","saved":[]}`, moved},
	} {
		got, n := KeepMoved(json.RawMessage(stored), json.RawMessage(c.next), []Mark{c.mark})
		if string(got) != c.want || (n > 0) != (c.next != c.want) {
			t.Errorf("%s (%d)\n got %s\nwant %s", c.name, n, got, c.want)
		}
	}
}

// A pick that is already saved does not show twice: the saved copy stands.
func TestApplyMarksKeepsOneCopyPerAddress(t *testing.T) {
	v := json.RawMessage(`{"picks":[{"link":"https://a.example/","reason":"r"}],"saved":[{"link":"https://b.example/"},{"link":"https://a.example/","title":"A"},{"link":"https://a.example/","title":"A"}]}`)
	got := string(ApplyMarks(v, []Mark{{Key: "https://a.example/", To: "saved", Among: []string{"picks"}}}))
	if want := `{"picks":[],"saved":[{"link":"https://a.example/","title":"A"},{"link":"https://b.example/"}]}`; got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

// Saved, then read, before the agent wrote the save down: the row goes to archive, not back to picks. Undoing the second move leaves the first.
func TestMarkAfterMark(t *testing.T) {
	s, _ := openFile(t)
	agent := markAgent(t, s)
	if err := s.PutData(agent, "reading", json.RawMessage(`{"picks":[{"title":"A"}],"saved":[],"archive":[]}`), nil); err != nil {
		t.Fatal(err)
	}
	set := func(to string, among ...string) *Mark {
		t.Helper()
		prev, err := s.SetMark(Owner, agent, "reading", "title:A", &Mark{Key: "title:A", To: to, Among: among})
		if err != nil {
			t.Fatal(err)
		}
		return prev
	}
	check := func(want string) {
		t.Helper()
		d, err := s.Data(agent)
		if err != nil || string(d["reading"].Value) != want {
			t.Fatalf("got %s %v\nwant %s", d["reading"].Value, err, want)
		}
	}
	set("saved", "picks")
	prev := set("archive", "saved", "read")
	check(`{"archive":[{"title":"A"}],"picks":[],"saved":[]}`)
	set(prev.To, prev.Among...)
	check(`{"archive":[],"picks":[],"saved":[{"title":"A"}]}`)
}

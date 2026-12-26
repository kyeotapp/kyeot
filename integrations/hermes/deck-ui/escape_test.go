package deckui

import (
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// What an agent reads is copied as written, so < > & must never come out as the JSON escapes \u003c \u003e \u0026:
// `"id": "\u003cscreen id\u003e"` is a screen id nobody has. Every page and card is checked, for the websocket and for the bridge.
func TestNoPageShowsHTMLEscapes(t *testing.T) {
	const base = "http://" + defaultAddr
	texts := map[string]string{}
	keep := func(name, text string, err error) {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		texts[name] = text
	}
	for _, n := range guide.Pages() {
		text, err := guide.Page(n, guide.WS)
		keep("ws page "+n, text, err)
	}
	for _, n := range append(guide.Pages(), OwnPages()...) {
		text, err := Page(n, base)
		keep("bridge page "+n, text, err)
	}
	for name, d := range map[string]guide.Dialect{"ws": guide.WS, "bridge": Bridge(base)} {
		for _, c := range guide.Components(uicatalog.Raw) {
			text, err := guide.ComponentCard(uicatalog.Raw, c, d)
			keep(name+" component "+c, text, err)
		}
		for _, tpl := range uicatalog.Templates() {
			text, err := guide.TemplateCard(tpl.ID, d)
			keep(name+" template "+tpl.ID, text, err)
		}
	}
	skill, err := Generated()
	keep("SKILL.md", string(skill), err)
	if len(texts) < 150 {
		t.Fatalf("only %d texts checked", len(texts))
	}
	placeholders := 0
	for name, text := range texts {
		for _, bad := range []string{`\u003c`, `\u003e`, `\u0026`, `\u003C`, `\u003E`} {
			if i := strings.Index(text, bad); i >= 0 {
				t.Errorf("%s holds %s: %q", name, bad, text[max(0, i-40):min(len(text), i+40)])
			}
		}
		placeholders += strings.Count(text, `"<`)
	}
	if placeholders == 0 {
		t.Error(`no quoted <placeholder> in any text: this test no longer reaches guide.Quote`)
	}
	if got := guide.Quote("<a> & b"); got != `"<a> & b"` {
		t.Errorf("Quote: %s", got)
	}
}

// A GET with several query values sends all of them, and one without any is a plain curl.
func TestGetCallKeepsEveryQueryValue(t *testing.T) {
	Forms["x.find"] = Form{Method: "GET", Path: "/x/find", Query: []string{"q", "in", "limit"}}
	defer delete(Forms, "x.find")
	d := Bridge("http://" + defaultAddr)
	call := guide.Call{Action: guide.Action{Name: "x.find"}, Args: []guide.Arg{{Key: "q", Value: `oat "milk"`}, {Key: "limit", Value: "3"}}}
	lines, err := d.Call(call)
	want := `curl -s -G http://127.0.0.1:7701/x/find --data-urlencode "q=oat \"milk\"" --data-urlencode "limit=3"`
	if err != nil || len(lines) != 3 || lines[1] != want {
		t.Errorf("got %q %v\nwant %q", lines, err, want)
	}
	call.Args = nil
	if lines, _ := d.Call(call); len(lines) != 3 || lines[1] != "curl -s http://127.0.0.1:7701/x/find" {
		t.Errorf("without query values: %q", lines)
	}
}

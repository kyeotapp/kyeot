package guidelint_test

import (
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/guide/guidelint"
)

const startPage = `# Start

| The user wants | Read |
|---|---|
| a to-do list | → guide/todo |
| to take a screen off | → guide/remove |
`

// goodPage passes every check. Each case below breaks one thing in a copy of it.
const goodPage = `# To-do list

Use this page when: the user wants a list of things to do.
Not for: a list the user writes in → guide/remove.

## Steps

1. **Upload the bundle.** The whole value goes up each time.
   ` + "```call data.put name=todos" + `
   { "items": [ { "id": "a1", "title": "Buy milk" } ] }
   ` + "```" + `
2. **Upload the screen.** Do not repeat the title in a heading.
   ` + "```call ui.put place=tab" + `
   { "version": 1, "id": "todos", "title": "To do", "icon": "checklist",
     "blocks": [ { "type": "list", "items": { "$data": "todos.items" } } ] }
   ` + "```" + `

A screen holds up to 60 blocks and a spec up to 64KB.

## Rules

| Rule | Why |
|---|---|
| Never invent an id for a row | The app matches rows by id |

## Next

| If | Read |
|---|---|
| The user wants it gone | → guide/remove |
`

const removePage = `# Remove

Use this page when: the user wants a screen gone.
Not for: a to-do list → guide/todo.

## Reference

` + "```call ui.remove id=todos" + `
` + "```" + `

## Rules

| Rule | Why |
|---|---|
| Ask before removing | It cannot be undone |

## Next

| If | Read |
|---|---|
| The user wants a list | → guide/todo |
`

func docs(todo string, more ...guidelint.Doc) []guidelint.Doc {
	return append([]guidelint.Doc{
		{Path: "start.md", Name: "start", Kind: guidelint.Start, Text: startPage},
		{Path: "todo.md", Name: "todo", Kind: guidelint.Page, Text: todo},
		{Path: "remove.md", Name: "remove", Kind: guidelint.Page, Text: removePage},
	}, more...)
}

// problems of the fixture set, without "no page shows action X": the fixture is three pages, not the whole guide.
func check(d []guidelint.Doc) []guidelint.Problem {
	var out []guidelint.Problem
	for _, p := range guidelint.Check(d, guidelint.Options{Dialects: []guide.Dialect{guide.WS}}) {
		if !strings.Contains(p.Msg, "no page shows") {
			out = append(out, p)
		}
	}
	return out
}

func TestGoodPagesPass(t *testing.T) {
	for _, p := range check(docs(goodPage)) {
		t.Errorf("%s", p)
	}
}

// Each broken copy must draw its problem, in the right file, with a message that says what to do.
func TestEachCheckCatchesItsMistake(t *testing.T) {
	swap := func(old, new string) string {
		if !strings.Contains(goodPage, old) {
			t.Fatalf("the fixture no longer contains %q", old)
		}
		return strings.Replace(goodPage, old, new, 1)
	}
	note := func(kind guidelint.Kind, name, text string) []guidelint.Doc {
		return docs(goodPage, guidelint.Doc{Path: name + ".md", Name: name, Kind: kind, Text: text})
	}
	for name, c := range map[string]struct {
		docs []guidelint.Doc
		want string // part of the message
		line int    // 0: any
	}{
		"too long":                      {docs(goodPage + strings.Repeat("\nfiller line of prose.", 300)), "holds at most 6000", 1},
		"no title":                      {docs(swap("# To-do list\n", "To-do list\n")), "starts with its title", 1},
		"no use-when":                   {docs(swap("Use this page when: the user wants a list of things to do.\n", "")), "Use this page when", 0},
		"no not-for":                    {docs(swap("Not for: a list the user writes in → guide/remove.\n", "")), "Not for", 0},
		"not-for without link":          {docs(swap("writes in → guide/remove.", "writes in.")), "names no page", 4},
		"no steps":                      {docs(swap("## Steps", "## How")), "## Steps", 0},
		"no rules":                      {docs(swap("## Rules", "## Notes")), "## Rules", 0},
		"no next":                       {docs(swap("## Next", "## After")), "## Next", 0},
		"next row without link":         {docs(swap("| The user wants it gone | → guide/remove |", "| The user wants it gone | the remove page |")), "names no page", 0},
		"rule without reason":           {docs(swap("| The app matches rows by id |", "| |")), "without its reason", 0},
		"imperative in prose":           {docs(swap("A screen holds up to", "You must remember that a screen holds up to")), `"must" outside`, 18},
		"adapter word":                  {docs(swap("The whole value goes up each time.", "Send it with curl.")), `"curl" belongs to one adapter`, 8},
		"dead link":                     {docs(swap("| → guide/remove |\n", "| → guide/nowhere |\n")), "guide/nowhere leads nowhere", 0},
		"dead component link":           {docs(swap("The whole value goes up each time.", "See → guide/component/nope.")), "guide/component/nope leads nowhere", 8},
		"unknown action":                {docs(swap("```call data.put name=todos", "```call data.push name=todos")), "data.push", 9},
		"unknown scalar":                {docs(swap("```call ui.put place=tab", "```call ui.put where=tab")), "where", 13},
		"missing scalar":                {docs(swap("```call data.put name=todos", "```call data.put")), "name", 9},
		"rejected spec":                 {docs(swap(`"type": "list", "items"`, `"type": "list", "colour": "red", "items"`)), "the server rejects this example", 13},
		"bundle does not fit":           {docs(swap(`{ "items": [ { "id": "a1", "title": "Buy milk" } ] }`, `{ "rows": [ { "id": "a1" } ] }`)), "does not fit the spec", 9},
		"wrong block limit":             {docs(swap("up to 60 blocks", "up to 50 blocks")), "limits.maxBlocks is 60", 18},
		"wrong size limit":              {docs(swap("a spec up to 64KB", "a spec up to 32KB")), "limits.maxSpecBytes", 18},
		"topic away from home":          {docs(swap("The whole value goes up each time.", "The bundle is replaced whole.")), "home is the page data", 8},
		"hermes topic":                  {docs(swap("The whole value goes up each time.", "Make a cron job for it.")), "Hermes page routines", 8},
		"warns without warning":         {docs(swap("```call ui.put place=tab", "```json spec warns")), "tagged `warns`", 13},
		"unknown tag":                   {docs(swap("```call ui.put place=tab", "```json screen")), `unknown example tag "screen"`, 13},
		"call in a card":                {note(guidelint.ComponentNote, "list", "Rows.\n\n```call ui.list\n```\n"), "a card holds no call", 3},
		"note for no component":         {note(guidelint.ComponentNote, "nope", "Text.\n"), "no component", 1},
		"note for no template":          {note(guidelint.TemplateNote, "nope", "Text.\n"), "no template", 1},
		"template bundle does not fill": {note(guidelint.TemplateNote, "revenue", "```json bundle=revenue\n{ \"total\": 1 }\n```\n"), "does not fill the template `revenue`", 1},
		"deck token in a general page":  {docs(swap("The whole value goes up each time.", "Call {DECK}/ui for it.")), `"{DECK}" belongs to one adapter`, 8},
		"icon not in the catalog":       {docs(goodPage, guidelint.Doc{Path: "icons.md", Name: "icons", Kind: guidelint.Page, Text: "## Reference\n\n| Meaning | Names |\n|---|---|\n| Home | `house`, `nope.icon` |\n"}), "`nope.icon` is not an icon of the catalog", 5},
		"catalog icon not listed":       {docs(goodPage, guidelint.Doc{Path: "icons.md", Name: "icons", Kind: guidelint.Page, Text: "## Reference\n\n| Meaning | Names |\n|---|---|\n| Home | `house` |\n"}), "the catalog's icon `star` is not in the table", 1},
		"sentence to carry is gone": {[]guidelint.Doc{{Path: "internal/guide/pages/start.md", Name: "start", Kind: guidelint.Start, Text: startPage},
			{Path: "internal/guide/templates/reading.md", Name: "reading", Kind: guidelint.TemplateNote, Text: "Put a save button anywhere.\n"}}, "Put no save or unsave button in a row's `sheet`.", 1},
		"file to carry is gone": {[]guidelint.Doc{{Path: "internal/guide/pages/start.md", Name: "start", Kind: guidelint.Start, Text: startPage}}, "the file is missing", 0},
		"note too long":         {note(guidelint.ComponentNote, "list", strings.Repeat("filler line of prose.\n", 130)), "holds at most 2500", 1},
		"bad block in a note":   {note(guidelint.ComponentNote, "list", "```json block\n{ \"type\": \"list\", \"nope\": 1, \"items\": [] }\n```\n"), "the server rejects this example", 1},
		"unreachable page": {append(docs(goodPage), guidelint.Doc{Path: "lost.md", Name: "lost", Kind: guidelint.Page,
			Text: strings.ReplaceAll(removePage, "ui.remove id=todos", "ui.list")}), "no page links here", 1},
	} {
		t.Run(name, func(t *testing.T) {
			got := check(c.docs)
			for _, p := range got {
				if strings.Contains(p.Msg, c.want) && (c.line == 0 || p.Line == c.line) {
					return
				}
			}
			t.Errorf("want a problem with %q at line %d, got %d:", c.want, c.line, len(got))
			for _, p := range got {
				t.Logf("  %s", p)
			}
		})
	}
}

// A topic may be named away from home on a line that links home, and inside an example.
func TestTopicWithItsLinkIsAllowed(t *testing.T) {
	page := strings.Replace(goodPage, "The whole value goes up each time.", "The bundle is replaced whole → guide/data.", 1)
	d := append(docs(page), guidelint.Doc{Path: "data.md", Name: "data", Kind: guidelint.Page,
		Text: strings.ReplaceAll(strings.ReplaceAll(removePage, "ui.remove id=todos", "ui.list"), "# Remove", "# Data\n\nA bundle is replaced whole.")})
	d[0].Text += "| about bundles | → guide/data |\n"
	for _, p := range check(d) {
		t.Errorf("%s", p)
	}
}

// Three links from the start page is too far.
func TestPageThreeLinksAwayIsReported(t *testing.T) {
	far := func(name, next string) guidelint.Doc {
		text := strings.ReplaceAll(removePage, "ui.remove id=todos", "ui.list")
		return guidelint.Doc{Path: name + ".md", Name: name, Kind: guidelint.Page, Text: strings.Replace(text, "| The user wants a list | → guide/todo |", "| More | → guide/"+next+" |", 1)}
	}
	d := docs(strings.Replace(goodPage, "| The user wants it gone | → guide/remove |", "| The user wants it gone | → guide/remove |\n| More | → guide/two |", 1), far("two", "three"), far("three", "todo"))
	var found bool
	for _, p := range check(d) {
		if p.Path == "three.md" && strings.Contains(p.Msg, "3 links away") {
			found = true
		} else {
			t.Errorf("%s", p)
		}
	}
	if !found {
		t.Error("a page three links from the start page was not reported")
	}
}

// The whole guide must show every action; a set that leaves one out is told which.
func TestMissingActionIsReported(t *testing.T) {
	var missing []string
	for _, p := range guidelint.Check(docs(goodPage), guidelint.Options{}) {
		if strings.Contains(p.Msg, "no page shows") {
			missing = append(missing, p.Msg)
		}
	}
	if len(missing) != len(guide.Actions)-3 {
		t.Errorf("the fixture shows 3 of %d actions, so %d are missing; got %d:\n%s", len(guide.Actions), len(guide.Actions)-3, len(missing), strings.Join(missing, "\n"))
	}
}

// Every topic of the format's table has a pattern and, for the general ones, a page of the shipped guide.
func TestTopicOwnersExist(t *testing.T) {
	for _, topic := range guidelint.Topics {
		if _, ok := guide.Source(topic.Owner); ok == topic.Hermes {
			t.Errorf("topic owner %q: general page exists=%v, marked Hermes=%v", topic.Owner, ok, topic.Hermes)
		}
	}
}

// A section after ## Next is allowed (an adapter's addition lands there), and its tables are not Next rows.
// A lone block is not told what only a whole screen can be told.
func TestSectionAfterNextAndLoneBlocks(t *testing.T) {
	page := goodPage + "\n## For one adapter\n\n| Thing | Value |\n|---|---|\n| a | b |\n\n```json block\n{ \"type\": \"stat\", \"label\": \"Costs today\", \"value\": { \"$data\": \"deck.costs.nope\" } }\n```\n\n```json bundle=alone\n{ \"rows\": [] }\n```\n"
	for _, p := range check(docs(page)) {
		t.Errorf("%s", p)
	}
}

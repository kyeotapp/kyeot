package guide_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// The action table covers every ui.*, data.* and note.* message an agent may send, and names nothing else.
func TestActionsCoverAgentMessages(t *testing.T) {
	isAction := func(typ string) bool {
		return strings.HasPrefix(typ, "ui.") || strings.HasPrefix(typ, "data.") || strings.HasPrefix(typ, "note.")
	}
	types := map[string]bool{}
	for _, typ := range protocol.AgentTypes() {
		if isAction(typ) {
			types[typ] = true
			if _, ok := guide.ActionNamed(typ); !ok {
				t.Errorf("the agent message %s has no line in guide.Actions, so no page can show it: add it there and to every Dialect", typ)
			}
		}
	}
	if len(types) < 13 {
		t.Fatalf("found only %d ui/data/note message types", len(types))
	}
	fields := map[string]bool{}
	msg := reflect.TypeOf(protocol.AgentMessage{})
	for i := range msg.NumField() {
		fields[strings.Split(msg.Field(i).Tag.Get("json"), ",")[0]] = true
	}
	for _, a := range guide.Actions {
		if !types[a.Name] {
			t.Errorf("guide.Actions names %s, which is not an agent message type", a.Name)
		}
		names := []string{}
		if a.Payload != guide.NoPayload {
			names = append(names, a.PayloadField)
		}
		for _, s := range a.Scalars {
			names = append(names, s.Field)
		}
		for _, f := range names {
			if !fields[f] {
				t.Errorf("%s writes the field %q, which protocol.AgentMessage does not have", a.Name, f)
			}
		}
	}
}

func jsonOf(t *testing.T, lines []string) string {
	t.Helper()
	for _, b := range guide.Blocks(strings.Join(lines, "\n")) {
		if b.Info == "json" {
			return b.Body
		}
	}
	t.Fatalf("no json block in %q", lines)
	return ""
}

// What the websocket dialect writes for each action is a message the protocol accepts, with every scalar and the payload in its field.
func TestWSCallsAreRealMessages(t *testing.T) {
	for head, c := range map[string]struct{ payload, want string }{
		"ui.list":                      {"", `{"type":"ui.list"}`},
		"ui.put place=tab replace=old": {`{ "version": 1, "id": "a" }`, `{"type":"ui.put","place":"tab","replace":"old","screen":{"version":1,"id":"a"}}`},
		"ui.template id=revenue place=off lang=en": {"", `{"type":"ui.template","id":"revenue","place":"off","lang":"en"}`},
		"ui.remove id=a":         {"", `{"type":"ui.remove","id":"a"}`},
		"ui.layout":              {`["a", "b"]`, `{"type":"ui.layout","tabs":["a","b"]}`},
		"ui.view id=a":           {"", `{"type":"ui.view","id":"a"}`},
		"ui.versions id=a":       {"", `{"type":"ui.versions","id":"a"}`},
		"ui.revert id=a to=3":    {"", `{"type":"ui.revert","id":"a","to":3}`},
		"ui.part.put":            {`{ "id": "p" }`, `{"type":"ui.part.put","part":{"id":"p"}}`},
		"ui.part.remove id=p":    {"", `{"type":"ui.part.remove","id":"p"}`},
		"data.put name=todos":    {"{ \"items\": [\n  1 ] }", `{"type":"data.put","name":"todos","data":{"items":[1]}}`},
		"data.remove name=todos": {"", `{"type":"data.remove","name":"todos"}`},
		"note.add":               {"Buy \"oat\" milk\nsecond line", `{"type":"note.add","text":"Buy \"oat\" milk\nsecond line"}`},
		"note.add to=memo.items": {"x", `{"type":"note.add","name":"memo.items","text":"x"}`},
		`note.find q="oat milk"`: {"", `{"type":"note.find","text":"oat milk"}`},
	} {
		call, err := guide.ParseCall(head, c.payload)
		if err != nil {
			t.Errorf("%s: %v", head, err)
			continue
		}
		lines, err := guide.WS.Call(call)
		if err != nil {
			t.Errorf("%s: %v", head, err)
			continue
		}
		got := jsonOf(t, lines)
		var a, b any
		if json.Unmarshal([]byte(got), &a) != nil || json.Unmarshal([]byte(c.want), &b) != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s:\n got %s\nwant %s", head, got, c.want)
		}
		if _, _, problem := protocol.CheckAgentMessage([]byte(got)); problem != "" {
			t.Errorf("%s: the protocol refuses the rendered message: %s", head, problem)
		}
		if !strings.HasPrefix(lines[len(lines)-1], "Answer: ") {
			t.Errorf("%s: the last line must say what answers: %q", head, lines[len(lines)-1])
		}
	}
}

func TestParseCallRefusesWhatNoDialectCanSend(t *testing.T) {
	for head, payload := range map[string]string{
		"":                      "",
		"ui.nope":               "",
		"ui.put where=tab":      "{}",
		"ui.put":                "",   // payload missing
		"ui.list":               "{}", // payload not taken
		"ui.remove":             "",   // id missing
		"data.put":              "{}",
		"ui.revert id=a to=two": "",
		"ui.remove id=a id=b":   "",
		"ui.remove id=a stray":  "",
		"ui.put place=tab":      "{ not json and not a placeholder",
	} {
		if _, err := guide.ParseCall(head, payload); err == nil {
			t.Errorf("call %q with payload %q: want an error", head, payload)
		}
	}
	for head, payload := range map[string]string{
		"ui.put":                      "<the screen spec>",
		"ui.remove id=<screen id>":    "",
		"ui.revert id=a to=<version>": "",
		"data.put name=<bundle>":      "<the whole bundle>",
	} {
		c, err := guide.ParseCall(head, payload)
		if err != nil {
			t.Errorf("a placeholder is allowed: %q: %v", head, err)
			continue
		}
		if _, err := guide.WS.Call(c); err != nil {
			t.Errorf("%q does not render: %v", head, err)
		}
	}
}

type upper struct{}

func (upper) Header() string { return "HEADER" }
func (upper) Call(c guide.Call) ([]string, error) {
	return []string{"SEND " + c.Action.Name, "second line"}, nil
}

// Render puts the header first, replaces only call blocks, and keeps the indent of a call inside a step.
func TestRender(t *testing.T) {
	src := "# Title\n\n1. Step.\n   ```call ui.remove id=a\n   ```\n   After.\n\n```json\n{ \"kept\": true }\n```\n\n```call ui.list\n```\n"
	got, err := guide.Render(src, upper{})
	if err != nil {
		t.Fatal(err)
	}
	want := "> HEADER\n\n# Title\n\n1. Step.\n   SEND ui.remove\n   second line\n   After.\n\n```json\n{ \"kept\": true }\n```\n\nSEND ui.list\nsecond line\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if _, err := guide.Render("```call ui.nope\n```\n", upper{}); err == nil {
		t.Error("an unknown action must fail the render, not reach a reader")
	}
	if _, err := guide.Render("```call ui.list\n", upper{}); err == nil {
		t.Error("an unclosed call block must fail the render")
	}
}

// Every page renders for the websocket with no call block left, and names are checked before any lookup.
func TestEveryPageRenders(t *testing.T) {
	pages := guide.Pages()
	if len(pages) < 10 {
		t.Fatalf("only %d pages embedded", len(pages))
	}
	for _, name := range pages {
		text, err := guide.Page(name, guide.WS)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !strings.HasPrefix(text, "> ") || strings.Contains(text, "```call") {
			t.Errorf("%s is not rendered:\n%.200s", name, text)
		}
	}
	if index, _ := guide.Index(guide.WS); index == "" {
		t.Error("no start page")
	}
	for _, bad := range []string{"", "nope", "Start", "start.md", "../pages/start", "start/", "components/bars", strings.Repeat("a", 41), "a b", "스타트"} {
		if _, err := guide.Page(bad, guide.WS); !errors.Is(err, guide.ErrNotFound) {
			t.Errorf("page %q: want ErrNotFound, got %v", bad, err)
		}
		if _, err := guide.ComponentCard(uicatalog.Raw, bad, guide.WS); !errors.Is(err, guide.ErrNotFound) {
			t.Errorf("component %q: want ErrNotFound, got %v", bad, err)
		}
		if _, err := guide.TemplateCard(bad, guide.WS); !errors.Is(err, guide.ErrNotFound) {
			t.Errorf("template %q: want ErrNotFound, got %v", bad, err)
		}
	}
}

// A component card is written from the catalog: every component has one, and it lists every property the validator
// knows. This replaces the hand-written option table of the old SKILL.md and its check (TestSkillOptionTableMatchesCatalog).
func TestComponentCardsMatchCatalog(t *testing.T) {
	var cat struct {
		Components map[string]struct {
			Props map[string]struct {
				Required bool `json:"required"`
			} `json:"props"`
		} `json:"components"`
	}
	if err := json.Unmarshal(uicatalog.Raw, &cat); err != nil || len(cat.Components) < 40 {
		t.Fatalf("catalog: %v, %d components", err, len(cat.Components))
	}
	largest, at := 0, ""
	for name, comp := range cat.Components {
		card, err := guide.ComponentCard(uicatalog.Raw, name, guide.WS)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(card) > largest {
			largest, at = len(card), name
		}
		if strings.Contains(card, "```call") {
			t.Errorf("the card of %s holds a call", name)
		}
		for prop, p := range comp.Props {
			row := "| `" + prop + "` | "
			i := strings.Index(card, row)
			if i < 0 {
				t.Errorf("the card of %s does not list the property %s", name, prop)
				continue
			}
			line := card[i : i+strings.Index(card[i:], "\n")]
			if p.Required != strings.Contains(line, "| yes |") {
				t.Errorf("the card of %s: required of %s is %v, the row says %q", name, prop, p.Required, line)
			}
		}
		if note, ok := guide.ComponentNote(name); ok && !strings.Contains(card, strings.TrimSpace(note)) {
			t.Errorf("the card of %s lacks its note file", name)
		}
	}
	t.Logf("%d component cards, the largest is %s at %d bytes", len(cat.Components), at, largest)
	if _, err := guide.ComponentCard([]byte(`{"components":{"only":{"props":{}}}}`), "stat", guide.WS); !errors.Is(err, guide.ErrNotFound) {
		t.Errorf("a component the given catalog lacks: want ErrNotFound, got %v", err)
	}
	if card, err := guide.ComponentCard([]byte(`not json`), "stat", guide.WS); err == nil {
		t.Errorf("a broken catalog must not make a card:\n%s", card)
	}
}

// A template card says which bundle fills it and in what shape, word for word as the contract file does. This is the
// agent-pages half of TestTemplateDocsInSync, which used to read SKILL.md.
func TestTemplateCardsCarryShapeAndBundle(t *testing.T) {
	contracts := map[string]uicatalog.TemplateContract{}
	for _, c := range uicatalog.TemplateContracts() {
		contracts[c.ID] = c
	}
	if len(contracts) < 10 || len(uicatalog.Templates()) < len(contracts) {
		t.Fatalf("%d contracts, %d templates", len(contracts), len(uicatalog.Templates()))
	}
	for _, tpl := range uicatalog.Templates() {
		card, err := guide.TemplateCard(tpl.ID, guide.WS)
		if err != nil {
			t.Errorf("%s: %v", tpl.ID, err)
			continue
		}
		if strings.Contains(card, "```call") || !strings.Contains(card, "→ guide/templates") {
			t.Errorf("the card of %s holds a call or lacks the way back:\n%s", tpl.ID, card)
		}
		if c, ok := contracts[tpl.ID]; ok && !strings.Contains(card, "Shape of `"+c.Bundle+"`: "+c.Shape) {
			t.Errorf("the card of %s does not state bundle %s with shape %s", tpl.ID, c.Bundle, c.Shape)
		}
		if note, ok := guide.TemplateNote(tpl.ID); ok && !strings.Contains(card, strings.TrimSpace(note)) {
			t.Errorf("the card of %s lacks its note file", tpl.ID)
		}
	}
}

// What to do when no component fits. These sentences were guarded in the old SKILL.md (TestSkillSaysWhatToDoWithoutAComponent);
// each now has one home page.
func TestNoFitGuidanceIsStillThere(t *testing.T) {
	for page, wants := range map[string][]string{
		"no-fit":  {"Never imitate a missing component", "issues/new?template=feature_request.yml"},
		"refresh": {"Add no `refresh` to a list only the user fills"},
		"actions": {"to add an item to a list"},
		"links":   {"| A web address |"},
	} {
		src, ok := guide.Source(page)
		if !ok {
			t.Errorf("no page %s", page)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("internal/guide/pages/%s.md lacks %q", page, want)
			}
		}
	}
	for _, page := range guide.Pages() {
		src, _ := guide.Source(page)
		for _, gone := range []string{"Give every screen that reads a bundle one way to refresh it", `such as "Add a number"`} {
			if strings.Contains(src, gone) {
				t.Errorf("internal/guide/pages/%s.md still says %q", page, gone)
			}
		}
	}
}

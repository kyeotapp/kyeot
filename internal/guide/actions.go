package guide

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Payload kinds of an action.
const (
	NoPayload   = ""
	JSONPayload = "json" // a JSON value, or a <placeholder> that stands for one
	TextPayload = "text" // plain text; a dialect quotes it
)

// Scalar is one key=value of a call. Field is the agent-message field it travels in.
type Scalar struct {
	Key, Field string
	Required   bool
	Number     bool // written without quotes
}

// Action is one thing a page can tell the reader to do. Name is the agent-message type.
type Action struct {
	Name         string
	Scalars      []Scalar
	Payload      string
	PayloadField string // the agent-message field the payload travels in
	Answer       string // what answers it on the websocket
}

func (a Action) scalar(key string) (Scalar, bool) {
	for _, s := range a.Scalars {
		if s.Key == key {
			return s, true
		}
	}
	return Scalar{}, false
}

const (
	ackAnswer = "Answer: `ui.ack` with `ok`, `id`, and sometimes `reason` and `guide`."
	place     = "place"
	replace   = "replace"
)

// Actions is every action a call block may name: the ui.*, data.* and note.* agent messages.
// A new message type needs a line here and a form in every Dialect; the tests fail until it has both.
var Actions = []Action{
	{Name: "ui.list", Answer: "Answer: `ui.state`; its `ui` field holds `screens`, `tabs`, `data`, `parts`, and the user's settings."},
	{Name: "ui.put", Scalars: []Scalar{{Key: place, Field: "place"}, {Key: replace, Field: "replace"}}, Payload: JSONPayload, PayloadField: "screen", Answer: ackAnswer},
	{Name: "ui.template", Scalars: []Scalar{{Key: "id", Field: "id", Required: true}, {Key: place, Field: "place"}, {Key: replace, Field: "replace"}, {Key: "lang", Field: "lang"}}, Answer: "Answer: `ui.ack`; its `id` is the id the screen was saved under."},
	{Name: "ui.remove", Scalars: []Scalar{{Key: "id", Field: "id", Required: true}}, Answer: ackAnswer},
	{Name: "ui.layout", Payload: JSONPayload, PayloadField: "tabs", Answer: ackAnswer},
	{Name: "ui.versions", Scalars: []Scalar{{Key: "id", Field: "id", Required: true}}, Answer: "Answer: `ui.ack`; its `ui` field holds `versions`, newest first."},
	{Name: "ui.view", Scalars: []Scalar{{Key: "id", Field: "id", Required: true}}, Answer: "Answer: `ui.ack`; its `ui` field holds the report of how the screen looks to the person now."},
	{Name: "ui.revert", Scalars: []Scalar{{Key: "id", Field: "id", Required: true}, {Key: "to", Field: "to", Required: true, Number: true}}, Answer: ackAnswer},
	{Name: "ui.part.put", Payload: JSONPayload, PayloadField: "part", Answer: ackAnswer},
	{Name: "ui.part.remove", Scalars: []Scalar{{Key: "id", Field: "id", Required: true}}, Answer: ackAnswer},
	{Name: "data.put", Scalars: []Scalar{{Key: "name", Field: "name", Required: true}}, Payload: JSONPayload, PayloadField: "data", Answer: ackAnswer},
	{Name: "data.remove", Scalars: []Scalar{{Key: "name", Field: "name", Required: true}}, Answer: ackAnswer},
	{Name: "note.add", Scalars: []Scalar{{Key: "to", Field: "name"}}, Payload: TextPayload, PayloadField: "text", Answer: ackAnswer},
	{Name: "note.find", Scalars: []Scalar{{Key: "q", Field: "text"}, {Key: "ref", Field: "ref"}}, Answer: "Answer: `ui.ack`; its `ui` field holds `notes` and `total`."},
}

// ActionNamed finds an action by name.
func ActionNamed(name string) (Action, bool) {
	for _, a := range Actions {
		if a.Name == name {
			return a, true
		}
	}
	return Action{}, false
}

// Quote is s as a JSON string. < > & stay as written: json.Marshal would turn a <placeholder> into \u003c…\u003e,
// and an agent copying the call would send that as the value.
func Quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}

// Field is one "name": value pair of a JSON object written as text. Value is already JSON, or a <placeholder>.
type Field struct{ Name, Value string }

// Object writes fields as a JSON object without parsing the values, so a <placeholder> or a commented example passes through.
// It stays on one line unless a value has several.
func Object(fields []Field) []string {
	multi := false
	for _, f := range fields {
		multi = multi || strings.Contains(f.Value, "\n")
	}
	if !multi {
		parts := make([]string, len(fields))
		for i, f := range fields {
			parts[i] = Quote(f.Name) + ": " + f.Value
		}
		return []string{"{ " + strings.Join(parts, ", ") + " }"}
	}
	out := []string{"{"}
	for i, f := range fields {
		lines := strings.Split(f.Value, "\n")
		lines[0] = "  " + Quote(f.Name) + ": " + lines[0]
		for j := 1; j < len(lines); j++ {
			lines[j] = "  " + lines[j]
		}
		if i < len(fields)-1 {
			lines[len(lines)-1] += ","
		}
		out = append(out, lines...)
	}
	return append(out, "}")
}

// ScalarValue is a scalar as JSON: a number or <placeholder> for a Number scalar as written, anything else quoted.
func ScalarValue(s Scalar, v string) string {
	if s.Number {
		return v
	}
	return Quote(v)
}

// PayloadValue is a call's payload as JSON: text quoted, JSON as written.
func PayloadValue(c Call) string {
	if c.Action.Payload == TextPayload {
		return Quote(c.Payload)
	}
	return c.Payload
}

// WS writes calls as agent-websocket messages. It names no host: the reader already holds its server's address.
var WS Dialect = ws{}

type ws struct{}

func (ws) Header() string {
	return "A page written as → guide/<page> is read with `GET /guide/<page>` on your deck server (the same host as your agent websocket, no token); → guide/component/<name> and → guide/template/<id> are read the same way. A call on a page is a message to send on your agent websocket."
}

func (ws) Call(c Call) ([]string, error) {
	fields := []Field{{"type", Quote(c.Action.Name)}}
	for _, s := range c.Action.Scalars {
		if v := c.Arg(s.Key); v != "" {
			fields = append(fields, Field{s.Field, ScalarValue(s, v)})
		}
	}
	if c.Action.Payload != NoPayload {
		fields = append(fields, Field{c.Action.PayloadField, PayloadValue(c)})
	}
	out := append([]string{"```json"}, Object(fields)...)
	return append(out, "```", c.Action.Answer), nil
}

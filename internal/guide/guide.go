// Package guide holds the pages an agent reads to build screens: a start page, one page per job, and one card per
// component and template. Pages are embedded in the binary and rendered for the connection that reads them: a page names
// an action as a ```call block, and a Dialect writes that block as what the reader actually sends.
// Nothing here knows a particular agent; an adapter brings its own Dialect and its own extra pages.
package guide

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

//go:embed pages components templates
var files embed.FS

// Start is the name of the page GET /guide serves.
const Start = "start"

// ErrNotFound is returned for a page, component or template that does not exist.
var ErrNotFound = errors.New("guide: not found")

var nameOK = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ValidName reports whether s has the shape of a page, component or template name. Check it before any lookup.
func ValidName(s string) bool { return nameOK.MatchString(s) }

func names(dir string) []string {
	entries, _ := fs.ReadDir(files, dir)
	var out []string
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".md"); ok && !e.IsDir() && ValidName(n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

func read(dir, name string) (string, bool) {
	if !ValidName(name) {
		return "", false
	}
	b, err := files.ReadFile(dir + "/" + name + ".md")
	return string(b), err == nil
}

// Pages lists the general pages by name.
func Pages() []string { return names("pages") }

// Source is the unrendered text of a general page.
func Source(name string) (string, bool) { return read("pages", name) }

// ComponentNote is the hand-written note appended to a component's card, if there is one.
func ComponentNote(name string) (string, bool) { return read("components", name) }

// ComponentNotes lists the components that have a note file.
func ComponentNotes() []string { return names("components") }

// TemplateNote is the hand-written note appended to a template's card, if there is one.
func TemplateNote(id string) (string, bool) { return read("templates", id) }

// TemplateNotes lists the templates that have a note file.
func TemplateNotes() []string { return names("templates") }

// Page is a general page rendered for d.
func Page(name string, d Dialect) (string, error) {
	src, ok := Source(name)
	if !ok {
		return "", ErrNotFound
	}
	return Render(src, d)
}

// Index is the start page rendered for d.
func Index(d Dialect) (string, error) { return Page(Start, d) }

// Dialect writes a page's calls as one kind of connection sends them.
type Dialect interface {
	// Header is one line put above every page: how to read another page and how to read a call on this connection.
	Header() string
	// Call is the lines that replace one call block, without indentation.
	Call(c Call) ([]string, error)
}

// Call is one ```call block: an action, its scalars in the order written, and its payload as written.
type Call struct {
	Action  Action
	Args    []Arg
	Payload string
}

// Arg is one key=value scalar of a call.
type Arg struct{ Key, Value string }

// Arg is the value of scalar key, or "".
func (c Call) Arg(key string) string {
	for _, a := range c.Args {
		if a.Key == key {
			return a.Value
		}
	}
	return ""
}

var (
	callArg     = regexp.MustCompile(`^([a-z]+)=("[^"]*"|<[^>]*>|\S+)$`)
	argSplit    = regexp.MustCompile(`[a-z]+=(?:"[^"]*"|<[^>]*>|\S+)|\S+`)
	number      = regexp.MustCompile(`^\d+$`)
	placeholder = regexp.MustCompile(`<[^<>\n]+>`)
)

// ParseCall reads the first line of a call block (without the fence) and its body.
func ParseCall(head, body string) (Call, error) {
	words := argSplit.FindAllString(head, -1)
	if len(words) == 0 {
		return Call{}, errors.New("call block names no action")
	}
	a, ok := ActionNamed(words[0])
	if !ok {
		return Call{}, fmt.Errorf("unknown action %q", words[0])
	}
	c := Call{Action: a, Payload: strings.TrimSpace(body)}
	for _, w := range words[1:] {
		m := callArg.FindStringSubmatch(w)
		if m == nil {
			return c, fmt.Errorf("%s: %q is not key=value", a.Name, w)
		}
		s, ok := a.scalar(m[1])
		if !ok {
			return c, fmt.Errorf("%s takes no %q", a.Name, m[1])
		}
		if c.Arg(s.Key) != "" {
			return c, fmt.Errorf("%s: %q is given twice", a.Name, m[1])
		}
		v := strings.Trim(m[2], `"`)
		if v == "" {
			return c, fmt.Errorf("%s: %q is empty", a.Name, m[1])
		}
		if s.Number && !number.MatchString(v) && !placeholder.MatchString(v) {
			return c, fmt.Errorf("%s: %s= is a number or a <placeholder>, not %q", a.Name, s.Key, v)
		}
		c.Args = append(c.Args, Arg{s.Key, v})
	}
	for _, s := range a.Scalars {
		if s.Required && c.Arg(s.Key) == "" {
			return c, fmt.Errorf("%s needs %s=", a.Name, s.Key)
		}
	}
	switch {
	case a.Payload == NoPayload && c.Payload != "":
		return c, fmt.Errorf("%s takes no payload", a.Name)
	case a.Payload != NoPayload && c.Payload == "":
		return c, fmt.Errorf("%s needs a payload", a.Name)
	case a.Payload == JSONPayload && !json.Valid([]byte(c.Payload)) && !placeholder.MatchString(c.Payload):
		return c, fmt.Errorf("the payload of %s is neither JSON nor a <placeholder>", a.Name)
	}
	return c, nil
}

// Block is one fenced block of a page: its info string (the text after the opening fence), body, and first line number.
type Block struct {
	Info, Body, Indent string
	Line               int  // line of the opening fence, from 1
	End                int  // line of the closing fence
	Open               bool // the closing fence is missing
}

// Blocks lists the fenced blocks of text in order. An unclosed fence runs to the end.
func Blocks(text string) []Block {
	var out []Block
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimLeft(lines[i], " \t")
		if !strings.HasPrefix(trimmed, "```") {
			continue
		}
		b := Block{Info: strings.TrimSpace(trimmed[3:]), Indent: lines[i][:len(lines[i])-len(trimmed)], Line: i + 1}
		var body []string
		for i++; i < len(lines) && strings.TrimSpace(lines[i]) != "```"; i++ {
			body = append(body, strings.TrimPrefix(lines[i], b.Indent))
		}
		b.Body, b.End = strings.Join(body, "\n"), i+1
		b.Open = i >= len(lines)
		out = append(out, b)
	}
	return out
}

// Render puts d's header above text and replaces every call block with d's form of it.
// A block that cannot be rendered is an error naming its line; the lint keeps such a page from shipping.
func Render(text string, d Dialect) (string, error) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	out := []string{"> " + d.Header(), ""}
	at := 0
	for _, b := range Blocks(text) {
		head, isCall := strings.CutPrefix(b.Info, "call")
		if !isCall || (head != "" && head[0] != ' ' && head[0] != '\t') {
			continue
		}
		if b.Open {
			return "", fmt.Errorf("line %d: the call block is never closed", b.Line)
		}
		c, err := ParseCall(head, b.Body)
		if err != nil {
			return "", fmt.Errorf("line %d: %w", b.Line, err)
		}
		form, err := d.Call(c)
		if err != nil {
			return "", fmt.Errorf("line %d: %w", b.Line, err)
		}
		out = append(out, lines[at:b.Line-1]...)
		for _, l := range form {
			if l != "" {
				l = b.Indent + l
			}
			out = append(out, l)
		}
		at = min(b.End, len(lines))
	}
	out = append(out, lines[at:]...)
	return strings.Join(out, "\n") + "\n", nil
}

// card puts d's header above a generated card. Cards hold no calls.
func card(text string, d Dialect) string {
	return "> " + d.Header() + "\n\n" + strings.TrimRight(text, "\n") + "\n"
}

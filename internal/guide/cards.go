package guide

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

type catalogProp struct {
	Kind      string   `json:"kind"`
	Required  bool     `json:"required"`
	Values    []string `json:"values"`
	Fields    []string `json:"fields"`
	Data      bool     `json:"data"`
	Min       *float64 `json:"min"`
	Max       *float64 `json:"max"`
	Integer   bool     `json:"integer"`
	MaxLength int      `json:"maxLength"`
	MinItems  int      `json:"minItems"`
	MaxItems  int      `json:"maxItems"`
}

type catalogComponent struct {
	Names       []string        `json:"names"`
	Description string          `json:"description"`
	Props       json.RawMessage `json:"props"`
}

// Components lists the component names of a catalog (the JSON GET /ui/catalog serves), in catalog order.
func Components(catalog []byte) []string {
	var c struct {
		Components json.RawMessage `json:"components"`
	}
	if json.Unmarshal(catalog, &c) != nil {
		return nil
	}
	return keysInOrder(c.Components)
}

// keysInOrder is the keys of a JSON object as written; a Go map would lose the catalog's order.
func keysInOrder(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []string
	for dec.More() {
		t, err := dec.Token()
		k, ok := t.(string)
		var skip json.RawMessage
		if err != nil || !ok || dec.Decode(&skip) != nil {
			return out
		}
		out = append(out, k)
	}
	return out
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// limits is a prop's ranges and choices in words.
func (p catalogProp) limits() string {
	var out []string
	if len(p.Values) > 0 {
		out = append(out, "one of `"+strings.Join(p.Values, "`, `")+"`")
	}
	if len(p.Fields) > 0 {
		out = append(out, "each item takes `"+strings.Join(p.Fields, "`, `")+"`")
	}
	switch {
	case p.Min != nil && p.Max != nil:
		out = append(out, num(*p.Min)+" to "+num(*p.Max))
	case p.Min != nil:
		out = append(out, "at least "+num(*p.Min))
	case p.Max != nil:
		out = append(out, "at most "+num(*p.Max))
	}
	if p.Integer {
		out = append(out, "whole number")
	}
	if p.MaxLength > 0 {
		out = append(out, "up to "+strconv.Itoa(p.MaxLength)+" characters")
	}
	switch {
	case p.MinItems > 0 && p.MaxItems > 0:
		out = append(out, strconv.Itoa(p.MinItems)+" to "+strconv.Itoa(p.MaxItems)+" items")
	case p.MinItems > 0:
		out = append(out, "at least "+strconv.Itoa(p.MinItems)+" items")
	case p.MaxItems > 0:
		out = append(out, "up to "+strconv.Itoa(p.MaxItems)+" items")
	}
	if p.Data {
		out = append(out, "also takes `{\"$data\": \"bundle.path\"}`")
	}
	return strings.Join(out, "; ")
}

// cell keeps text inside one table cell.
func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
}

// MaxCard is the most bytes a component card built with another server's catalog may have; a larger one is rebuilt
// from this binary's catalog alone. The largest card of the shipped catalog is under 6 KB.
const MaxCard = 16 << 10

// maxCardProps is the most property rows a card lists.
const maxCardProps = 80

var (
	propName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,39}$`)
	propValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)
)

// knownKinds is the closed set of property kinds: the ones this binary's catalog uses.
var knownKinds = func() map[string]bool {
	var c struct {
		Components map[string]struct {
			Props map[string]catalogProp `json:"props"`
		} `json:"components"`
		Common map[string]catalogProp `json:"common"`
	}
	json.Unmarshal(uicatalog.Raw, &c)
	kinds := map[string]bool{}
	for _, comp := range c.Components {
		for _, p := range comp.Props {
			kinds[p.Kind] = true
		}
	}
	return kinds
}()

// safe reports whether a property row holds only values with the shape of identifiers and numbers, so a row can carry
// no sentence of its own.
func (p catalogProp) safe(name string) bool {
	ok := func(list []string) bool {
		return len(list) <= 60 && !slices.ContainsFunc(list, func(v string) bool { return !propValue.MatchString(v) })
	}
	return propName.MatchString(name) && knownKinds[p.Kind] && ok(p.Values) && ok(p.Fields)
}

func componentOf(catalog []byte, name string) (catalogComponent, bool) {
	var c struct {
		Components map[string]catalogComponent `json:"components"`
	}
	if json.Unmarshal(catalog, &c) != nil {
		return catalogComponent{}, false
	}
	comp, ok := c.Components[name]
	return comp, ok
}

// ComponentCard is the card of one component of this server's own catalog: its entry as a table, then the note file if there is one.
func ComponentCard(catalog []byte, name string, d Dialect) (string, error) {
	return ComponentCardFrom(catalog, nil, name, d)
}

// ComponentCardFrom is the card of one component when another server validates the reader's specs. Words (names,
// description, the note file) come only from own, the catalog of this binary. The property table comes from deck, that
// server's catalog, so it lists what that server accepts; of deck only rows whose every value has the shape of an
// identifier or a number are used, and every cell is escaped. A component deck has and own does not gets the table alone.
// With deck nil the table is own's. A card over MaxCard is built again without deck.
func ComponentCardFrom(own, deck []byte, name string, d Dialect) (string, error) {
	if !ValidName(name) {
		return "", ErrNotFound
	}
	words, known := componentOf(own, name)
	table := words
	if deck != nil {
		theirs, ok := componentOf(deck, name)
		if !ok {
			return "", ErrNotFound // the validating server has no such component
		}
		table = theirs
	} else if !known {
		return "", ErrNotFound
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Component `%s`\n\n", name)
	if known && len(words.Names) > 0 {
		fmt.Fprintf(&b, "Name the user sees in the app: %s.\n\n", strings.Join(words.Names, " / "))
	}
	if known && words.Description != "" {
		b.WriteString(strings.TrimSpace(words.Description) + "\n\n")
	}
	var props map[string]catalogProp
	json.Unmarshal(table.Props, &props)
	var rows []string
	for _, k := range keysInOrder(table.Props) {
		p := props[k]
		if !p.safe(k) || len(rows) == maxCardProps {
			continue // not the shape of a property: never printed
		}
		req := ""
		if p.Required {
			req = "yes"
		}
		rows = append(rows, fmt.Sprintf("| `%s` | %s | %s | %s |\n", k, p.Kind, req, cell(p.limits())))
	}
	if len(rows) == 0 {
		b.WriteString("It takes no properties of its own.\n\n")
	} else {
		fmt.Fprintf(&b, "Write it as `{ \"type\": \"%s\", ... }` with these properties:\n\n", name)
		b.WriteString("| Property | Kind | Required | Limits |\n|---|---|---|---|\n" + strings.Join(rows, "") + "\n")
	}
	b.WriteString("Properties every component takes, colors, and how to read this table → guide/components\n")
	if note, ok := ComponentNote(name); ok && known {
		b.WriteString("\n" + strings.TrimSpace(note) + "\n")
	}
	text := card(b.String(), d)
	if deck != nil && len(text) > MaxCard && known {
		return ComponentCardFrom(own, nil, name, d)
	}
	return text, nil
}

// exampleLimit is the size up to which a template's example bundle is printed on its card.
const exampleLimit = 1500

// TemplateCard is the card of one template: what the template list and the bundle contract say, then the note file.
func TemplateCard(id string, d Dialect) (string, error) {
	if !ValidName(id) {
		return "", ErrNotFound
	}
	all := uicatalog.Templates()
	i := slices.IndexFunc(all, func(t uicatalog.Template) bool { return t.ID == id })
	if i < 0 {
		return "", ErrNotFound
	}
	t := all[i]
	var b strings.Builder
	fmt.Fprintf(&b, "# Template `%s`\n\n", t.ID)
	fmt.Fprintf(&b, "Title in the app: %s. What it shows: %s.\n\n", t.Title, t.About)
	switch {
	case t.Bundle != "":
		fmt.Fprintf(&b, "You fill it: upload the bundle `%s`.\n", t.Bundle)
	case len(t.Sensor) > 0:
		fmt.Fprintf(&b, "Kyeot fills it from the computer it runs on (bundles `%s`). It is placed only where those sensors run, and you upload nothing.\n", strings.Join(t.Bundles, "`, `"))
	default:
		b.WriteString("The app fills it itself. You upload nothing.\n")
	}
	if t.Needs != "" {
		fmt.Fprintf(&b, "A server without the feature `%s` does not offer it.\n", t.Needs)
	}
	cs := uicatalog.TemplateContracts()
	if j := slices.IndexFunc(cs, func(c uicatalog.TemplateContract) bool { return c.ID == id }); j >= 0 {
		c := cs[j]
		fmt.Fprintf(&b, "\nShape of `%s`: %s\n", c.Bundle, c.Shape)
		var ex bytes.Buffer
		if json.Compact(&ex, c.Value) == nil && ex.Len() <= exampleLimit {
			fmt.Fprintf(&b, "\nExample bundle (translate the visible text):\n\n```json\n%s\n```\n", ex.String())
		}
	}
	b.WriteString("\nHow to place and fill a template → guide/templates\n")
	if note, ok := TemplateNote(id); ok {
		b.WriteString("\n" + strings.TrimSpace(note) + "\n")
	}
	return card(b.String(), d), nil
}

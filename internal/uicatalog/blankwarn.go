package uicatalog

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Values that pass the shape checks but that the app draws as 0, "—" or nothing. Nothing here rejects; the agent reads it in the reason of an ok.

// numberCells are the row fields the app draws only when they are JSON numbers.
var numberCells = map[string][]string{
	"stats":    {"value"},
	"bars":     {"value"},
	"hbars":    {"value"},
	"donut":    {"value"},
	"funnel":   {"value"},
	"treemap":  {"value"},
	"rank":     {"value"},
	"calendar": {"value"},
	"scatter":  {"x", "y"},
	"guides":   {"value"},
	"marks":    {"index"},
}

// boolCells are the row fields the app compares with true.
var boolCells = map[string][]string{
	"checklist": {"done"},
	"rank":      {"accent"},
	"marks":     {"filled"},
}

// textCells are the row fields the app leaves blank unless they are text.
var textCells = map[string][]string{
	"stats":       {"unit"},
	"connections": {"name", "state", "account", "note"},
	"status":      {"state"},
	"marks":       {"series"},
}

// nestedCells hold objects or lists; checkItem checks those that have a shape.
var nestedCells = []string{"link", "entries", "tags", "alert", "action", "values"}

// rowKind names the rows of a slot: a list prop shared by several components goes by its own name.
func rowKind(typ, key string) string {
	switch key {
	case "guides", "marks", "series", "stats":
		return key
	}
	return typ
}

// badCell says what is wrong with one row field, "" if the app draws it. null means no value yet.
func badCell(kind, field string, v any) string {
	if field == "date" && (kind == "calendar" || kind == "agenda") {
		if s, ok := v.(string); !ok || !isDay(s) {
			return fmt.Sprintf("%s is not a real YYYY-MM-DD date, so that row is not drawn", show(v))
		}
		return ""
	}
	if v == nil {
		return ""
	}
	_, isNumber := v.(float64)
	_, isText := v.(string)
	_, isBool := v.(bool)
	switch {
	case slices.Contains(numberCells[kind], field):
		if !isNumber {
			return fmt.Sprintf("%s is not a JSON number, so it is drawn as 0 or left out", show(v))
		}
	case slices.Contains(boolCells[kind], field):
		if !isBool {
			return fmt.Sprintf("%s is not true or false, so it is ignored", show(v))
		}
	case slices.Contains(textCells[kind], field):
		if !isText {
			return fmt.Sprintf("%s is not text, so it is left blank", show(v))
		}
	case field == "values":
		list, ok := v.([]any)
		if !ok {
			return fmt.Sprintf("%s is not a list of numbers, so nothing is drawn", show(v))
		}
		for i, x := range list {
			if _, ok := x.(float64); !ok && x != nil {
				return fmt.Sprintf("[%d] %s is not a JSON number, so that point is empty", i, show(x))
			}
		}
	case !slices.Contains(nestedCells, field):
		if !isNumber && !isText && !isBool {
			return fmt.Sprintf("%s is not text or a number", show(v))
		}
	}
	return ""
}

func isDay(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil && dayPattern.MatchString(s)
}

// show is a value as JSON, cut short.
func show(v any) string {
	raw, _ := json.Marshal(v)
	if r := []rune(string(raw)); len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return string(raw)
}

type cellNote struct{ path, msg string }

// blankRows reports the first bad cell of each field in the list at path, with how many more rows have it.
func blankRows(typ, key, path string, got any) []cellNote {
	list, ok := got.([]any)
	if !ok || typ == "pick" || key == "sheet" || key == "rowLinks" { // choices carry any values, sheets and links are checked as blocks
		return nil
	}
	if key == "ranges" {
		var out []cellNote
		for i, r := range list {
			o, _ := r.(map[string]any)
			for _, k := range sortedKeys(o) {
				if _, ok := rangeLists[k]; ok {
					out = append(out, blankRows(typ, k, fmt.Sprintf("%s.%d.%s", path, i, k), o[k])...)
				}
			}
		}
		return out
	}
	if typ == "spark" && key == "values" {
		if msg := badCell(typ, "values", got); msg != "" {
			return []cellNote{{path, fmt.Sprintf("`%s`: %s", path, msg)}}
		}
		return nil
	}
	kind := rowKind(typ, key)
	first, count, fields := map[string]cellNote{}, map[string]int{}, []string{}
	for i, r := range list {
		o, _ := r.(map[string]any)
		for _, f := range sortedKeys(o) {
			if raw, _ := json.Marshal(o[f]); isDataRef(raw) {
				continue
			}
			msg := badCell(kind, f, o[f])
			if msg == "" {
				continue
			}
			if count[f]++; count[f] == 1 {
				at := fmt.Sprintf("%s.%d.%s", path, i, f)
				first[f] = cellNote{at, fmt.Sprintf("`%s`: %s", at, msg)}
				fields = append(fields, f)
			}
		}
	}
	var out []cellNote
	for _, f := range fields {
		n := first[f]
		if count[f] > 1 {
			n.msg += fmt.Sprintf(" (and %d more rows)", count[f]-1)
		}
		out = append(out, n)
	}
	return out
}

// BlankNotes checks an expanded, valid spec by itself: rows written into it, and {"$data": "deck.…"} paths the app has no value for.
func BlankNotes(raw []byte) []string {
	var s parsedScreen
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	var out []string
	add := func(at, msg string) {
		if n := at + ": " + msg; len(out) < maxWarnings && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	for i, b := range s.Blocks {
		at := fmt.Sprintf("blocks[%d]", i)
		blankBlock(b, func(msg string) { add(at, msg) })
		whole, _ := json.Marshal(b)
		for _, path := range dataRefs(whole) {
			if msg := badDeckPath(path); msg != "" {
				add(at, msg)
			}
		}
	}
	return out
}

func blankBlock(b map[string]json.RawMessage, add func(string)) {
	var typ string
	json.Unmarshal(b["type"], &typ)
	for _, key := range sortedKeys(b) {
		v := b[key]
		p, ok := propOf(typ, key)
		if !ok {
			continue
		}
		if inner, ok := sheetBlocks(typ, key, v); ok {
			for _, sb := range inner {
				blankBlock(sb, add)
			}
			continue
		}
		if path, ok := refIn(v, "deck"); ok {
			if msg := wrongDeckKind(path, p.Kind); msg != "" {
				add(msg)
			}
			continue
		}
		if p.Kind != "items" {
			continue
		}
		var rows any
		json.Unmarshal(v, &rows)
		for _, n := range blankRows(typ, key, typ+"."+key, rows) {
			if strings.HasSuffix(n.path, ".date") && !writtenAsDay(rows, n.path) {
				continue // Warnings already names a date in another form
			}
			add(n.msg)
		}
		list, _ := rows.([]any)
		for _, r := range list {
			o, _ := r.(map[string]any)
			for _, f := range sortedKeys(o) {
				fv, _ := json.Marshal(o[f])
				if path, ok := refIn(fv, "deck"); ok {
					if msg := wrongDeckKind(path, "scalar"); msg != "" {
						add(msg)
					}
				}
			}
		}
	}
}

// writtenAsDay reports whether the date at path (….N.date) looks like YYYY-MM-DD.
func writtenAsDay(rows any, path string) bool {
	seg := strings.Split(path, ".")
	got, _ := resolve(rows, "x."+strings.Join(seg[len(seg)-2:], "."))
	s, _ := got.(string)
	return dayPattern.MatchString(s)
}

// deckKind is the kind of a deck value path: number, items, or cell for a field of one row. "" if the app has no such value.
func deckKind(path string) string {
	if d, ok := cat.DeckData[path]; ok {
		return d.Kind
	}
	for key, d := range cat.DeckData {
		rest, ok := strings.CutPrefix(path, key+".")
		if !ok || d.Kind != "items" {
			continue
		}
		seg := strings.Split(rest, ".")
		if n, err := strconv.Atoi(seg[0]); err == nil && n >= 0 && len(seg) == 2 && slices.Contains(d.Fields, seg[1]) {
			return "cell"
		}
	}
	return ""
}

func badDeckPath(path string) string {
	if path != "deck" && !strings.HasPrefix(path, "deck.") || deckKind(path) != "" {
		return ""
	}
	return fmt.Sprintf("the deck has no value `%s`, so that place stays empty. Deck values: %s", path, strings.Join(sortedKeys(cat.DeckData), ", "))
}

func wrongDeckKind(path, slot string) string {
	kind := deckKind(path)
	if kind == "" || kind == slot || kind == "cell" && slot != "items" || kind == "number" && slot == "scalar" {
		return ""
	}
	want := map[string]string{"items": "a list", "number": "a number", "text": "text", "scalar": "a number or text"}[slot]
	is := map[string]string{"items": "a list", "number": "a number", "cell": "one cell"}[kind]
	return fmt.Sprintf("`%s` is %s, but that place takes %s, so it stays empty", path, is, want)
}

// BundlesDrawn names the bundles whose values a spec draws: its {"$data"} paths without deck.
// false means only blocks with hideWhenEmpty read it, so its absence leaves no empty place.
func BundlesDrawn(raw []byte) map[string]bool {
	var v any
	json.Unmarshal(raw, &v)
	out := map[string]bool{}
	var walk func(x any, shown bool)
	walk = func(x any, shown bool) {
		switch t := x.(type) {
		case map[string]any:
			if p, ok := t["$data"].(string); ok && len(t) == 1 {
				if name, _, _ := strings.Cut(p, "."); name != "deck" {
					out[name] = out[name] || shown
				}
				return
			}
			for _, y := range t {
				walk(y, shown && t["hideWhenEmpty"] != true)
			}
		case []any:
			for _, y := range t {
				walk(y, shown)
			}
		}
	}
	walk(v, true)
	return out
}

// BundlesNamed is every bundle a spec names in any way, refresh.data and refresh.bundles too.
func BundlesNamed(raw []byte) map[string]bool {
	out := BundlesRead(raw)
	var s struct {
		Blocks []struct {
			Type    string `json:"type"`
			Data    any    `json:"data"`
			Bundles any    `json:"bundles"`
		} `json:"blocks"`
	}
	json.Unmarshal(raw, &s)
	for _, b := range s.Blocks {
		if b.Type != "refresh" {
			continue
		}
		names, _ := b.Bundles.([]any)
		for _, n := range append(names, b.Data) {
			if name, ok := n.(string); ok {
				out[name] = true
			}
		}
	}
	return out
}

// NearName is the name most likely meant by name, "" if none is within two edits. Names that differ only in digits are a series, not a typo.
func NearName(name string, among []string) string {
	letters := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsDigit(r) {
				return -1
			}
			return r
		}, s)
	}
	best, at := "", 3
	for _, x := range slices.Sorted(slices.Values(among)) {
		if x == name || min(len(x), len(name)) < 4 || letters(x) == letters(name) {
			continue
		}
		if d := edits(name, x); d < at {
			best, at = x, d
		}
	}
	return best
}

// edits is the Levenshtein distance; bundle names are ASCII.
func edits(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diag := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			diag, row[j] = row[j], min(row[j]+1, row[j-1]+1, diag+cost)
		}
	}
	return row[len(b)]
}

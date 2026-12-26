package uicatalog

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// View is a screen told in words, for an agent that cannot see it: what each block shows with the data it has now, what a press does, and what looks wrong.
type View struct {
	ID     string      `json:"id"`
	Title  string      `json:"title"`
	State  string      `json:"state"`  // preview: waits for the person to add or save it; saved: what the person has now
	Checks []Check     `json:"checks"` // every name in CheckNames at least once, so silence is never taken for a pass
	Blocks []BlockView `json:"blocks"`
}

type BlockView struct {
	At     string   `json:"at"`
	Type   string   `json:"type"`
	Shows  []string `json:"shows,omitempty"`  // the text on the screen, one line per row
	Rows   int      `json:"rows,omitempty"`   // all rows; shows has the first viewRows
	Hidden string   `json:"hidden,omitempty"` // why it is not drawn now
	Empty  string   `json:"empty,omitempty"`  // what stands here when its data has no rows
	Press  []Press  `json:"press,omitempty"`
}

// Press is one thing the person can press. Does is one of screen, sheet, url, chat, send, run, input, nothing.
type Press struct {
	On   string `json:"on"`
	Does string `json:"does"`
	Then string `json:"then"`
}

// Check is one line of the checklist.
type Check struct {
	Check  string `json:"check"`
	Result string `json:"result"`         // ok; fix: wrong as it is; look: may be meant, decide; unknown: the server cannot tell
	At     string `json:"at,omitempty"`   // the place in the spec
	Text   string `json:"text,omitempty"` // the text it is about
	Note   string `json:"note,omitempty"`
}

// CheckNames is the checklist, in the order it is told. The guide has a row for each.
var CheckNames = []string{"data", "empty", "many", "long-text", "narrow", "large-type", "no-link", "taps", "refresh", "old-app", "emphasis", "type-sizes", "wording", "theme"}

const (
	viewRows   = 5
	manyRows   = 20
	maxChecks  = 40
	phoneWidth = 393
	smallPhone = 320
	largeText  = 1.3
)

// newProps are props the last released apps do not know, with what those draw instead.
var newProps = map[string]string{
	"list.notes": "an older app draws a plain list and no way to write in it",
}

// oneLiners are parts with one-line text whose room depends on what the app draws around it.
var oneLiners = []string{"agenda", "connections", "donut", "funnel", "hbars", "scatter", "treemap", "stackbars", "groupbars", "line", "area", "bars", "heatmap"}

type viewer struct {
	v       *View
	data    map[string]json.RawMessage
	screens map[string]bool
	at      string // the block being told
	inSheet bool
}

// Look tells the expanded spec raw with the bundles in data. screens are the ids a link may open.
func Look(raw []byte, data map[string]json.RawMessage, screens []string) View {
	var s parsedScreen
	json.Unmarshal(raw, &s)
	v := View{ID: s.ID, Title: s.Title, Blocks: []BlockView{}}
	w := &viewer{v: &v, data: data, screens: map[string]bool{}}
	for _, id := range append(slices.Clone(cat.Links.Targets), screens...) {
		w.screens[id] = true
	}
	for _, n := range BlankNotes(raw) {
		at, msg, _ := strings.Cut(n, ": ")
		w.at = at
		w.check("data", "fix", at, "", msg)
	}
	all := ParseScreens([]json.RawMessage{raw})
	named := BundlesNamed(raw)
	for _, name := range sortedKeys(named) {
		if row, ok := data[name]; ok {
			for _, x := range all.DataWarnings(name, row) {
				w.check("data", "fix", name, "", x.Reason)
			}
		} else if name != "deck" {
			w.check("data", "fix", name, "", "the screen reads the bundle `"+name+"` and it was never put, so its place is empty")
		}
	}
	w.blocks(s.Blocks, "blocks")
	w.looks(s.Blocks, s.Title)
	v.Checks = checklist(v.Checks)
	return v
}

// checklist puts the findings in the order of CheckNames and adds ok for a check with none.
func checklist(found []Check) (out []Check) {
	for _, name := range CheckNames {
		n := len(out)
		for _, result := range []string{"fix", "look", "unknown"} {
			for _, c := range found {
				if c.Check == name && c.Result == result && len(out)-n < maxChecks/4 {
					out = append(out, c)
				}
			}
		}
		if len(out) == n && name == "theme" {
			out = append(out, Check{Check: name, Result: "unknown", Note: "colors and contrast in dark and light are only seen on the phone"})
		} else if len(out) == n {
			out = append(out, Check{Check: name, Result: "ok"})
		}
	}
	return out
}

// Tell adds findings the server made.
func (v *View) Tell(found ...Check) {
	v.Checks = checklist(append(slices.DeleteFunc(v.Checks, func(c Check) bool { return c.Result == "ok" }), found...))
}

func (w *viewer) check(name, result, at, text, note string) {
	c := Check{name, result, at, clip(text, 60), note}
	if !slices.Contains(w.v.Checks, c) {
		w.v.Checks = append(w.v.Checks, c)
	}
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// value is what a prop holds now: written into the spec, or read through {"$data"}. known is false for a deck value, which only the app has.
func (w *viewer) value(raw json.RawMessage) (val any, bound, known bool) {
	if len(raw) == 0 {
		return nil, false, true
	}
	json.Unmarshal(raw, &val)
	o, _ := val.(map[string]any)
	path, isRef := o["$data"].(string)
	if !isRef || len(o) != 1 {
		return w.fill(val), false, true
	}
	name, _, _ := strings.Cut(path, ".")
	if name == "deck" {
		return nil, true, false
	}
	var bundle any
	json.Unmarshal(w.data[name], &bundle)
	got, _ := resolve(bundle, path)
	return got, true, true
}

// fill replaces {"$data"} cells inside written rows.
func (w *viewer) fill(v any) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = w.fill(x)
		}
		return out
	case map[string]any:
		if _, ok := t["$data"].(string); ok && len(t) == 1 {
			raw, _ := json.Marshal(t)
			got, _, known := w.value(raw)
			if !known {
				return "(a value of the app)"
			}
			return got
		}
		out := make(map[string]any, len(t))
		for k, x := range t {
			if k == "sheet" {
				out[k] = x // read on its own when told
				continue
			}
			out[k] = w.fill(x)
		}
		return out
	}
	return v
}

func (w *viewer) text(raw json.RawMessage) string {
	v, _, known := w.value(raw)
	if !known {
		return "(a value of the app)"
	}
	return plain(v)
}

func plain(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return comma(t)
	case bool:
		return strconv.FormatBool(t)
	}
	return ""
}

// comma writes a number as the app does: thousands separated, two decimals at most.
func comma(f float64) string {
	s := strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64)
	neg := strings.HasPrefix(s, "-")
	whole, frac, dot := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if dot {
		whole += "." + frac
	}
	if neg {
		return "-" + whole
	}
	return whole
}

func (w *viewer) blocks(blocks []map[string]json.RawMessage, path string) {
	outer := w.data
	defer func() { w.data = outer }()
	for i, b := range blocks {
		at := fmt.Sprintf("%s[%d]", path, i)
		w.block(b, at)
		if typeOf(b) == "pick" {
			w.pick(b["items"])
		}
	}
}

func typeOf(b map[string]json.RawMessage) string {
	var typ string
	json.Unmarshal(b["type"], &typ)
	return typ
}

// pick lays the first choice's keys over its bundle, which is what the blocks below read until the person picks another.
func (w *viewer) pick(items json.RawMessage) {
	var ref struct {
		Data string `json:"$data"`
	}
	if json.Unmarshal(items, &ref) != nil || ref.Data == "" {
		return
	}
	name, _, _ := strings.Cut(ref.Data, ".")
	val, _, _ := w.value(items)
	list, _ := val.([]any)
	var bundle map[string]any
	if len(list) == 0 || json.Unmarshal(w.data[name], &bundle) != nil {
		return
	}
	first, _ := list[0].(map[string]any)
	for k, x := range first {
		if k != "key" && k != "label" {
			bundle[k] = x
		}
	}
	next := map[string]json.RawMessage{}
	for k, x := range w.data {
		next[k] = x
	}
	next[name], _ = json.Marshal(bundle)
	w.data = next
}

func (w *viewer) block(b map[string]json.RawMessage, at string) {
	typ := typeOf(b)
	w.at = at
	bv := BlockView{At: at, Type: typ}
	for _, key := range sortedKeys(b) {
		if say, ok := newProps[typ+"."+key]; ok {
			w.check("old-app", "look", at+"."+key, "", say)
		}
	}
	if bv.Hidden = w.hidden(b); bv.Hidden != "" {
		w.v.Blocks = append(w.v.Blocks, bv)
		return
	}
	add := func(parts ...string) {
		if s := strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " | "); s != "" {
			bv.Shows = append(bv.Shows, s)
		}
	}
	for _, key := range []string{"title", "text", "label", "value", "goal", "unit", "caption", "placeholder", "aLabel", "aValue", "bLabel", "bValue", "note"} {
		if _, ok := b[key]; ok {
			if _, known := propOf(typ, key); known {
				add(w.text(b[key]))
			}
		}
	}
	var notes bool
	json.Unmarshal(b["notes"], &notes)
	if notes {
		bv.Press = append(bv.Press, Press{"the pen button on top of the screen, or a row", "input", "opens a note to write in; the server saves it as a row, without you"})
	}
	key := "items"
	if typ == "table" {
		key = "rows"
	}
	if items, ok := b[key]; ok && typ != "agenda" {
		val, bound, known := w.value(items)
		rows, _ := val.([]any)
		bv.Rows = len(rows)
		if bound {
			bv.Empty = w.empty(b, typ)
		}
		switch {
		case !known:
			add("(rows the app fills)")
		case len(rows) == 0:
			add(cmp.Or(bv.Empty, "nothing"))
		default:
			bv.Press = append(bv.Press, w.rows(typ, at, b, rows, add)...)
		}
		if len(rows) > manyRows && slices.Contains([]string{"list", "table", "checklist", "timeline", "keyvalue", "status", "rank", "hbars"}, typ) {
			n := fmt.Sprintf("all %d rows are drawn one under another. Show the few that matter and link to a screen with the rest", len(rows))
			lim, _, _ := w.value(b["limit"])
			if n20, _ := lim.(float64); typ != "rank" || n20 > manyRows {
				w.check("many", "look", at, "", n)
			}
		}
	}
	bv.Press = append(bv.Press, w.press(b, typ, at)...)
	if slices.Contains(oneLiners, typ) {
		w.check("long-text", "unknown", at, "", "the app lays out the text of a "+typ+" by itself; long names may be cut")
	}
	w.v.Blocks = append(w.v.Blocks, bv)
}

func (w *viewer) hidden(b map[string]json.RawMessage) string {
	var path string
	if json.Unmarshal(b["hideWhenData"], &path) == nil && path != "" {
		if _, ok := w.data[path]; ok {
			return "hideWhenData: the bundle " + path + " is there"
		}
	}
	filled := func(key string) (string, bool) {
		var p string
		if json.Unmarshal(b[key], &p) != nil || p == "" {
			return "", false
		}
		ref, _ := json.Marshal(map[string]string{"$data": p})
		v, _, _ := w.value(ref)
		switch t := v.(type) {
		case nil:
			return p, false
		case []any:
			return p, len(t) > 0
		case string:
			return p, t != ""
		}
		return p, true
	}
	if p, on := filled("hideWhenFilled"); on {
		return "hideWhenFilled: " + p + " has something"
	}
	var hide bool
	json.Unmarshal(b["hideWhenEmpty"], &hide)
	if hide {
		if p, on := filled("showWhenFilled"); p != "" && on {
			return ""
		}
		for _, key := range []string{"items", "rows", "value", "text"} {
			if raw, ok := b[key]; ok {
				v, bound, known := w.value(raw)
				if list, isList := v.([]any); bound && known && (v == nil || isList && len(list) == 0) {
					return "hideWhenEmpty: nothing in it now"
				}
			}
		}
	}
	return ""
}

func (w *viewer) empty(b map[string]json.RawMessage, typ string) string {
	var hide bool
	json.Unmarshal(b["hideWhenEmpty"], &hide)
	if hide {
		return "the block goes away"
	}
	if t := w.text(b["emptyText"]); t != "" {
		return t
	}
	if _, takes := propOf(typ, "emptyText"); takes {
		w.check("empty", "look", w.at, "", `with no rows it says only "No data yet". Say in emptyText what will come here or what to do`)
	}
	return "No data yet"
}

// room is the width of a card's inside on a phone this wide.
func room(phone float64) float64 { return phone - 2*16 - 2*16 }

// sizes are the phones a text is tried on. What does not fit at the first is not tried on the others.
var sizes = []struct {
	check, result string
	phone, scale  float64
}{{"long-text", "fix", phoneWidth, 1}, {"narrow", "look", smallPhone, 1}, {"large-type", "look", phoneWidth, largeText}}

// cut reports text that does not fit. width gives the room on a phone of that width at that text scale.
func (w *viewer) cut(at, s string, t typeStyle, lines int, note string, width func(phone, scale float64) float64) {
	for _, c := range sizes {
		if s != "" && !fitsLines(s, t, c.scale, width(c.phone, c.scale), lines) {
			w.check(c.check, c.result, at, s, note)
			if c.check == "long-text" {
				return
			}
		}
	}
}

const (
	oneLine  = "it gets one line here and ends in …"
	twoLines = "it gets two lines here and ends in …"
)

func fixed(f float64) func(float64, float64) float64 {
	return func(phone, _ float64) float64 { return room(phone) - f }
}

// tagsWidth is what the small tags of a row take at the right of it.
func tagsWidth(v any, scale float64) float64 {
	list, _ := v.([]any)
	x := 0.0
	for i, g := range list {
		if i == 6 {
			break
		}
		s := plain(g)
		if o, ok := g.(map[string]any); ok {
			s = cmp.Or(plain(o["label"]), plain(o["text"]))
		}
		x += textWidth(s, captionText, scale) + 16 + 6
	}
	return x
}

func (w *viewer) rows(typ, at string, b map[string]json.RawMessage, rows []any, add func(...string)) (out []Press) {
	var big string
	json.Unmarshal(b["valueSize"], &big)
	var cols []any
	if typ == "table" {
		v, _, _ := w.value(b["columns"])
		cols, _ = v.([]any)
		names := make([]string, len(cols))
		for i, c := range cols {
			names[i] = plain(c)
			w.cut(fmt.Sprintf("%s.columns.%d", at, i), names[i], captionText, 1, oneLine, tableCell(len(cols), b["rowLinks"] != nil))
		}
		add(names...)
	}
	does := map[string]int{}
	for i, r := range rows {
		here := fmt.Sprintf("%s.items.%d", at, i)
		if typ == "table" {
			cells, _ := r.([]any)
			said := make([]string, len(cells))
			for j, c := range cells {
				said[j] = plain(c)
				w.cut(fmt.Sprintf("%s.rows.%d.%d", at, i, j), said[j], subText, 2, twoLines, tableCell(len(cols), b["rowLinks"] != nil))
			}
			if i < viewRows {
				add(said...)
			}
			continue
		}
		o, ok := r.(map[string]any)
		if !ok {
			continue
		}
		name := cmp.Or(plain(o["title"]), plain(o["label"]), plain(o["name"]))
		sub := cmp.Or(plain(o["reason"]), plain(o["subtitle"]), plain(o["note"]))
		linked := o["link"] != nil
		if i < viewRows {
			val := plain(o["value"])
			if u := plain(o["unit"]); u != "" && val != "" {
				val += " " + u
			}
			add(plain(o["date"]), plain(o["time"]), name, sub, val, plain(o["state"]))
		}
		w.wording(here, name, sub)
		switch typ {
		case "list":
			style := labelText
			if big == "big" {
				style = headlineText
			}
			width := func(phone, scale float64) float64 {
				x := room(phone)
				right := tagsWidth(o["tags"], scale)
				if v := plain(o["value"]); v != "" {
					right += textWidth(v, style, scale)
				}
				if right > 0 {
					x -= math.Min(right, x*0.7) + 12
				}
				if linked {
					x -= 20 + 12
				}
				return x
			}
			w.cut(here+".title", name, bodyText, 1, oneLine, width)
			w.cut(here+".subtitle", sub, subText, 2, twoLines, width)
			if !linked && looksPressable(name) {
				w.check("taps", "fix", here, name, "it reads like something to press or write in, and nothing happens. Use a part that does it (a list with notes: true takes text), or drop the row")
			}
		case "status":
			w.cut(here+".label", name, labelText, 1, oneLine, func(phone, scale float64) float64 {
				x := room(phone) - 12 - 16 - tagsWidth(o["tags"], scale)
				if s := plain(o["note"]); s != "" {
					x -= math.Min(textWidth(s, captionText, scale), x/2)
				}
				if linked {
					x -= 28
				}
				return x
			})
		case "rank":
			w.cut(here+".label", name, labelText, 1, oneLine, func(phone, scale float64) float64 {
				return room(phone) - 28 - 12 - 12 - textWidth(plain(o["value"]), labelText, scale) - tagsWidth(o["tags"], scale)
			})
			w.cut(here+".subtitle", sub, captionText, 1, oneLine, fixed(40))
		case "stats":
			var style string
			json.Unmarshal(b["style"], &style)
			if style == "tiles" {
				n := float64(min(len(rows), 3))
				w.cut(here+".label", name, captionText, 1, oneLine, func(phone, _ float64) float64 { return (phone-32-8*(n-1))/n - 24 })
			}
		case "checklist":
			if plain(o["say"]) == "" && plain(o["undo"]) == "" {
				w.check("taps", "look", here, name, "the person cannot press this check. Give the row say and undo, unless it only shows a result")
			} else {
				does["check"]++
			}
		}
		if p, ok := w.link(o["link"], "row "+strconv.Quote(clip(name, 30)), here); ok {
			if does[p.Does]++; does[p.Does] <= viewRows {
				out = append(out, p)
			}
		}
	}
	if does["check"] > 0 {
		out = append(out, Press{"the check of a row", "send", "it is checked at once and its say goes to you in a hidden conversation; put the new data yourself or the check comes back off"})
	}
	return out
}

func tableCell(cols int, chevron bool) func(float64, float64) float64 {
	return func(phone, _ float64) float64 {
		n, x := float64(max(cols, 1)), room(phone)
		if cols > 3 {
			x = math.Max(x, n*96)
		}
		if chevron {
			x -= 16 + 8
		}
		return (x - 8*(n-1)) / n
	}
}

// link tells a link in any of its forms: {"to"}, {"sheet"}, or an address.
func (w *viewer) link(v any, on, at string) (Press, bool) {
	switch l := v.(type) {
	case string:
		return Press{on, "url", "opens " + clip(l, 80)}, l != ""
	case map[string]any:
		if sheet, ok := l["sheet"].([]any); ok {
			return Press{on, "sheet", "a sheet comes up: " + w.sheet(sheet, at)}, true
		}
		if u := plain(l["url"]); u != "" {
			return Press{on, "url", "opens " + clip(u, 80)}, true
		}
		if to := plain(l["to"]); to != "" {
			return w.to(to, on, at), true
		}
	}
	return Press{}, false
}

func (w *viewer) to(id, on, at string) Press {
	if !w.screens[id] {
		w.check("no-link", "fix", at, id, "there is no screen "+id+" to open")
		return Press{on, "nothing", "the screen " + id + " does not exist"}
	}
	return Press{on, "screen", "opens the screen " + id}
}

// sheet tells the blocks of a sheet in one line and checks them like the screen's own.
func (w *viewer) sheet(list []any, at string) string {
	if w.inSheet {
		return fmt.Sprintf("%d blocks", len(list))
	}
	raw, _ := json.Marshal(list)
	var blocks []map[string]json.RawMessage
	json.Unmarshal(raw, &blocks)
	in := *w
	inner := View{}
	in.v, in.inSheet = &inner, true
	in.blocks(blocks, at+".sheet")
	for _, c := range inner.Checks {
		w.check(c.Check, c.Result, c.At, c.Text, c.Note)
	}
	var said []string
	for _, b := range inner.Blocks {
		said = append(said, b.Type+" "+strings.Join(b.Shows, ", "))
		for _, p := range b.Press {
			said = append(said, "["+p.On+": "+p.Does+"]")
		}
	}
	return clip(strings.Join(said, "; "), 240)
}

func (w *viewer) press(b map[string]json.RawMessage, typ, at string) (out []Press) {
	if v, ok := b["link"]; ok {
		var l any
		json.Unmarshal(v, &l)
		on := "the title"
		if slices.Contains([]string{"stat", "stats", "progress", "spark", "gauge", "callout", "image"}, typ) {
			on = "the card"
		}
		if p, ok := w.link(l, on, at); ok {
			out = append(out, p)
		}
	}
	if typ == "table" {
		v, _, _ := w.value(b["rowLinks"])
		links, _ := v.([]any)
		for i, l := range links {
			if p, ok := w.link(l, fmt.Sprintf("row %d", i), fmt.Sprintf("%s.rowLinks.%d", at, i)); ok && len(out) < viewRows {
				out = append(out, p)
			}
		}
	}
	if typ == "list" && b["remove"] != nil {
		out = append(out, Press{"a row swiped away", "send", "the row goes and its removal is told to you in a hidden conversation"})
	}
	label := w.text(b["label"])
	switch typ {
	case "link":
		out = append(out, Press{"the card", "url", "opens " + clip(w.text(b["url"]), 80)})
	case "button":
		out = append(out, w.button(b, label, at))
	case "refresh":
		var style string
		json.Unmarshal(b["style"], &style)
		on := cmp.Or(label, "refresh")
		switch {
		case b["routine"] != nil:
			out = append(out, Press{on, "run", "runs the routine " + w.text(b["routine"])})
		case b["say"] != nil:
			out = append(out, Press{on, "send", "sends you " + strconv.Quote(clip(w.text(b["say"]), 80)) + " at once, and you put the data"})
		default:
			out = append(out, Press{on, "run", "asks for new values without a conversation"})
		}
	}
	return out
}

var writes = regexp.MustCompile(`(?i)(적기|쓰기|기록|입력|추가|체크|저장|완료|했어요|\b(add|write|log|save|check|record|enter|done)\b)`)
var starts = regexp.MustCompile(`(?i)시작|\bstart`)

func (w *viewer) button(b map[string]json.RawMessage, label, at string) Press {
	on := strconv.Quote(label)
	small := w.text(b["size"]) == "small"
	pad := 32.0
	if small {
		pad = 28
	}
	w.cut(at, label, buttonText, 1, "the label takes a second line and the button has room for one", func(phone, _ float64) float64 { return phone - 32 - pad })
	var sheet []any
	if json.Unmarshal(b["sheet"], &sheet) == nil && sheet != nil {
		return Press{on, "sheet", "a sheet comes up: " + w.sheet(sheet, at)}
	}
	if to := w.text(b["open"]); to != "" {
		return w.to(to, on, at)
	}
	var chat, quiet bool
	json.Unmarshal(b["chat"], &chat)
	json.Unmarshal(b["quiet"], &quiet)
	say := strconv.Quote(clip(w.text(b["say"]), 80))
	if quiet && !chat {
		ask := "after asking the person"
		if b["undo"] != nil {
			ask = "at once, with an undo"
		}
		return Press{on, "send", "sends you " + say + " in a hidden conversation " + ask + "; the screen changes only when you put data"}
	}
	then := "opens a new conversation with " + say + " written in; the person still has to send it, and nothing changes on this screen"
	if chat {
		then = "opens this screen's own chat with " + say + " written in"
	}
	if writes.MatchString(label) {
		result := "fix"
		if starts.MatchString(label) { // starting to keep something is what a first conversation does
			result = "look"
		}
		w.check("taps", result, at, label, "the label promises to write something down here, but it only opens a chat. Use a part that takes it, or name the button after the chat")
	}
	return Press{on, "chat", then}
}

var (
	pressable = regexp.MustCompile(`(?i)^\s*([+＋☐□○✓✔]|\[ ?\])|(적기|입력하기|추가하기|누르세요|눌러 ?주세요|선택하세요|여기에)\s*$|\b(tap|press|click) (here|to)\b`)
	joined    = regexp.MustCompile(`\S\s+[·•|]\s+\S|\S·\S`)
)

func looksPressable(s string) bool { return pressable.MatchString(s) }

func hasEmoji(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x1F300 && r <= 0x1FAFF || r >= 0x2600 && r <= 0x27BF })
}

// wording checks the texts of one row or head.
func (w *viewer) wording(at, name, sub string) {
	for _, s := range []string{name, sub} {
		if joined.MatchString(s) {
			w.check("wording", "look", at, s, "several values are joined into one text with a dot or a bar. Give each its own field, or a comma")
		}
		if hasEmoji(s) {
			w.check("wording", "look", at, s, "an emoji stands in for an icon. Leave it out, or use an icon the catalog has")
		}
	}
}

// looks checks what can be counted of the way a screen looks.
func (w *viewer) looks(blocks []map[string]json.RawMessage, title string) {
	w.wording("title", title, "")
	var primary, heroes []string
	colors := map[string]bool{}
	run := map[string]bool{} // text sizes of heading and text blocks one under another
	for i, b := range blocks {
		typ, at := typeOf(b), fmt.Sprintf("blocks[%d]", i)
		if w.hiddenAt(at) {
			continue
		}
		head := cmp.Or(w.text(b["title"]), w.text(b["label"]), w.text(b["text"]))
		w.wording(at, head, "")
		if w.text(b["kind"]) == "primary" {
			primary = append(primary, at)
		}
		if slices.Contains([]string{"stat", "gauge", "countdown"}, typ) {
			heroes = append(heroes, at)
		}
		if i == 0 && head != "" && head == title {
			w.check("wording", "look", at, head, "the screen's title is already on top; the first block says it again")
		}
		size := ""
		switch typ {
		case "heading":
			size = "heading"
		case "text":
			size = cmp.Or(w.text(b["size"]), "body")
		default:
			clear(run)
		}
		if size != "" {
			if run[size] = true; len(run) == 3 {
				w.check("type-sizes", "look", at, "", "three text sizes stand one under another. Two are enough: a heading and one size of text")
			}
		}
		whole, _ := json.Marshal(b)
		for _, m := range colorProp.FindAllSubmatch(whole, -1) {
			colors[string(m[1])] = true
		}
	}
	if len(primary) > 1 {
		w.check("emphasis", "fix", strings.Join(primary, ", "), "", "more than one button is primary. Keep it for the one thing this screen is for")
	}
	if len(heroes) > 2 {
		w.check("emphasis", "look", strings.Join(heroes, ", "), "", "many large numbers compete. Keep one large and put the rest in stats or keyvalue")
	}
	if len(colors) > 3 {
		w.check("emphasis", "look", "blocks", strings.Join(sortedKeys(colors), ", "), "the spec sets many colors by hand. Leave them out where color carries no meaning")
	}
}

var colorProp = regexp.MustCompile(`"color":"([^"]+)"`)

func (w *viewer) hiddenAt(at string) bool {
	return slices.ContainsFunc(w.v.Blocks, func(b BlockView) bool { return b.At == at && b.Hidden != "" })
}

// LinkTargets lists the screen ids a spec opens when pressed: {"to"} in a link and a button's open.
func LinkTargets(raw []byte) []string {
	var v any
	json.Unmarshal(raw, &v)
	var out []string
	add := func(x any) {
		if id, ok := x.(string); ok && id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	var walk func(x any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			if l, ok := t["link"].(map[string]any); ok {
				add(l["to"])
			}
			if t["type"] == "button" {
				add(t["open"])
			}
			if links, ok := t["rowLinks"].([]any); ok {
				for _, l := range links {
					if m, ok := l.(map[string]any); ok {
						add(m["to"])
					}
				}
			}
			for _, k := range sortedKeys(t) {
				walk(t[k])
			}
		case []any:
			for _, y := range t {
				walk(y)
			}
		}
	}
	walk(v)
	return out
}

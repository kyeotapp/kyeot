package uicatalog

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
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

	bound bool // it reads bundles, so its rows and texts change without a new spec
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
	viewRows    = 5
	manyRows    = 20
	maxPerCheck = 10
	maxWork     = 40000 // rows, with a block as blockWork of them. The report is made under the server's lock
	blockWork   = 20
	phoneWidth  = 393
	smallPhone  = 320
	largeText   = 1.3
)

// newProps are props the last released apps do not know, with what those draw instead.
var newProps = map[string]string{
	"list.notes": "an older app draws a plain list and no way to write in it. Keep it, and tell the person their app may need an update",
}

// How the app lays out a part's texts.
const (
	fitted = "measured" // may end in …, and is measured here
	wraps  = "wraps"    // takes more lines, or a number that shrinks: never cut
	byApp  = "app"      // one line in room only the app knows
)

// layouts is every part of the catalog. A part missing here is told as unknown, never as ok.
var layouts = map[string]string{
	"list": fitted, "table": fitted, "status": fitted, "rank": fitted, "stats": fitted, "button": fitted, "refresh": fitted, "compare": fitted,
	"heading": wraps, "text": wraps, "stat": wraps, "progress": wraps, "badges": wraps, "checklist": wraps, "timeline": wraps, "keyvalue": wraps,
	"callout": wraps, "image": wraps, "countdown": wraps, "divider": wraps,
	"agenda": byApp, "connections": byApp, "donut": byApp, "funnel": byApp, "hbars": byApp, "scatter": byApp, "treemap": byApp, "stackbars": byApp,
	"groupbars": byApp, "line": byApp, "area": byApp, "bars": byApp, "heatmap": byApp, "calendar": byApp, "gauge": byApp, "spark": byApp,
	"link": byApp, "search": byApp, "pick": byApp, "rooms": byApp, "routines": byApp, "costs": byApp, "period": byApp, "budget": byApp,
}

// charts color their marks to tell them apart, so their colors are not emphasis.
var charts = []string{"bars", "hbars", "line", "area", "stackbars", "groupbars", "spark", "donut", "gauge", "heatmap", "calendar", "scatter", "funnel", "treemap", "rank"}

type viewer struct {
	v       *View
	data    map[string]json.RawMessage
	base    map[string]json.RawMessage // data without the choice of a pick: what a sheet reads
	screens map[string]bool
	at      string // the block being told
	inSheet bool
	told    map[Check]bool
	work    *int // what is left of maxWork, shared with sheets
	texts   map[string]textKind
	parsed  map[string]any // bundles by their text: every prop that reads one would parse it again
}

// Look tells the expanded spec raw with the bundles in data. screens are the ids a link may open.
func Look(raw []byte, data map[string]json.RawMessage, screens []string) View {
	var s parsedScreen
	json.Unmarshal(raw, &s)
	v := View{ID: s.ID, Title: s.Title, Blocks: []BlockView{}}
	w := &viewer{v: &v, data: data, base: data, screens: map[string]bool{}, told: map[Check]bool{}, work: new(int), parsed: map[string]any{}, texts: map[string]textKind{}}
	*w.work = maxWork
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
	v.bound = len(named) > 0
	w.blocks(s.Blocks, "blocks")
	if *w.work < 0 {
		for _, name := range []string{"long-text", "narrow", "large-type", "no-link", "taps", "wording"} {
			w.check(name, "unknown", "blocks", "", "there is too much on this screen to read it all, so some rows or sheets were not checked. Show fewer rows")
		}
	}
	blank := !slices.ContainsFunc(v.Blocks, func(b BlockView) bool { return b.Hidden == "" && b.Type != "divider" })
	if len(s.Blocks) > 0 && (blank || !slices.ContainsFunc(s.Blocks, func(b map[string]json.RawMessage) bool { return !vanishes(b) })) {
		w.check("empty", "fix", "blocks", "", "every block goes away when it has nothing, so the person gets a blank screen. Let one stay, with emptyText that says what will come")
	}
	w.looks(s.Blocks, s.Title)
	v.checklist(v.Checks)
	return v
}

// vanishes: the block draws nothing of its own once its data is empty.
func vanishes(b map[string]json.RawMessage) bool {
	switch typeOf(b) {
	case "divider", "pick", "search":
		return true
	}
	return hidesEmpty(b) && slices.ContainsFunc(emptyKeys(typeOf(b)), func(key string) bool { return dataPath(b[key]) != "" })
}

// nowOnly are the checks another row or a longer text can turn from ok.
var nowOnly = []string{"many", "long-text", "narrow", "large-type"}

// checklist sets the findings in the order of CheckNames and adds ok for a check with none.
func (v *View) checklist(found []Check) {
	var out []Check
	for _, name := range CheckNames {
		n, more := len(out), 0
		for _, result := range []string{"fix", "look", "unknown"} {
			for _, c := range found {
				if c.Check != name || c.Result != result {
					continue
				}
				if len(out)-n == maxPerCheck {
					more++
					continue
				}
				out = append(out, c)
			}
		}
		if more > 0 {
			out[len(out)-1].Note += fmt.Sprintf(" (and %d more places with this check, not listed)", more)
		}
		if len(out) == n && name == "theme" {
			out = append(out, Check{Check: name, Result: "unknown", Note: "colors and contrast in dark and light are only seen on the phone"})
		} else if len(out) == n {
			c := Check{Check: name, Result: "ok"}
			if v.bound && slices.Contains(nowOnly, name) {
				c.Note = "with the data it has now; more rows or longer text later are not tried"
			}
			out = append(out, c)
		}
	}
	v.Checks = out
}

// Tell adds findings the server made.
func (v *View) Tell(found ...Check) {
	v.checklist(append(slices.DeleteFunc(v.Checks, func(c Check) bool { return c.Result == "ok" }), found...))
}

// spend takes n of the work left and reports whether there was any.
func (w *viewer) spend(n int) bool {
	*w.work -= n
	return *w.work >= 0
}

func (w *viewer) check(name, result, at, text, note string) {
	c := Check{name, result, at, clip(text, 60), note}
	if !w.told[c] {
		w.told[c] = true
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
	bundle, ok := w.parsed[string(w.data[name])]
	if !ok {
		json.Unmarshal(w.data[name], &bundle)
		w.parsed[string(w.data[name])] = bundle
	}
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
				return appValue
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

// bindRow reads the {"$data"} cells of a row that came from a bundle: one level, as the app does. One that leads nowhere stays.
func (w *viewer) bindRow(o map[string]any) map[string]any {
	out, cloned := o, false
	for k, x := range o {
		ref, _ := x.(map[string]any)
		if _, ok := ref["$data"].(string); !ok || len(ref) != 1 {
			continue
		}
		raw, _ := json.Marshal(ref)
		got, _, known := w.value(raw)
		if !known {
			got = appValue
		}
		if got == nil {
			continue
		}
		if !cloned {
			out, cloned = maps.Clone(o), true
		}
		out[k] = got
	}
	return out
}

func (w *viewer) text(raw json.RawMessage) string {
	v, _, known := w.value(raw)
	if !known {
		return appValue
	}
	return plain(v)
}

func plain(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return formatValue(t, "", nil)
	case bool:
		return strconv.FormatBool(t)
	}
	return ""
}

func (w *viewer) blocks(blocks []map[string]json.RawMessage, path string) {
	outer := w.data
	defer func() { w.data = outer }()
	entries := map[string]bool{}
	for _, b := range blocks {
		if p := stringOf(b["hideWhenFilled"]); p != "" {
			entries[p] = true
		}
	}
	for i, b := range blocks {
		if !w.spend(blockWork) {
			return
		}
		at := fmt.Sprintf("%s[%d]", path, i)
		w.block(b, at, entries)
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
	path := dataPath(items)
	if path == "" || path == "reading.topics" { // the app puts a choice for all topics first, and that one reads the bundle's own lists
		return
	}
	name, _, _ := strings.Cut(path, ".")
	val, _, _ := w.value(items)
	list, _ := val.([]any)
	var bundle map[string]any
	if len(list) == 0 || !w.spend(len(w.data[name])/100) || json.Unmarshal(w.data[name], &bundle) != nil {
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

func (w *viewer) block(b map[string]json.RawMessage, at string, entries map[string]bool) {
	typ := typeOf(b)
	w.at = at
	bv := BlockView{At: at, Type: typ}
	for _, key := range sortedKeys(b) {
		if say, ok := newProps[typ+"."+key]; ok {
			w.check("old-app", "look", at+"."+key, "", say)
		}
	}
	bv.Hidden = w.hidden(b, entries)
	w.hexes(b, at)
	add := func(parts ...string) {
		if s := strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " | "); s != "" {
			bv.Shows = append(bv.Shows, s)
		}
	}
	decimals, _, _ := w.value(b["decimals"])
	for _, key := range []string{"title", "text", "label", "value", "goal", "unit", "caption", "placeholder", "aLabel", "aValue", "bLabel", "bValue", "note"} {
		p, known := propOf(typ, key)
		if _, ok := b[key]; !ok || !known {
			continue
		}
		if key == "unit" && (b["value"] != nil || b["aValue"] != nil || slices.Contains(chartRows, typ)) {
			continue // written with each number
		}
		if p.Kind != "number" {
			add(w.text(b[key]))
			continue
		}
		v, _, known := w.value(b[key])
		if _, isNumber := v.(float64); known && !isNumber && typ == "spark" && b["emptyText"] != nil {
			continue // the app may say emptyText in its place
		}
		if known {
			add(formatValue(v, w.text(b["unit"]), decimals))
		} else {
			add(w.text(b[key]))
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
	if l := layouts[typ]; l != fitted && l != wraps {
		for _, c := range sizes {
			w.check(c.check, "unknown", at, "", "the app lays out the text of a "+typ+" by itself; long text may be cut")
		}
	}
	if typ == "compare" {
		for _, key := range []string{"aLabel", "bLabel"} {
			w.cut(at+"."+key, w.text(b[key]), subText, 1, oneLine, func(phone, scale float64) float64 {
				return (room(phone)-2*12-textWidth("vs", captionText, scale))/2 - 8 - 6
			})
		}
	}
	w.wording(at, w.text(b["emptyText"]), w.text(b["note"]))
	if bv.Hidden != "" { // checked, since it is drawn as soon as its data changes, but nobody sees or presses it now
		bv.Shows, bv.Press = nil, nil
	}
	w.v.Blocks = append(w.v.Blocks, bv)
}

// hidden says why the app leaves the block out now, "" when it draws it (leftOut in the app's ui/tabNow.ts, testdata/shared/hidden_blocks.json).
// entries are the hideWhenFilled paths of the blocks beside it. A deck value is only in the app, so a block that reads one counts as drawn.
func (w *viewer) hidden(b map[string]json.RawMessage, entries map[string]bool) string {
	if name := stringOf(b["hideWhenData"]); name != "" {
		if _, ok := w.data[name]; ok {
			return "hideWhenData: the bundle " + name + " is there"
		}
	}
	if p := stringOf(b["hideWhenFilled"]); w.filled(p) {
		return "hideWhenFilled: " + p + " has something"
	}
	if p := stringOf(b["showWhenFilled"]); entries[p] && !w.filled(p) {
		return "showWhenFilled: " + p + " has nothing, and the block with hideWhenFilled stands in its place"
	}
	if typeOf(b) == "pick" && w.noChoice(b["items"]) {
		return "pick: there are not two choices to pick from"
	}
	if !w.goesWhenEmpty(b) {
		return ""
	}
	for _, key := range emptyKeys(typeOf(b)) {
		v, _, known := w.value(b[key])
		list, _ := v.([]any)
		_, has := v.(float64)
		if p, _ := propOf(typeOf(b), key); p.Kind == "items" {
			has = len(list) > 0
		}
		if known && !has {
			return "hideWhenEmpty: nothing in it now"
		}
	}
	return ""
}

// noChoice: the app draws no pick with fewer than two choices, nor the reading topics once they are turned off.
func (w *viewer) noChoice(items json.RawMessage) bool {
	v, _, known := w.value(items)
	list, _ := v.([]any)
	n := len(list)
	if dataPath(items) == "reading.topics" {
		on, _, _ := w.value(json.RawMessage(`{"$data":"reading.categoriesEnabled"}`))
		if on == false {
			return true
		}
		if n > 0 && !slices.ContainsFunc(list, isAllTopics) {
			n++ // the app adds one for all topics
		}
	}
	return known && n < 2
}

func isAllTopics(x any) bool {
	o, _ := x.(map[string]any)
	return slices.ContainsFunc([]string{"key", "label"}, func(k string) bool {
		s, _ := o[k].(string)
		s = strings.ToLower(strings.TrimSpace(s))
		return s == "all" || s == "전체"
	})
}

// filled reports whether the bundle path holds something: a list or object with items, a text, a number or true.
func (w *viewer) filled(path string) bool {
	if !strings.Contains(path, ".") {
		return false
	}
	ref, _ := json.Marshal(map[string]string{"$data": path})
	v, _, _ := w.value(ref)
	switch t := v.(type) {
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	case string:
		return strings.TrimSpace(t) != ""
	case bool:
		return t
	case float64:
		return true
	}
	return false
}

// goesWhenEmpty: hideWhenEmpty counts for the block now.
func (w *viewer) goesWhenEmpty(b map[string]json.RawMessage) bool {
	return hidesEmpty(b) && !w.filled(stringOf(b["showWhenFilled"]))
}

// hidesEmpty: the block has hideWhenEmpty, and is no list rows are moved into by the person's marks: the app keeps that one.
func hidesEmpty(b map[string]json.RawMessage) bool {
	var hide bool
	json.Unmarshal(b["hideWhenEmpty"], &hide)
	return hide && !slices.Contains([]string{"reading.saved", "reading.read", "reading.archive"}, dataPath(b["items"]))
}

// emptyKeys are the props hideWhenEmpty looks at: the lists the part needs, or its numbers when it needs no list.
func emptyKeys(typ string) (keys []string) {
	for _, kind := range []string{"items", "number"} {
		for key, p := range cat.Components[typ].Props {
			if p.Required && p.Kind == kind {
				keys = append(keys, key)
			}
		}
		if keys != nil {
			break
		}
	}
	return keys
}

func stringOf(raw json.RawMessage) (s string) {
	json.Unmarshal(raw, &s)
	return s
}

// dataPath is the path of a {"$data"} prop, "" for any other.
func dataPath(raw json.RawMessage) string {
	var ref struct {
		Data string `json:"$data"`
	}
	json.Unmarshal(raw, &ref)
	return ref.Data
}

func (w *viewer) empty(b map[string]json.RawMessage, typ string) string {
	if w.goesWhenEmpty(b) {
		return "the block goes away"
	}
	if t := w.text(b["emptyText"]); t != "" {
		return t
	}
	if p := dataPath(b["items"]); p == "reading.read" || p == "reading.archive" {
		return "「읽었어요」를 누른 글이 여기 모여요" // the app's own words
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

// tagTexts are the texts of a row's small tags, as many as the app draws.
func tagTexts(v any) (out []string) {
	list, _ := v.([]any)
	for _, g := range list[:min(len(list), 6)] {
		s := written(g)
		if o, ok := g.(map[string]any); ok {
			s = cmp.Or(written(o["label"]), written(o["text"]))
		}
		out = append(out, s)
	}
	return out
}

// tagsWidth is what the small tags of a row take at the right of it.
func tagsWidth(v any, scale float64) float64 {
	x := 0.0
	for _, s := range tagTexts(v) {
		x += textWidth(s, captionText, scale) + 16 + 6
	}
	return x
}

func (w *viewer) rows(typ, at string, b map[string]json.RawMessage, rows []any, add func(...string)) (out []Press) {
	var big string
	json.Unmarshal(b["valueSize"], &big)
	var cols []any
	unit := w.text(b["unit"])
	decimals, _, _ := w.value(b["decimals"])
	number := func(v any) string {
		if _, ok := v.(float64); ok {
			return formatValue(v, "", decimals)
		}
		return plain(v)
	}
	bound := dataPath(b["items"]) != ""
	if typ == "table" {
		v, _, _ := w.value(b["columns"])
		cols, _ = v.([]any)
		names := make([]string, len(cols))
		for i, c := range cols {
			names[i] = number(c)
			w.cut(fmt.Sprintf("%s.columns.%d", at, i), names[i], captionText, 1, oneLine, tableCell(len(cols), b["rowLinks"] != nil))
		}
		add(names...)
	}
	does := map[string]int{}
	for i, r := range rows {
		if !w.spend(1) {
			break
		}
		here := fmt.Sprintf("%s.items.%d", at, i)
		if typ == "table" {
			cells, _ := r.([]any)
			said := make([]string, len(cells))
			for j, c := range cells {
				said[j] = number(c)
				w.wording(fmt.Sprintf("%s.rows.%d.%d", at, i, j), said[j])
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
		if bound {
			o = w.bindRow(o)
		}
		word := written
		if slices.Contains([]string{"badges", "checklist", "timeline", "keyvalue", "status"}, typ) {
			word = plain // these write any number with commas
		}
		name := cmp.Or(word(o["title"]), word(o["label"]), word(o["name"]))
		sub := cmp.Or(word(o["reason"]), word(o["subtitle"]), word(o["note"]))
		value := rowValue(typ, o, unit, decimals)
		linked := o["link"] != nil
		if i < viewRows {
			add(plain(o["date"]), plain(o["time"]), name, sub, value, plain(o["state"]))
		}
		w.hex(here, plain(o["color"]))
		alert, _ := o["alert"].(map[string]any)
		w.wording(here, append(tagTexts(o["tags"]), name, sub, value, plain(o["state"]), plain(alert["text"]))...)
		switch typ {
		case "list":
			style := labelText
			if big == "big" {
				style = headlineText
			}
			width := func(phone, scale float64) float64 {
				x := room(phone)
				right := tagsWidth(o["tags"], scale)
				if value != "" {
					right += textWidth(value, style, scale)
				}
				if right > 0 {
					x -= right + 12 // the value keeps its width and the title gives way
				}
				if linked {
					x -= 20 + 12
				}
				return x
			}
			w.cut(here+".title", name, bodyText, 1, oneLine, width)
			w.cut(here+".subtitle", sub, subText, 2, twoLines, width)
			w.cut(here+".alert", plain(alert["text"]), subText, 2, twoLines, func(phone, scale float64) float64 { return width(phone, scale) - 6 - 6 })
			w.cut(here+".value", value, style, 1, oneLine, func(phone, scale float64) float64 {
				x := room(phone) - 12 - tagsWidth(o["tags"], scale)
				if linked {
					x -= 20 + 12
				}
				return x
			})
			if !linked && w.kind(name).pressable {
				w.check("taps", "fix", here, name, "it reads like something to press or write in, and nothing happens. Use a part that does it (a list with notes: true takes text), or drop the row")
			}
		case "status":
			said, aside := plain(o["state"]), plain(o["note"])
			var showNote *bool
			if json.Unmarshal(b["showNote"], &showNote); showNote != nil && !*showNote {
				aside = ""
			}
			if slices.Contains([]string{"ok", "warn", "danger", "off"}, said) { // a lamp, not a text
				said = ""
			}
			// the name and what stands at its right shrink together: past the row's width both end in …
			w.cut(here, name, labelText, 1, "the name shares one line with the state and the note, and they end in …", func(phone, scale float64) float64 {
				x := room(phone) - 12 - 16 - tagsWidth(o["tags"], scale) - max(textWidth(said, labelText, scale), textWidth(aside, captionText, scale))
				if linked {
					x -= 28
				}
				return x
			})
		case "rank":
			w.cut(here+".label", name, labelText, 1, oneLine, func(phone, scale float64) float64 {
				return room(phone) - 28 - 12 - 12 - textWidth(value, labelText, scale) - tagsWidth(o["tags"], scale)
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
	in.v, in.data, in.inSheet, in.told = &inner, w.base, true, map[Check]bool{}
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

func noRows(v any) bool {
	rows, _ := v.([]any)
	return len(rows) == 0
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
	if rows, _, known := w.value(b["items"]); typ == "list" && b["fold"] != nil && known && !noRows(rows) {
		then := "the rows fold away and the title and row count stay; the phone remembers it"
		if w.text(b["fold"]) == "closed" {
			then = "the rows unfold; until the first press only the title and row count show; the phone remembers it"
		}
		out = append(out, Press{"the fold button on the title row", "nothing", then})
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
		switch style {
		case "icon": // the label is only for a screen reader
		case "text":
			w.cut(at, label, captionText, 1, oneLine, func(phone, _ float64) float64 { return phone - 32 })
		default:
			w.cut(at, label, buttonText, 1, oneLine, func(phone, _ float64) float64 { return phone - 32 - 32 })
		}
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

// A label promises to write something down here, unless it asks, reads or removes ("Delete done", "기록 보기", "Ask to add a habit").
var (
	writes     = regexp.MustCompile(`(?i)(적기|적어|쓰기|기록|입력|추가|체크|저장|완료(하기|\s?처리)?[!.]?\s*$|했어요|\b(add|write|log|save|check[ -](in|off)|record|enter)\b|\bdone[!.]?\s*$)`)
	writesLast = regexp.MustCompile(`(추가|저장|입력|적기|쓰기|기록)(하기)?[!.]?\s*$`)
	notWrites  = regexp.MustCompile(`(?i)(지우|지워|삭제|비우|숨기|보여|찾기|분석|요약|정리|열기|갱신|최고|물어|질문|도와|(^|[^해어아여려\s])\s*보기|\b(delete|remove|clear|hide|show|view|see|open|find|review|summari[sz]e|analy[sz]e|ask|help|log (in|out)|record high)\b)`)
	readOnly   = regexp.MustCompile(`(삭제|갱신|최고)`) // "최고 기록" names a thing, and its last word promises nothing
	joinedActs = regexp.MustCompile(`(?i)\s+(?:and|then|&)\s+|해서\s+|하고\s+`)
)

func promisesToWrite(label string) bool {
	return slices.ContainsFunc(joinedActs.Split(label, -1), func(act string) bool {
		if writesLast.MatchString(act) && !readOnly.MatchString(act) {
			return true
		}
		return writes.MatchString(act) && !notWrites.MatchString(act)
	})
}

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
	if promisesToWrite(label) {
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

type textKind struct{ pressable, joined, emoji, mark bool }

// kind judges a text once: many lists may show the same bundle, and matching patterns is most of the work.
func (w *viewer) kind(s string) textKind {
	k, ok := w.texts[s]
	if !ok {
		k = textKind{pressable.MatchString(s), joined.MatchString(s), hasEmoji(s), strings.ContainsAny(s, checkMarks)}
		w.texts[s] = k
	}
	return k
}

const checkMarks = "☐☑☒✓✔✕✖✗✘"

func hasEmoji(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return (r >= 0x1F300 && r <= 0x1FAFF || r >= 0x2600 && r <= 0x27BF) && !strings.ContainsRune(checkMarks, r)
	})
}

// wording checks the texts of one row or block.
func (w *viewer) wording(at string, texts ...string) {
	for _, s := range texts {
		k := w.kind(s)
		if k.mark {
			w.check("wording", "look", at, s, "a check mark is typed as text. Use a checklist, or a status with a state")
		}
		if k.joined {
			w.check("wording", "look", at, s, "several values are joined into one text with a dot or a bar. Give each its own field, or a comma")
		}
		if k.emoji {
			w.check("wording", "look", at, s, "an emoji stands in for an icon. Leave it out, or use an icon the catalog has")
		}
	}
}

// looks checks what can be counted of the way a screen looks.
func (w *viewer) looks(blocks []map[string]json.RawMessage, title string) {
	w.wording("title", title)
	var primary, heroes []string
	var colored []string
	run := map[string]bool{} // text sizes of heading and text blocks one under another
	for i, b := range blocks {
		typ, at := typeOf(b), fmt.Sprintf("blocks[%d]", i)
		head := cmp.Or(w.text(b["title"]), w.text(b["label"]), w.text(b["text"]))
		w.wording(at, head)
		if w.hiddenAt(at) { // what stands together on the screen is judged by what is drawn
			continue
		}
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
		if w.text(b["color"]) != "" && typ != "divider" && !slices.Contains(charts, typ) {
			colored = append(colored, at)
		}
	}
	if len(primary) > 1 {
		w.check("emphasis", "fix", strings.Join(primary, ", "), "", "more than one button is primary. Keep it for the one thing this screen is for")
	}
	if len(heroes) > 2 {
		w.check("emphasis", "look", strings.Join(heroes, ", "), "", "many large numbers compete. Keep one large and put the rest in stats or keyvalue")
	}
	if len(colored) > 1 {
		w.check("emphasis", "look", strings.Join(colored, ", "), "", "more than one block has a color of its own. Keep it for the one that matters most, and leave the rest to the app")
	}
}

var hexProp = regexp.MustCompile(`"[A-Za-z]*[cC]olor[A-Za-z]*":"(#[0-9A-Fa-f]{6})"`)

// The app's card in light and in dark, as relative luminance (theme.tsx surface: #FFFFFF, #212126).
const (
	lightCard = 1.0
	darkCard  = 0.0156
	minSeen   = 3 // the WCAG floor for graphics and large text
)

// hexes checks the fixed colors of a block against the card of both modes. Names change with the mode; a fixed one does not.
func (w *viewer) hexes(b map[string]json.RawMessage, at string) {
	if typeOf(b) == "divider" { // a line is meant to be faint
		return
	}
	spec, _ := json.Marshal(b)
	for _, m := range hexProp.FindAllSubmatch(spec, -1) {
		w.hex(at, string(m[1]))
	}
	if v, bound, _ := w.value(b["series"]); bound {
		list, _ := v.([]any)
		for i, x := range list {
			if o, _ := x.(map[string]any); w.spend(1) {
				w.hex(fmt.Sprintf("%s.series.%d", at, i), plain(o["color"]))
			}
		}
	}
}

func (w *viewer) hex(at, color string) {
	if hexColor.MatchString(color) {
		l := luminance(color)
		for mode, card := range map[string]float64{"light": lightCard, "dark": darkCard} {
			if c := (max(l, card) + 0.05) / (min(l, card) + 0.05); c < minSeen {
				w.check("theme", "fix", at, color, fmt.Sprintf("in %s mode it hardly shows on the card (contrast %.1f, under %d). Use a color name, which changes with the mode", mode, c, minSeen))
			}
		}
	}
}

func luminance(hex string) float64 {
	n, _ := strconv.ParseUint(hex[1:], 16, 32)
	lin := func(c uint64) float64 {
		x := float64(c&255) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(n>>16) + 0.7152*lin(n>>8) + 0.0722*lin(n)
}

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

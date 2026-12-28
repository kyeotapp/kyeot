package uicatalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// validateBlock checks one block. An error names the block's card as its topic unless something inside names a closer one.
func validateBlock(raw json.RawMessage) error {
	err := checkBlock(raw)
	if err == nil {
		return nil
	}
	var t struct {
		Type string `json:"type"`
	}
	json.Unmarshal(raw, &t)
	if _, ok := cat.Components[t.Type]; ok {
		return withTopic(ComponentTopic(t.Type), err)
	}
	return err
}

func checkBlock(raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return fmt.Errorf("객체가 아니다")
	}
	var typ string
	json.Unmarshal(fields["type"], &typ)
	if typ == "use" {
		return fmt.Errorf("use 는 조립 부품을 펼칠 때만 쓴다")
	}
	comp, ok := cat.Components[typ]
	if !ok {
		return fmt.Errorf("모르는 부품 %q", typ)
	}
	for name, v := range fields {
		if name == "type" {
			continue
		}
		p, ok := propOf(typ, name)
		if !ok {
			return fmt.Errorf("%s 에 없는 속성 %q", typ, name)
		}
		if err := checkKind(name, p, v); err != nil {
			return fmt.Errorf("%s.%s: %w", typ, name, err)
		}
	}
	for name, p := range comp.Props {
		if _, ok := fields[name]; p.Required && !ok {
			return fmt.Errorf("%s 에 %s 가 필요하다", typ, name)
		}
	}
	if typ == "button" {
		return checkButton(fields)
	}
	if typ == "list" {
		if err := checkListRemove(fields["remove"]); err != nil {
			return err
		}
		if err := checkListFold(fields); err != nil {
			return err
		}
		if raw, ok := fields["titleStatus"]; ok {
			var st string
			if n := comp.Props["titleStatus"].MaxLength; json.Unmarshal(raw, &st) != nil || !between(st, 1, n) || strings.ContainsAny(st, "\r\n") {
				return fmt.Errorf("list.titleStatus 는 한 줄 %d자 이하 글이어야 한다", n)
			}
		}
	}
	if typ == "agenda" && !isDataRef(fields["items"]) {
		var a []json.RawMessage
		json.Unmarshal(fields["items"], &a)
		if err := checkAgenda(a); err != nil {
			return fmt.Errorf("agenda.items: %w", err)
		}
	}
	if typ == "pick" && !isDataRef(fields["items"]) {
		var a []json.RawMessage
		json.Unmarshal(fields["items"], &a)
		if err := checkPicks(a, comp.Props["items"].MinItems); err != nil {
			return fmt.Errorf("pick.items: %w", err)
		}
	}
	return nil
}

// checkPicks checks a pick's choices: min~20 objects with label (1~20 chars) and an optional key, keys unique. Other keys are the choice's values.
// Data may hold fewer than two (one app): the app then draws no pick.
func checkPicks(a []json.RawMessage, min int) error {
	if max := cat.Components["pick"].Props["items"].MaxItems; len(a) < min || len(a) > max {
		return fmt.Errorf("고를 칸은 %d~%d개여야 한다", min, max)
	}
	keys := map[string]bool{}
	for i, x := range a {
		var r map[string]json.RawMessage
		if json.Unmarshal(x, &r) != nil || r == nil {
			return fmt.Errorf("[%d]: {key, label, ...값} 객체여야 한다", i)
		}
		var label, key string
		if json.Unmarshal(r["label"], &label) != nil || !between(label, 1, 20) {
			return fmt.Errorf("[%d].label 은 1~20자 글이어야 한다", i)
		}
		key = label
		if v, ok := r["key"]; ok && (json.Unmarshal(v, &key) != nil || !between(key, 1, 40)) {
			return fmt.Errorf("[%d].key 는 1~40자 글이어야 한다", i)
		}
		if keys[key] {
			return fmt.Errorf("[%d]: key(없으면 label) %q 가 겹친다", i, key)
		}
		keys[key] = true
	}
	return nil
}

// checkPickCount allows one pick per screen: it re-roots the data of every block below it.
func checkPickCount(blocks []json.RawMessage) error {
	n := 0
	for _, b := range blocks {
		var x struct {
			Type string `json:"type"`
		}
		json.Unmarshal(b, &x)
		if x.Type == "pick" {
			if n++; n > 1 {
				return fmt.Errorf("pick 은 한 화면에 하나만 쓴다")
			}
		}
	}
	return nil
}

func buttonProp(name string) prop { return cat.Components["button"].Props[name] }

// checkButton: say, open (screen id) or sheet; open and sheet not both (say may stay beside them for older apps); as only with open.
func checkButton(f map[string]json.RawMessage) error {
	n := 0
	for _, k := range []string{"open", "sheet"} {
		if _, ok := f[k]; ok {
			n++
		}
	}
	if _, say := f["say"]; n > 1 || (n == 0 && !say) {
		return fmt.Errorf("button 은 say, open, sheet 중 하나가 있어야 하고 open 과 sheet 는 함께 못 쓴다")
	}
	if raw, ok := f["open"]; ok {
		var id string
		json.Unmarshal(raw, &id)
		if !slices.Contains(cat.Links.Targets, id) && !idPattern.MatchString(id) {
			return withTopic(TopicLinks, fmt.Errorf("button.open 은 %v 이나 화면 id 여야 한다", cat.Links.Targets))
		}
	}
	if _, ok := f["as"]; ok {
		if _, open := f["open"]; !open {
			return withTopic(TopicLinks, fmt.Errorf("button.as 는 open 과 함께 쓴다"))
		}
	}
	if _, ok := f["quiet"]; ok && n > 0 {
		return fmt.Errorf("button.quiet 는 say 만 있는 버튼에 쓴다. open, sheet 는 보낼 말이 없다")
	}
	if _, ok := f["chat"]; ok {
		_, quiet := f["quiet"]
		if _, say := f["say"]; !say || n > 0 || quiet {
			return fmt.Errorf("button.chat 은 say 만 있는 버튼에 쓴다(quiet, open, sheet 와는 못 쓴다)")
		}
	}
	if _, ok := f["undo"]; ok {
		if _, quiet := f["quiet"]; !quiet {
			return fmt.Errorf("button.undo 는 quiet 가 true 인 버튼에만 쓴다")
		}
	}
	if raw, ok := f["sentText"]; ok {
		var s string
		if _, quiet := f["quiet"]; !quiet {
			return fmt.Errorf("button.sentText 는 quiet 가 true 인 버튼에만 쓴다")
		}
		if n := buttonProp("sentText").MaxLength; json.Unmarshal(raw, &s) != nil || !between(s, 1, n) || strings.ContainsAny(s, "\r\n") {
			return fmt.Errorf("button.sentText 는 한 줄 %d자 이하 글이어야 한다", n)
		}
	}
	if raw, ok := f["note"]; ok {
		var s string
		if n := buttonProp("note").MaxLength; json.Unmarshal(raw, &s) != nil || !between(s, 1, n) || strings.ContainsAny(s, "\r\n") {
			return fmt.Errorf("button.note 는 한 줄 %d자 이하 글이어야 한다", n)
		}
	}
	return nil
}

type numRange struct {
	lo, hi  float64
	integer bool
}

// rangeOf is the range the catalog gives a number prop; a side it leaves out is limits.maxNumber.
func rangeOf(p prop) (numRange, bool) {
	r := numRange{-cat.Limits.MaxNumber, cat.Limits.MaxNumber, p.Integer}
	if p.Min != nil {
		r.lo = *p.Min
	}
	if p.Max != nil {
		r.hi = *p.Max
	}
	return r, p.Min != nil || p.Max != nil
}

// numberRange is each number prop's catalog range by name. A name means the same range in every component (TestCatalogCarriesValidatorLimits).
var numberRange = func() map[string]numRange {
	out := map[string]numRange{}
	for _, c := range cat.Components {
		for name, p := range c.Props {
			if r, ok := rangeOf(p); ok {
				out[name] = r
			}
		}
	}
	return out
}()

func checkKind(name string, p prop, v json.RawMessage) error {
	if isNull(v) {
		return fmt.Errorf("null 은 받지 않는다. 빼거나 값을 넣는다")
	}
	if isDataRef(v) && (p.Kind == "number" || p.Kind == "items" || p.Data) {
		return nil
	}
	switch p.Kind {
	case "text":
		var s string
		if json.Unmarshal(v, &s) != nil || utf8.RuneCountInString(s) > cat.Limits.MaxTextLength {
			return fmt.Errorf("%d자 이하 글이어야 한다", cat.Limits.MaxTextLength)
		}
		if name == "url" && !httpsURL.MatchString(s) {
			return fmt.Errorf("https:// 로 시작하는 주소여야 한다")
		}
		if name == "hideWhenData" && !ValidBundleName(s) {
			return fmt.Errorf("묶음 이름(소문자, 숫자, - 32자 이하)이어야 한다")
		}
		if (name == "hideWhenFilled" || name == "showWhenFilled") && !validFilledPath(s) {
			return fmt.Errorf("데이터 경로(묶음 이름.키, 예: reading.rules, 100자 이하)여야 한다")
		}
	case "number":
		var n float64
		if json.Unmarshal(v, &n) != nil {
			return fmt.Errorf("숫자나 {\"$data\": 이름} 이어야 한다")
		}
		return checkNumber(name, n)
	case "enum":
		var s string
		if json.Unmarshal(v, &s) != nil || !slices.Contains(p.Values, s) {
			return fmt.Errorf("%v 중 하나여야 한다", p.Values)
		}
	case "bool":
		var b bool
		if json.Unmarshal(v, &b) != nil {
			return fmt.Errorf("true 나 false 여야 한다")
		}
	case "color":
		if !isColor(v) {
			return fmt.Errorf("%v 중 하나나 #RRGGBB 여야 한다", cat.Colors)
		}
	case "link":
		return checkLink(v)
	case "object":
		var o map[string]json.RawMessage
		if json.Unmarshal(v, &o) != nil || o == nil {
			return fmt.Errorf("%v 를 가진 객체여야 한다", p.Fields)
		}
		for k, x := range o {
			var s string
			if !slices.Contains(p.Fields, k) || isNull(x) || json.Unmarshal(x, &s) != nil || utf8.RuneCountInString(s) > 80 {
				return fmt.Errorf("%v 만 쓰고 각각 80자 이하 글이어야 한다", p.Fields)
			}
		}
	case "items":
		var a []json.RawMessage
		if json.Unmarshal(v, &a) != nil || len(a) > cat.Limits.MaxItems {
			return fmt.Errorf("%d개 이하 배열이나 {\"$data\": 이름} 이어야 한다", cat.Limits.MaxItems)
		}
		switch name {
		case "ranges":
			return checkRanges(p, a)
		case "sheet":
			return checkSheet(v)
		case "pending":
			return checkCells(a)
		case "rowLinks":
			for i, x := range a {
				if !isNull(x) {
					if err := checkLink(x); err != nil {
						return fmt.Errorf("[%d]: %w", i, err)
					}
				}
			}
			return nil
		}
		for i, x := range a {
			if err := checkItem(p.Fields, x); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
	default:
		return fmt.Errorf("카탈로그의 kind %q 를 모른다", p.Kind)
	}
	return nil
}

func checkNumber(name string, n float64) error {
	if r, ok := numberRange[name]; ok {
		if n < r.lo || n > r.hi || (r.integer && n != math.Trunc(n)) {
			kind := "수"
			if r.integer {
				kind = "정수"
			}
			return fmt.Errorf("%g~%g 사이 %s여야 한다", r.lo, r.hi, kind)
		}
		return nil
	}
	if math.Abs(n) > cat.Limits.MaxNumber {
		return fmt.Errorf("절댓값 %g 이하여야 한다", cat.Limits.MaxNumber)
	}
	return nil
}

// checkItem checks one list element: an object with only the named fields if fields is set, otherwise text, a number, or an array of them (a table row).
func checkItem(fields []string, x json.RawMessage) error {
	if len(fields) == 0 {
		var row []json.RawMessage
		if json.Unmarshal(x, &row) == nil && row != nil {
			for _, c := range row {
				if !scalar(c) {
					return fmt.Errorf("행의 칸은 글이나 숫자여야 한다")
				}
			}
			return nil
		}
		if !scalar(x) {
			return fmt.Errorf("글이나 숫자여야 한다")
		}
		return nil
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(x, &o) != nil || o == nil {
		return fmt.Errorf("%v 를 가진 객체여야 한다", fields)
	}
	for k, v := range o {
		if !slices.Contains(fields, k) {
			return fmt.Errorf("없는 속성 %q. %v 만 쓴다", k, fields)
		}
		switch {
		case k == "link" && !isNull(v):
			if err := checkLink(v); err != nil {
				return err
			}
		case k == "color" && !isNull(v) && !isColor(v):
			return fmt.Errorf("color 는 %v 중 하나나 #RRGGBB", cat.Colors)
		case k == "entries" && !isNull(v):
			if err := checkEntriesOrCells(v); err != nil {
				return err
			}
		case k == "valueTone" && !isNull(v):
			var s string
			if json.Unmarshal(v, &s) != nil || !slices.Contains([]string{"ok", "danger", "sign"}, s) {
				return fmt.Errorf("valueTone 은 ok, danger, sign 중 하나")
			}
		case k == "alert" && !isNull(v):
			if err := checkAlert(v); err != nil {
				return err
			}
		case k == "tags" && !isNull(v):
			if err := checkTags(v); err != nil {
				return err
			}
		case k == "reason" && !isNull(v) && !isShortText(v, 200):
			return fmt.Errorf("reason 은 줄바꿈 없는 200자 이하 글이어야 한다")
		case k == "note" && !isNull(v) && !isText(v):
			return fmt.Errorf("note 는 %d자 이하 글이어야 한다", cat.Limits.MaxTextLength)
		case (k == "say" || k == "undo") && !isText(v):
			return fmt.Errorf("%s 는 %d자 이하 글이어야 한다", k, cat.Limits.MaxTextLength)
		case k == "decimals" && !isNull(v):
			var n float64
			if json.Unmarshal(v, &n) != nil {
				return fmt.Errorf("decimals 는 숫자여야 한다")
			}
			if err := checkNumber("decimals", n); err != nil {
				return fmt.Errorf("decimals 는 %w", err)
			}
		}
	}
	return nil
}

// checkListFold: the fold button sits on the title row, and folding a notes list would hide notes not saved yet.
func checkListFold(f map[string]json.RawMessage) error {
	if _, ok := f["fold"]; !ok {
		return nil
	}
	var title string
	if json.Unmarshal(f["title"], &title); strings.TrimSpace(title) == "" {
		return fmt.Errorf("list.fold 는 title 이 있는 목록에만 쓴다")
	}
	var notes bool
	if json.Unmarshal(f["notes"], &notes); notes {
		return fmt.Errorf("list.fold 와 notes 는 함께 못 쓴다")
	}
	return nil
}

// checkEntriesOrCells takes a calendar day's entries, or a heatmap row's per-cell list of them (null for none).
func checkEntriesOrCells(v json.RawMessage) error {
	var cells []json.RawMessage
	if json.Unmarshal(v, &cells) == nil {
		nested := false
		for _, c := range cells {
			if b := bytes.TrimSpace(c); len(b) > 0 && (b[0] == '[' || isNull(c)) {
				nested = true
			}
		}
		if nested {
			for i, c := range cells {
				if isNull(c) {
					continue
				}
				if err := checkEntries(c); err != nil {
					return fmt.Errorf("entries[%d]: %w", i, err)
				}
			}
			return nil
		}
	}
	return checkEntries(v)
}

// checkTags: small labels beside a row's name, each text or {label, color}. The app draws the first 6.
func checkTags(v json.RawMessage) error {
	var tags []json.RawMessage
	if json.Unmarshal(v, &tags) != nil || tags == nil {
		return fmt.Errorf("tags 는 글이나 {label, color} 의 배열이어야 한다")
	}
	for _, g := range tags {
		if scalar(g) && !isNull(g) {
			continue
		}
		var o map[string]json.RawMessage
		if json.Unmarshal(g, &o) != nil || o == nil {
			return fmt.Errorf("tags 의 원소는 글이나 {label, color} 객체여야 한다")
		}
		for k, x := range o {
			switch {
			case k == "label" && scalar(x) && !isNull(x):
			case k == "color" && isColor(x):
			default:
				return fmt.Errorf("tags 에 없는 속성이나 값 %q. label(글), color 만 쓴다", k)
			}
		}
		if _, ok := o["label"]; !ok {
			return fmt.Errorf("tags 의 원소에 label 이 없다")
		}
	}
	return nil
}

// checkAlert checks a list row's problem line: {text, tone: danger|warn}.
func checkAlert(v json.RawMessage) error {
	var a map[string]json.RawMessage
	if json.Unmarshal(v, &a) != nil || a == nil {
		return fmt.Errorf("alert 는 {text, tone} 객체여야 한다")
	}
	for k, x := range a {
		var s string
		ok := json.Unmarshal(x, &s) == nil && !isNull(x)
		switch k {
		case "text":
			ok = ok && between(s, 1, 200)
		case "tone":
			ok = ok && (s == "danger" || s == "warn")
		default:
			return fmt.Errorf("alert 에 없는 속성 %q. text, tone 만 쓴다", k)
		}
		if !ok {
			return fmt.Errorf("alert.%s 는 text 1~200자, tone 은 danger 나 warn", k)
		}
	}
	if _, ok := a["text"]; !ok {
		return fmt.Errorf("alert.text 가 없다")
	}
	return nil
}

// rangeLists are the per-range lists a chart takes and the fields of their items (nil: plain values).
var rangeLists = map[string][]string{
	"labels": nil,
	"series": {"name", "values", "color"},
	"marks":  {"series", "index", "filled"},
	"items":  {"label", "value", "color", "link"},
	"stats":  {"label", "value", "unit"},
}

// checkCells checks a pending list: cell numbers, whole numbers from 0.
func checkCells(a []json.RawMessage) error {
	for i, x := range a {
		var n float64
		if json.Unmarshal(x, &n) != nil || n < 0 || n != float64(int(n)) {
			return fmt.Errorf("pending[%d] 은 0 이상의 칸 번호여야 한다", i)
		}
	}
	return nil
}

// checkHead checks a range's own head: {label?, value, unit?, change?}, value a number.
func checkHead(v json.RawMessage) error {
	var h map[string]json.RawMessage
	if json.Unmarshal(v, &h) != nil || h == nil {
		return fmt.Errorf("{label, value, unit, change} 객체여야 한다")
	}
	for k, x := range h {
		switch k {
		case "value":
			var n float64
			if json.Unmarshal(x, &n) != nil {
				return fmt.Errorf("value 는 숫자여야 한다")
			}
		case "label", "unit", "change":
			var s string
			if json.Unmarshal(x, &s) != nil || isNull(x) || !between(s, 0, 40) {
				return fmt.Errorf("%s 는 40자 이하 글이어야 한다", k)
			}
		default:
			return fmt.Errorf("없는 속성 %q. label, value, unit, change 만 쓴다", k)
		}
	}
	if _, ok := h["value"]; !ok {
		return fmt.Errorf("value 가 없다")
	}
	return nil
}

// checkRanges checks period buttons: the catalog's minItems~maxItems of {key, label, ...lists}, keys unique.
func checkRanges(p prop, a []json.RawMessage) error {
	fields := p.Fields
	if len(a) < p.MinItems || len(a) > p.MaxItems {
		return fmt.Errorf("기간은 %d~%d개여야 한다", p.MinItems, p.MaxItems)
	}
	keys := map[string]bool{}
	for i, x := range a {
		var r map[string]json.RawMessage
		if json.Unmarshal(x, &r) != nil || r == nil {
			return fmt.Errorf("[%d]: %v 를 가진 객체여야 한다", i, fields)
		}
		for k, v := range r {
			if !slices.Contains(fields, k) {
				return fmt.Errorf("[%d]: 없는 속성 %q. %v 만 쓴다", i, k, fields)
			}
			var s string
			switch k {
			case "key":
				if json.Unmarshal(v, &s) != nil || !between(s, 1, 20) {
					return fmt.Errorf("[%d].key 는 1~20자 글이어야 한다", i)
				}
				if keys[s] {
					return fmt.Errorf("[%d].key %q 가 겹친다", i, s)
				}
				keys[s] = true
			case "label":
				if json.Unmarshal(v, &s) != nil || !between(s, 1, 10) {
					return fmt.Errorf("[%d].label 은 1~10자 글이어야 한다", i)
				}
			case "head":
				if err := checkHead(v); err != nil {
					return fmt.Errorf("[%d].head: %w", i, err)
				}
			case "mark":
				var n float64
				if json.Unmarshal(v, &n) != nil {
					return fmt.Errorf("[%d].mark 는 숫자여야 한다", i)
				}
				if err := checkNumber("mark", n); err != nil {
					return fmt.Errorf("[%d].mark 는 %w", i, err)
				}
			default:
				var list []json.RawMessage
				if json.Unmarshal(v, &list) != nil || len(list) > cat.Limits.MaxItems || (k == "stats" && len(list) > 4) {
					return fmt.Errorf("[%d].%s 는 배열이어야 한다(stats 는 4개 이하)", i, k)
				}
				if k == "pending" {
					if err := checkCells(list); err != nil {
						return fmt.Errorf("[%d].%w", i, err)
					}
					continue
				}
				for j, it := range list {
					if err := checkItem(rangeLists[k], it); err != nil {
						return fmt.Errorf("[%d].%s[%d]: %w", i, k, j, err)
					}
				}
			}
		}
		if _, ok := r["key"]; !ok {
			return fmt.Errorf("[%d].key 가 없다", i)
		}
		if _, ok := r["label"]; !ok {
			return fmt.Errorf("[%d].label 이 없다", i)
		}
	}
	return nil
}

// checkEntries checks a calendar cell's log: up to 50 of {title, time?, note?}, all short text.
func checkEntries(v json.RawMessage) error {
	var list []map[string]json.RawMessage
	if json.Unmarshal(v, &list) != nil || len(list) > cat.Limits.MaxEntries {
		return fmt.Errorf("entries 는 %d개 이하 [{title, time, note}] 배열이어야 한다", cat.Limits.MaxEntries)
	}
	for i, e := range list {
		if e == nil {
			return fmt.Errorf("entries[%d] 는 {title, time, note} 객체여야 한다", i)
		}
		if _, ok := e["title"]; !ok {
			return fmt.Errorf("entries[%d].title 이 없다", i)
		}
		for k, x := range e {
			if k != "title" && k != "time" && k != "note" {
				return fmt.Errorf("entries[%d]: 없는 속성 %q. title, time, note 만 쓴다", i, k)
			}
			var str string
			if json.Unmarshal(x, &str) != nil || isNull(x) || utf8.RuneCountInString(str) > 200 || (k == "title" && str == "") {
				return fmt.Errorf("entries[%d].%s 는 200자 이하 글이어야 한다", i, k)
			}
		}
	}
	return nil
}

func isText(v json.RawMessage) bool {
	var s string
	return json.Unmarshal(v, &s) == nil && !isNull(v) && utf8.RuneCountInString(s) <= cat.Limits.MaxTextLength
}

func isShortText(v json.RawMessage, max int) bool {
	var s string
	return json.Unmarshal(v, &s) == nil && utf8.RuneCountInString(s) <= max && !strings.ContainsAny(s, "\r\n")
}

// scalar is text, number, boolean, or null
func scalar(v json.RawMessage) bool {
	b := bytes.TrimSpace(v)
	return len(b) > 0 && b[0] != '{' && b[0] != '['
}

func isColor(v json.RawMessage) bool {
	var s string
	return json.Unmarshal(v, &s) == nil && !isNull(v) && (slices.Contains(cat.Colors, s) || hexColor.MatchString(s))
}

func isNull(v json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(v), []byte("null")) }

// webLinkHint shows the one shape that opens a web address from a row.
const webLinkHint = `바깥 주소는 {"sheet": [{"type": "link", "title": 글, "url": 주소}]} 로 연다`

// checkLink accepts {"to": base screen name or screen id, "period": cost period, "as": "screen"|"sheet"}
// or {"sheet": [blocks], "title": text}, an inline bottom sheet. A sheet's blocks may not hold another inline sheet.
func checkLink(v json.RawMessage) error { return checkLinkIn(v, false) }

// sheetPanels never go in a sheet: they fill a whole tab, or act on the tab they stand in. Each names the screen to open instead.
var sheetPanels = map[string]string{"rooms": "rooms", "routines": "routines", "costs": "costs", "period": "costs", "budget": "costs"}

func checkLinkIn(v json.RawMessage, inSheet bool) error {
	return withTopic(TopicLinks, checkLinkBody(v, inSheet))
}

func checkLinkBody(v json.RawMessage, inSheet bool) error {
	var l map[string]json.RawMessage
	if json.Unmarshal(v, &l) != nil || l == nil {
		return fmt.Errorf(`{"to": 화면} 이나 {"sheet": [부품]} 객체여야 한다. ` + webLinkHint)
	}
	if raw, ok := l["sheet"]; ok {
		if inSheet {
			return fmt.Errorf("시트 안에서 또 sheet 를 열 수 없다. 화면 id 로 {\"to\": id} 를 쓴다")
		}
		for k, x := range l {
			switch k {
			case "sheet":
			case "title":
				var s string
				if json.Unmarshal(x, &s) != nil || isNull(x) || !between(s, 1, 40) {
					return fmt.Errorf("link.title 은 1~40자 글이어야 한다")
				}
			default:
				return fmt.Errorf("sheet link 에 없는 속성 %q. sheet, title 만 쓴다", k)
			}
		}
		return checkSheet(raw)
	}
	if _, ok := l["url"]; ok {
		return fmt.Errorf("link 에 없는 속성 \"url\". " + webLinkHint)
	}
	var to, period, as string
	for k, raw := range l {
		var s string
		if isNull(raw) || json.Unmarshal(raw, &s) != nil {
			return fmt.Errorf("link.%s 는 글이어야 한다", k)
		}
		switch k {
		case "to":
			to = s
		case "period":
			period = s
		case "as":
			as = s
		default:
			return fmt.Errorf("link 에 없는 속성 %q", k)
		}
	}
	if !slices.Contains(cat.Links.Targets, to) && !idPattern.MatchString(to) {
		return fmt.Errorf("link.to 는 %v 이나 화면 id 여야 한다", cat.Links.Targets)
	}
	if _, ok := l["period"]; ok && (to != "costs" || !slices.Contains(cat.Links.Periods, period)) {
		return fmt.Errorf("link.period 는 to 가 costs 일 때 %v 중 하나", cat.Links.Periods)
	}
	if _, ok := l["as"]; ok && as != "screen" && as != "sheet" {
		return fmt.Errorf("link.as 는 screen 이나 sheet")
	}
	return nil
}

// checkSheet checks an inline sheet: 1~20 basic blocks, links inside may not open another inline sheet.
func checkSheet(raw json.RawMessage) error {
	var blocks []json.RawMessage
	if json.Unmarshal(raw, &blocks) != nil || len(blocks) < 1 || len(blocks) > cat.Limits.MaxSheetBlocks {
		return withTopic(TopicLinks, fmt.Errorf("sheet 는 부품 1~%d개 배열이어야 한다", cat.Limits.MaxSheetBlocks))
	}
	for i, b := range blocks {
		if nestedSheet(b) {
			return withTopic(TopicLinks, fmt.Errorf("sheet[%d]: 시트 안에서 또 sheet 를 열 수 없다. 화면 id 로 {\"to\": id} 를 쓴다", i))
		}
		var t struct {
			Type string `json:"type"`
		}
		json.Unmarshal(b, &t)
		if to, ok := sheetPanels[t.Type]; ok {
			what := "탭 하나를 채우는 화면"
			if to != t.Type {
				what = "탭에만 두는 부품"
			}
			return withTopic(TopicLinks, fmt.Errorf("sheet[%d]: %s 는 %s이라 시트에 못 넣는다. {\"to\": %q} 로 연다", i, t.Type, what, to))
		}
		if err := validateBlock(b); err != nil {
			return fmt.Errorf("sheet[%d]: %w", i, err)
		}
	}
	return nil
}

// nestedSheet reports any {"sheet": …} link (or button sheet) inside a block.
func nestedSheet(b json.RawMessage) bool {
	var v any
	json.Unmarshal(b, &v)
	var walk func(any) bool
	walk = func(x any) bool {
		switch t := x.(type) {
		case map[string]any:
			if _, ok := t["sheet"]; ok {
				return true
			}
			for _, y := range t {
				if walk(y) {
					return true
				}
			}
		case []any:
			for _, y := range t {
				if walk(y) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}

// validFilledPath: a bundle name and at least one key, like a $data path into a bundle.
func validFilledPath(s string) bool {
	seg := strings.Split(s, ".")
	if len(seg) < 2 || !between(s, 3, 100) || !ValidBundleName(seg[0]) {
		return false
	}
	for _, k := range seg[1:] {
		if k == "" || strings.ContainsAny(k, " \t\r\n") {
			return false
		}
	}
	return true
}

func isDataRef(v json.RawMessage) bool {
	var ref map[string]string
	if json.Unmarshal(v, &ref) != nil || len(ref) != 1 {
		return false
	}
	name, ok := ref["$data"]
	return ok && between(name, 1, 100)
}

func between(s string, lo, hi int) bool {
	n := utf8.RuneCountInString(s)
	return n >= lo && n <= hi
}

// checkListRemove needs {title} in list.remove: it is the only way the agent learns which row went.
func checkListRemove(raw json.RawMessage) error {
	var say string
	if raw == nil || json.Unmarshal(raw, &say) != nil {
		return nil
	}
	if !strings.Contains(say, "{title}") {
		return fmt.Errorf("list.remove 에 {title} 이 없다. 어느 줄을 지웠는지 알 수 없다")
	}
	return nil
}

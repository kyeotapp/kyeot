package uicatalog

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// DataWarning is why a Path slot read by tab Screen's spec disagrees with the bundle.
// AgentOnly marks a slot whose last key is missing where the app draws the empty text of a list or hides the block, so only the agent is told.
type DataWarning struct {
	Screen, Path, Reason string
	AgentOnly            bool
}

func (w DataWarning) String() string { return w.Screen + " 탭: " + w.Reason }

// DataWarnings checks the bundle against the spec slots that point to it. It does not reject; it reports slots that would end up empty.
func DataWarnings(screens []json.RawMessage, name string, raw []byte) []DataWarning {
	return ParseScreens(screens).DataWarnings(name, raw)
}

type parsedScreen struct {
	ID     string                       `json:"id"`
	Title  string                       `json:"title"`
	Blocks []map[string]json.RawMessage `json:"blocks"`
}

// Screens are specs parsed once, to check several bundles against them.
type Screens []parsedScreen

func ParseScreens(screens []json.RawMessage) Screens {
	var list Screens
	for _, sc := range screens {
		var s parsedScreen
		if json.Unmarshal(sc, &s) == nil {
			list = append(list, s)
		}
	}
	return list
}

// DataWarnings is DataWarnings over already parsed screens. Up to maxWarnings of each kind, so agent-only ones never crowd out the rest.
func (list Screens) DataWarnings(name string, raw []byte) []DataWarning {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	dropOwn(value)
	var out []DataWarning
	count := map[bool]int{}
	add := func(screen, path, msg string, agentOnly bool) {
		w := DataWarning{Screen: screen, Path: path, Reason: msg, AgentOnly: agentOnly}
		if count[agentOnly] < maxWarnings && !slices.Contains(out, w) {
			out = append(out, w)
			count[agentOnly]++
		}
	}
	shared := map[string]map[string]bool{} // pick 목록 경로별로, 그 목록을 고르는 모든 화면이 pick 아래에서 읽는 키
	for _, s := range list {
		if path, read := pickReads(s.Blocks, name); path != "" {
			if shared[path] == nil {
				shared[path] = map[string]bool{}
			}
			for k := range read {
				shared[path][k] = true
			}
		}
	}
	for _, s := range list {
		for _, b := range s.Blocks {
			scanBlock(b, name, value, func(path string) string { return path }, func(path, msg string, agentOnly bool) { add(s.ID, path, msg, agentOnly) })
		}
		for _, w := range pickWarnings(s.Blocks, name, value, shared) {
			add(s.ID, w.Path, w.Reason, w.AgentOnly)
		}
	}
	return out
}

// dropOwn takes the server's mark on an owner's row (store.OwnField) out of a bundle: it is no field of the agent's to check.
// The server's own always holds a ref, so an own the agent made up is still told.
func dropOwn(value any) {
	b, _ := value.(map[string]any)
	for _, v := range b {
		list, _ := v.([]any)
		for _, row := range list {
			r, _ := row.(map[string]any)
			if own, _ := r["own"].(map[string]any); own["ref"] != nil {
				delete(r, "own")
			}
		}
	}
}

// pickAt is the index of the screen's first pick over the bundle, -1 without one.
func pickAt(blocks []map[string]json.RawMessage, name string) int {
	for i, b := range blocks {
		var typ string
		json.Unmarshal(b["type"], &typ)
		if _, ok := refIn(b["items"], name); typ == "pick" && ok {
			return i
		}
	}
	return -1
}

// pickReads is the pick's list path and the bundle keys the blocks below it read; "" without a pick.
func pickReads(blocks []map[string]json.RawMessage, name string) (string, map[string]bool) {
	at := pickAt(blocks, name)
	if at < 0 {
		return "", nil
	}
	path, _ := refIn(blocks[at]["items"], name)
	read := map[string]bool{}
	for _, b := range blocks[at+1:] {
		raw, _ := json.Marshal(b)
		for _, r := range dataRefs(raw) {
			if seg := strings.Split(r, "."); seg[0] == name && len(seg) > 1 {
				read[seg[1]] = true
			}
		}
	}
	return path, read
}

// scanBlock checks every slot of one block that points at the bundle; at maps a slot path to the path to check, "" to skip.
func scanBlock(b map[string]json.RawMessage, name string, value any, at func(string) string, add func(path, msg string, agentOnly bool)) {
	var typ string
	json.Unmarshal(b["type"], &typ)
	if _, ok := cat.Components[typ]; !ok {
		return
	}
	hide := strings.TrimSpace(string(b["hideWhenEmpty"])) == "true"
	var empty string
	_, says := propOf(typ, "emptyText")
	says = says && typ != "list" && json.Unmarshal(b["emptyText"], &empty) == nil && strings.TrimSpace(empty) != ""
	for key, v := range b {
		p, ok := propOf(typ, key)
		if !ok {
			continue
		}
		if inner, ok := sheetBlocks(typ, key, v); ok {
			for _, sb := range inner {
				scanBlock(sb, name, value, at, add)
			}
			continue
		}
		if path, ok := refIn(v, name); ok {
			if path = at(path); path != "" {
				sayValue, sayTrend := says && typ == "spark" && key == "value", says && typ != "spark" && (key == "labels" || key == "series" || key == "ranges") // the keys emptyText draws
				got, msg := resolve(value, path)
				if hide && (msg == "" && got == nil || pastEnd(value, path)) || (sayValue || sayTrend) && msg == "" && got == nil {
					continue // null, or an index past a shorter list, in a block that hides when empty means no value yet
				}
				if (key == "pending" || key == "mark") && (got == nil || lastKeyMissing(value, path)) {
					continue // no cells waiting, or none to mark, today
				}
				if msg := checkData(value, path, p, typ, key); msg != "" {
					add(path, msg, (hide || sayTrend || typ == "list" && key == "items") && lastKeyMissing(value, path)) // drawn as empty text, or hidden; a missing spark value is a typo
				} else {
					for _, n := range blankRows(typ, key, path, got) {
						add(n.path, n.msg, true)
					}
				}
			}
			continue
		}
		if p.Kind != "items" {
			continue
		}
		var items []map[string]json.RawMessage
		json.Unmarshal(v, &items)
		for _, it := range items { // slots like stats that put $data inside a field
			for field, fv := range it {
				if path, ok := refIn(fv, name); ok {
					if path = at(path); path != "" {
						if msg := checkData(value, path, prop{Kind: "scalar"}, typ, ""); msg != "" {
							add(path, msg, false)
						} else if got, _ := resolve(value, path); badCell(rowKind(typ, key), field, got) != "" {
							add(path, fmt.Sprintf("`%s`: %s", path, badCell(rowKind(typ, key), field, got)), true)
						}
					}
				}
			}
		}
	}
}

// sheetBlocks returns the blocks of a sheet the block opens: link {sheet: [...]} or a button's sheet.
func sheetBlocks(typ, key string, v json.RawMessage) ([]map[string]json.RawMessage, bool) {
	var blocks []map[string]json.RawMessage
	switch {
	case key == "link":
		var l struct {
			Sheet []map[string]json.RawMessage `json:"sheet"`
		}
		if json.Unmarshal(v, &l) != nil || l.Sheet == nil {
			return nil, false
		}
		blocks = l.Sheet
	case typ == "button" && key == "sheet":
		if json.Unmarshal(v, &blocks) != nil {
			return nil, false
		}
	default:
		return nil, false
	}
	return blocks, true
}

// pickWarnings checks each pick choice the way the app reads it: blocks below the pick read a key the choice has from the choice.
// A key no block below reads is warned about (a misspelt key would silently fall back to the first app's value).
// A key counts as read when any screen picking from the same list reads it, since the app shares the pick between those screens.
func pickWarnings(blocks []map[string]json.RawMessage, name string, value any, shared map[string]map[string]bool) []DataWarning {
	at := pickAt(blocks, name)
	if at < 0 {
		return nil
	}
	itemsPath, _ := refIn(blocks[at]["items"], name)
	got, _ := resolve(value, itemsPath)
	list, _ := got.([]any)
	read := shared[itemsPath]
	if read == nil {
		_, read = pickReads(blocks, name)
	}
	var out []DataWarning
	for i, el := range list {
		choice, ok := el.(map[string]any)
		if !ok {
			continue
		}
		base := fmt.Sprintf("%s.%d", itemsPath, i)
		for _, k := range sortedKeys(choice) {
			if k != "key" && k != "label" && !read[k] {
				out = append(out, DataWarning{Path: base + "." + k, Reason: fmt.Sprintf("`%s.%s` 는 pick 아래 부품이 읽지 않는 키다. 읽는 키는 %s", base, k, strings.Join(sortedKeys(read), ", "))})
			}
		}
		for _, b := range blocks[at+1:] {
			scanBlock(b, name, value, func(path string) string {
				seg := strings.SplitN(path, ".", 3)
				if len(seg) < 2 {
					return ""
				}
				if _, ok := choice[seg[1]]; !ok {
					return ""
				}
				return base + "." + strings.Join(seg[1:], ".")
			}, func(path, msg string, agentOnly bool) {
				out = append(out, DataWarning{Path: path, Reason: msg, AgentOnly: agentOnly})
			})
		}
	}
	return out
}

// dataRefs lists every {"$data": path} inside raw, at any depth.
func dataRefs(raw json.RawMessage) []string {
	var v any
	json.Unmarshal(raw, &v)
	var out []string
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			if p, ok := t["$data"].(string); ok && len(t) == 1 {
				out = append(out, p)
				return
			}
			for _, y := range t {
				walk(y)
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

// refIn returns the path if v is a {"$data": …} pointing at bundle name.
func refIn(v json.RawMessage, name string) (string, bool) {
	if !isDataRef(v) {
		return "", false
	}
	var ref map[string]string
	json.Unmarshal(v, &ref)
	path := ref["$data"]
	return path, path == name || strings.HasPrefix(path, name+".")
}

func checkData(value any, path string, p prop, typ, key string) string {
	got, msg := resolve(value, path)
	if msg != "" {
		return msg
	}
	switch p.Kind {
	case "text":
		if _, ok := got.(string); !ok {
			return fmt.Sprintf("`%s` 자리는 글인데 온 값은 %s", path, kindOf(got))
		}
	case "number":
		if _, ok := got.(float64); !ok {
			return fmt.Sprintf("`%s` 자리는 숫자인데 온 값은 %s", path, kindOf(got))
		}
	case "scalar":
		switch got.(type) {
		case float64, string:
		default:
			return fmt.Sprintf("`%s` 자리는 숫자나 글인데 온 값은 %s", path, kindOf(got))
		}
	case "items":
		arr, ok := got.([]any)
		if !ok {
			return fmt.Sprintf("`%s` 자리는 %s 목록(배열)인데 온 값은 %s", path, typ, kindOf(got))
		}
		if typ == "pick" && key == "items" {
			raw, _ := json.Marshal(arr)
			var list []json.RawMessage
			json.Unmarshal(raw, &list)
			if err := checkPicks(list, 0); err != nil {
				return fmt.Sprintf("`%s`: pick 칸은 %v", path, err)
			}
			return ""
		}
		if key == "ranges" {
			raw, _ := json.Marshal(arr)
			var list []json.RawMessage
			json.Unmarshal(raw, &list)
			if err := checkRanges(p, list); err != nil {
				return fmt.Sprintf("`%s`: ranges 칸은 %v", path, err)
			}
			return ""
		}
		if key == "pending" {
			raw, _ := json.Marshal(arr)
			var list []json.RawMessage
			json.Unmarshal(raw, &list)
			if err := checkCells(list); err != nil {
				return fmt.Sprintf("`%s`: %v", path, err)
			}
			return ""
		}
		if key == "sheet" {
			raw, _ := json.Marshal(arr)
			if err := checkSheet(raw); err != nil {
				return fmt.Sprintf("`%s`: sheet 칸은 %v", path, err)
			}
			return ""
		}
		if key == "rowLinks" {
			for i, el := range arr {
				if el == nil {
					continue
				}
				raw, _ := json.Marshal(el)
				if err := checkLink(raw); err != nil {
					return fmt.Sprintf("`%s.%d`: rowLinks 칸은 %v", path, i, err)
				}
			}
			return ""
		}
		if typ == "agenda" && key == "items" {
			raw, _ := json.Marshal(arr)
			var list []json.RawMessage
			json.Unmarshal(raw, &list)
			if err := checkAgenda(list); err != nil {
				return fmt.Sprintf("`%s`: agenda 칸은 %v", path, err)
			}
		}
		for i, el := range arr {
			raw, _ := json.Marshal(el)
			if err := checkItem(p.Fields, raw); err != nil {
				return fmt.Sprintf("`%s.%d`: %s 칸은 %v", path, i, typ, err)
			}
			if o, ok := el.(map[string]any); ok && len(p.Fields) > 0 {
				if _, ok := o[p.Fields[0]]; !ok {
					return fmt.Sprintf("`%s.%d` 에 %s 키가 없다. %s 칸은 {%s} 꼴이다", path, i, p.Fields[0], typ, strings.Join(p.Fields, ","))
				}
			}
		}
	}
	return ""
}

// resolve reads paths the way the app does: objects by key, arrays by numeric segment. If not found, says where it broke off.
func resolve(value any, path string) (any, string) {
	seg := strings.Split(path, ".")
	cur := value
	for i := 1; i < len(seg); i++ {
		at := strings.Join(seg[:i], ".")
		switch x := cur.(type) {
		case map[string]any:
			next, ok := x[seg[i]]
			if !ok {
				keys := make([]string, 0, len(x))
				for k := range x {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				return nil, fmt.Sprintf("`%s` 가 묶음에 없다. `%s` 의 키는 %s", path, at, strings.Join(keys, ", "))
			}
			cur = next
		case []any:
			n, err := strconv.Atoi(seg[i])
			if err != nil || strings.Trim(seg[i], "0123456789") != "" || n >= len(x) { // Atoi takes +1 and -0, the app does not
				return nil, fmt.Sprintf("`%s` 가 묶음에 없다. `%s` 는 %d개짜리 배열이다", path, at, len(x))
			}
			cur = x[n]
		default:
			return nil, fmt.Sprintf("`%s` 가 묶음에 없다. `%s` 는 %s", path, at, kindOf(x))
		}
	}
	return cur, ""
}

// lastKeyMissing reports whether path reaches an object that lacks only its last key.
func lastKeyMissing(value any, path string) bool {
	i := strings.LastIndex(path, ".")
	if i < 0 {
		return false
	}
	parent, msg := resolve(value, path[:i])
	if msg != "" {
		return false
	}
	o, ok := parent.(map[string]any)
	if !ok {
		return false
	}
	_, has := o[path[i+1:]]
	return !has
}

// pastEnd reports whether path stops at a list index the list is too short for.
func pastEnd(value any, path string) bool {
	seg := strings.Split(path, ".")
	cur := value
	for _, k := range seg[1:] {
		switch x := cur.(type) {
		case map[string]any:
			cur = x[k]
		case []any:
			n, err := strconv.Atoi(k)
			if err != nil {
				return false
			}
			if n >= len(x) {
				return true
			}
			cur = x[n]
		default:
			return false
		}
	}
	return false
}

// kindOf returns a value kind phrased to end in a Korean sentence ending.
func kindOf(v any) string {
	switch v.(type) {
	case nil:
		return "null 이다"
	case float64:
		return "숫자다"
	case string:
		return "글이다"
	case bool:
		return "참거짓이다"
	case []any:
		return "배열이다"
	default:
		return "객체다"
	}
}

// BundlesRead names the bundles a screen spec reads: its {"$data"} paths, hideWhenData, hideWhenFilled and showWhenFilled. deck is left out.
func BundlesRead(raw json.RawMessage) map[string]bool {
	out := map[string]bool{}
	add := func(path string) {
		if name, _, _ := strings.Cut(path, "."); name != "" && name != "deck" {
			out[name] = true
		}
	}
	for _, p := range dataRefs(raw) {
		add(p)
	}
	var v any
	json.Unmarshal(raw, &v)
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			for k, y := range t {
				if s, ok := y.(string); ok && (k == "hideWhenData" || k == "hideWhenFilled" || k == "showWhenFilled") {
					add(s)
				}
				walk(y)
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

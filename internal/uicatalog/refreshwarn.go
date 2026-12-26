package uicatalog

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// measured are the props that hold measured values, by part type.
var measured = map[string][]string{
	"stat": {"value", "compare"}, "progress": {"value"}, "gauge": {"value"}, "compare": {"aValue", "bValue"},
	"spark": {"value", "values"}, "stats": {"items"}, "bars": {"items"}, "hbars": {"items"}, "donut": {"items"},
	"scatter": {"items"}, "funnel": {"items"}, "treemap": {"items"}, "rank": {"items"}, "keyvalue": {"items"},
	"line": {"series"}, "area": {"series"}, "stackbars": {"series"}, "groupbars": {"series"},
	"table": {"rows"}, "heatmap": {"rows"},
}

var refreshWords = regexp.MustCompile(`(?i)새로\s*고침|갱신|다시\s*(받|불러|확인|가져|계산)|refresh|reload|recalculate|recompute|update now`)

// RefreshWarnings reports a screen whose numbers will not change: values written into the spec, bundles read with no refresh,
// and a refresh-like button that opens a chat. live names bundles that refresh on their own (sensors). Warnings only, never a rejection.
func RefreshWarnings(raw []byte, live func(bundle string) bool) []string {
	var s struct {
		Blocks []map[string]json.RawMessage `json:"blocks"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	hasRefresh := hasType(raw, "refresh")
	var fixed []string
	var out []string
	for i, b := range s.Blocks {
		var typ string
		json.Unmarshal(b["type"], &typ)
		for _, p := range measured[typ] {
			if v, ok := b[p]; ok && literalValue(v) {
				fixed = append(fixed, fmt.Sprintf("%d(%s.%s)", i, typ, p))
				break
			}
		}
		if typ == "button" && !hasRefresh {
			var x struct {
				Label string `json:"label"`
				Say   string `json:"say"`
			}
			json.Unmarshal(mustJSON(b), &x)
			if x.Say != "" && refreshWords.MatchString(x.Label) {
				out = append(out, fmt.Sprintf("blocks[%d]: button %q 는 대화 입력창으로 넘어간다. 화면에 남아 숫자를 다시 받으려면 type refresh 를 쓴다(say 나 routine)", i, x.Label))
			}
		}
	}
	if len(fixed) > 0 {
		out = append([]string{"blocks[" + strings.Join(fixed, ", ") + "]: 값이 설계도에 박혀 있어 화면을 다시 올리기 전에는 바뀌지 않는다. 바뀌는 숫자면 data.put 묶음에 넣고 {\"$data\": \"묶음.경로\"} 로 가리킨다. 일부러 고정한 기록이면 그대로 둔다"}, out...)
	}
	if hasRefresh {
		out = append(out, refreshOnKept(s.Blocks, BundlesRead(raw))...)
	}
	if !hasRefresh {
		kept := keptByHand(s.Blocks)
		var stale []string
		for name := range BundlesRead(raw) {
			if !live(name) && !kept[name] {
				stale = append(stale, name)
			}
		}
		if len(stale) > 0 {
			slices.Sort(stale)
			out = append(out, "묶음 "+strings.Join(stale, ", ")+" 을 읽지만 갱신 수단이 없다. type refresh 를 하나 둔다(루틴이 묶음을 다시 올리면 routine 에 그 id, 아니면 say 에 다시 구해 올릴 말). 사용자가 적는 목록(메모, 링크, 할 일)이라 다시 구할 것이 없으면 그대로 둔다")
		}
	}
	return out
}

// keptByHand names the bundles read only by lists the user keeps: notes lists, and lists whose rows the user deletes (remove).
// Nothing measures those rows again, so a refresh would have nothing to do.
func keptByHand(blocks []map[string]json.RawMessage) map[string]bool {
	kept := map[string]bool{}
	for _, b := range blocks {
		var typ, remove string
		var notes bool
		json.Unmarshal(b["type"], &typ)
		json.Unmarshal(b["remove"], &remove)
		json.Unmarshal(b["notes"], &notes)
		byHand := typ == "list" && (notes || remove != "")
		for name := range BundlesRead(mustJSON(map[string]json.RawMessage{"blocks": append(append([]byte{'['}, mustJSON(b)...), ']')})) {
			if was, seen := kept[name]; seen {
				kept[name] = was && byHand
			} else {
				kept[name] = byHand
			}
		}
	}
	return kept
}

// refreshOnKept reports a refresh whose only work would be a list the user keeps by hand: pressing it asks the agent to build
// the list again and upload it over what the user wrote. A refresh that names bundles (data, bundles) is judged by those;
// one with say and no bundle named by every bundle the screen reads. One bundle that is computed is enough to stay quiet.
// A refresh with only a routine gets no note: a scheduled routine is a source somebody set up on purpose, what it uploads
// is not known here, and "kept by hand" is a guess.
// Only top-level blocks are looked at: a refresh inside another block (a button's sheet) gets no note.
func refreshOnKept(blocks []map[string]json.RawMessage, read map[string]bool) []string {
	kept := keptByHand(blocks)
	var out []string
	for i, b := range blocks {
		var typ, data, say string
		var bundles []string
		json.Unmarshal(b["type"], &typ)
		if typ != "refresh" {
			continue
		}
		json.Unmarshal(b["data"], &data)
		json.Unmarshal(b["say"], &say)
		json.Unmarshal(b["bundles"], &bundles)
		named := bundles
		if data != "" {
			named = append(named, data)
		}
		if len(named) == 0 && strings.TrimSpace(say) == "" {
			continue // routine only
		}
		if len(named) == 0 {
			for name := range read {
				named = append(named, name)
			}
		}
		if len(named) == 0 || slices.ContainsFunc(named, func(name string) bool { return !kept[name] }) {
			continue
		}
		slices.Sort(named)
		out = append(out, fmt.Sprintf("blocks[%d]: refresh 가 다시 받을 것이 묶음 %s 뿐인데, 사용자가 직접 적고 지우는 목록이다. 누르면 목록을 다시 만들어 올리라는 요청이 나가 사용자가 적은 것을 덮어쓴다. 이 refresh 를 뺀다", i, strings.Join(slices.Compact(named), ", ")))
	}
	return out
}

// literalValue: a value written into the spec rather than read from a bundle. {"$data": …} has no value key, so it never counts.
func literalValue(v json.RawMessage) bool {
	var x any
	if json.Unmarshal(v, &x) != nil {
		return false
	}
	return hasLiteral(x, false)
}

func hasLiteral(x any, inValue bool) bool {
	switch t := x.(type) {
	case float64:
		return true
	case string:
		return inValue && t != ""
	case []any:
		for _, y := range t {
			if hasLiteral(y, inValue) {
				return true
			}
		}
	case map[string]any:
		for k, y := range t {
			if (k == "value" || k == "values") && hasLiteral(y, true) {
				return true
			}
		}
	}
	return false
}

func hasType(raw []byte, typ string) bool {
	var v any
	json.Unmarshal(raw, &v)
	var walk func(any) bool
	walk = func(x any) bool {
		switch t := x.(type) {
		case map[string]any:
			if t["type"] == typ {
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

func mustJSON(m map[string]json.RawMessage) []byte {
	b, _ := json.Marshal(m)
	return b
}

package uicatalog

import "encoding/json"

// KeepTemplate gives raw the template of prev, the screen's version before, when raw names none.
// An agent rewriting a screen need not know where it came from.
func KeepTemplate(raw, prev []byte) []byte {
	if prev == nil {
		return raw
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil {
		return raw
	}
	if v, ok := top["template"]; ok && !isNull(v) {
		return raw
	}
	var p struct {
		Template string `json:"template"`
	}
	if json.Unmarshal(prev, &p) != nil || !idPattern.MatchString(p.Template) {
		return raw
	}
	top["template"], _ = json.Marshal(p.Template)
	out, err := json.Marshal(top)
	if err != nil {
		return raw
	}
	return out
}

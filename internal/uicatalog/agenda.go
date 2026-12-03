package uicatalog

import (
	"encoding/json"
	"fmt"
	"slices"
)

var agendaKinds = []string{"event", "todo", "routine"}

// checkAgenda checks a schedule's rows: title text, kind one of agendaKinds, done a bool, short text for time and source.
// A date that is not YYYY-MM-DD is only a warning (Warnings): that row drops out in the app.
func checkAgenda(a []json.RawMessage) error {
	for i, x := range a {
		var r map[string]json.RawMessage
		json.Unmarshal(x, &r)
		var title string
		if json.Unmarshal(r["title"], &title) != nil || !between(title, 1, 200) {
			return fmt.Errorf("[%d].title 은 1~200자 글이어야 한다", i)
		}
		if v, ok := r["kind"]; ok && !isNull(v) {
			var k string
			if json.Unmarshal(v, &k) != nil || !slices.Contains(agendaKinds, k) {
				return fmt.Errorf("[%d].kind 는 %v 중 하나", i, agendaKinds)
			}
		}
		if v, ok := r["done"]; ok && !isNull(v) {
			var b bool
			if json.Unmarshal(v, &b) != nil {
				return fmt.Errorf("[%d].done 은 true 나 false", i)
			}
		}
		for _, k := range []string{"date", "time", "source"} {
			if v, ok := r[k]; ok && !isNull(v) {
				var s string
				if json.Unmarshal(v, &s) != nil || !between(s, 0, 40) {
					return fmt.Errorf("[%d].%s 는 40자 이하 글이어야 한다", i, k)
				}
			}
		}
	}
	return nil
}

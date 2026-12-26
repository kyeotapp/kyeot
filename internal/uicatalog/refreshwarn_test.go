package uicatalog

import (
	"strings"
	"testing"
)

func TestRefreshWarnings(t *testing.T) {
	spec := func(blocks string) []byte {
		return []byte(`{"version":1,"id":"v","title":"V","icon":"star","blocks":[` + blocks + `]}`)
	}
	sensors := func(name string) bool { return name == "disk" }
	cases := []struct {
		name, blocks string
		want         []string // substrings, one per warning; nil means no warning
	}{
		{"value in the spec", `{"type":"stat","label":"Installed","value":21}`, []string{"blocks[0(stat.value)]"}},
		{"keyvalue text values", `{"type":"text","text":"x"},{"type":"keyvalue","items":[{"label":"Version","value":"0.21.3"}]}`, []string{"blocks[1(keyvalue.items)]"}},
		{"series numbers", `{"type":"line","labels":["a","b"],"series":[{"name":"n","values":[1,2]}]}`, []string{"line.series"}},
		{"bundle without refresh", `{"type":"stat","label":"Open","value":{"$data":"status.open"}}`, []string{"묶음 status"}},
		{"a list the user fills may stay without one", `{"type":"list","items":{"$data":"memo.items"}}`, []string{"사용자가 적는 목록"}},
		{"refresh button turned chat", `{"type":"stat","value":{"$data":"deck.tasks.today"}},{"type":"button","label":"새로고침","say":"다시 계산해 줘"}`, []string{`button "새로고침"`}},
		{"recalculate button turned chat", `{"type":"stat","value":{"$data":"deck.tasks.today"}},{"type":"button","label":"Recalculate now","say":"x"},{"type":"button","label":"다시 계산","say":"x"}`, []string{`button "Recalculate now"`, `button "다시 계산"`}},
		{"a list the user types into", `{"type":"list","notes":true,"items":{"$data":"memo.items"}}`, nil},
		{"a list the user deletes from", `{"type":"text","text":"x"},{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}}`, nil},
		{"the same bundle also has a number", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"stat","label":"n","value":{"$data":"memo.count"}}`, []string{"묶음 memo"}},
		{"both", `{"type":"stat","value":3},{"type":"list","items":{"$data":"prs.open"}}`, []string{"stat.value", "묶음 prs"}},
		{"bundle with refresh", `{"type":"stat","value":{"$data":"status.open"}},{"type":"refresh","say":"Recount","data":"status"},{"type":"button","label":"Refresh","say":"x"}`, nil},
		{"refresh inside a sheet counts", `{"type":"stat","value":{"$data":"status.open"}},{"type":"button","label":"More","sheet":[{"type":"refresh","say":"Recount"}]}`, nil},
		{"deck values refresh themselves", `{"type":"stats","items":[{"label":"Asks","value":{"$data":"deck.approvals.count"}}]}`, nil},
		{"sensor bundle refreshes itself", `{"type":"gauge","value":{"$data":"disk.used_pct"}}`, nil},
		{"labels and settings are not values", `{"type":"text","text":"hello"},{"type":"progress","label":"Goal","value":{"$data":"g.now"},"goal":10},{"type":"refresh","routine":"job_1"}`, nil},
		{"refresh that names a list the user keeps", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"refresh","say":"Rebuild memo and upload it again","data":"memo"}`, []string{"blocks[1]: refresh 가 다시 받을 것이 묶음 memo 뿐"}},
		{"refresh with say only on a screen of kept lists", `{"type":"list","notes":true,"items":{"$data":"links.items"}},{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"refresh","say":"Rebuild"}`, []string{"묶음 links, memo 뿐"}},
		{"refresh with a routine only on a kept list: a routine is a deliberate source, no note", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"refresh","routine":"job_1"}`, nil},
		{"refresh with a routine that names the kept list", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"refresh","routine":"job_1","data":"memo"}`, []string{"blocks[1]: refresh 가 다시 받을 것이 묶음 memo 뿐"}},
		{"refresh with a routine and say on a kept list", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"refresh","routine":"job_1","say":"Rebuild"}`, []string{"묶음 memo 뿐"}},
		{"refresh inside a sheet is not judged", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"button","label":"More","sheet":[{"type":"refresh","say":"Rebuild","data":"memo"}]}`, nil},
		{"refresh listing only kept bundles", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"refresh","say":"x","bundles":["memo"]}`, []string{"묶음 memo 뿐"}},
		{"refresh that also serves a computed bundle", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"stat","label":"Open","value":{"$data":"status.open"}},{"type":"refresh","say":"Recount"}`, nil},
		{"refresh that names the computed bundle beside a kept list", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"stat","label":"Open","value":{"$data":"status.open"}},{"type":"refresh","say":"Recount","data":"status"}`, nil},
		{"refresh naming the kept and the computed bundle", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"stat","label":"Open","value":{"$data":"status.open"}},{"type":"refresh","say":"Recount","data":"memo","bundles":["status"]}`, nil},
		{"refresh beside a kept list and a sensor", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"gauge","value":{"$data":"disk.used_pct"}},{"type":"refresh","say":"Measure"}`, nil},
		{"a bundle the list shares with a number is computed", `{"type":"list","remove":"Delete '{title}'","items":{"$data":"memo.items"}},{"type":"stat","label":"n","value":{"$data":"memo.count"}},{"type":"refresh","say":"Recount","data":"memo"}`, nil},
		{"refresh on a screen that reads nothing", `{"type":"text","text":"x"},{"type":"refresh","say":"Check"}`, nil},
		{"table of words", `{"type":"table","columns":["a","b"],"rows":[["x","y"]]}`, nil},
		{"empty list", `{"type":"bars","items":[]}`, nil},
	}
	for _, c := range cases {
		got := RefreshWarnings(spec(c.blocks), sensors)
		if len(got) != len(c.want) {
			t.Fatalf("%s: want %d warnings %v, got %q", c.name, len(c.want), c.want, got)
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Fatalf("%s: warning %d %q lacks %q", c.name, i, got[i], w)
			}
		}
	}
}

// No shipped template carries a refresh that would overwrite a list the user keeps.
func TestTemplatesHaveNoRefreshOnKeptLists(t *testing.T) {
	for _, tp := range Templates() {
		for _, raw := range append([][]byte{Stamped(tp.Spec, tp.ID, tp.ID)}, bytesOf(tp.Screens)...) {
			for _, w := range RefreshWarnings(raw, func(string) bool { return false }) {
				if strings.Contains(w, "사용자가 직접 적고 지우는 목록") {
					t.Errorf("template %s: %s", tp.ID, w)
				}
			}
		}
	}
}

func TestTemplatesPassValidate(t *testing.T) {
	if len(Templates()) == 0 {
		t.Fatal("no templates")
	}
	for _, tp := range Templates() {
		for _, raw := range append([][]byte{Stamped(tp.Spec, tp.ID, tp.ID)}, bytesOf(tp.Screens)...) {
			if _, err := Validate(raw); err != nil {
				t.Fatalf("template %s: %v", tp.ID, err)
			}
		}
	}
}

func bytesOf[T ~[]byte](xs []T) [][]byte {
	out := make([][]byte, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

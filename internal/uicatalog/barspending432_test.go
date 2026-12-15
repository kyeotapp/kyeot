package uicatalog

import (
	"encoding/json"
	"testing"
)

func TestPendingCells(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + b + `]}`)
	}
	for _, ok := range []string{
		`{"type":"bars","items":[{"label":"12/12","value":6},{"label":"12/13","value":0}],"pending":[1]}`,
		`{"type":"stackbars","labels":["a","b"],"series":[{"name":"x","values":[1,0]}],"pending":[1]}`,
		`{"type":"groupbars","labels":["a","b"],"series":[{"name":"x","values":[1,0]}],"pending":[]}`,
		`{"type":"stackbars","labels":["a"],"series":[{"name":"x","values":[1]}],"ranges":[{"key":"d","label":"일","labels":["a","b"],"series":[{"name":"x","values":[1,0]}],"pending":[1]},{"key":"w","label":"주"}]}`,
		`{"type":"stackbars","labels":{"$data":"apps.ranges.0.labels"},"series":{"$data":"apps.ranges.0.series"},"pending":{"$data":"apps.ranges.0.pending"}}`,
	} {
		if _, err := Validate(scr(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		`{"type":"bars","items":[{"label":"a","value":0}],"pending":["a"]}`,
		`{"type":"stackbars","labels":["a"],"series":[{"name":"x","values":[1]}],"pending":[-1]}`,
		`{"type":"stackbars","labels":["a"],"series":[{"name":"x","values":[1]}],"pending":[1.5]}`,
		`{"type":"stackbars","labels":["a"],"series":[{"name":"x","values":[1]}],"ranges":[{"key":"d","label":"일","pending":[true]},{"key":"w","label":"주"}]}`,
		`{"type":"bars","items":[{"label":"a","value":0,"pending":true}]}`,
	} {
		if _, err := Validate(scr(bad)); err == nil {
			t.Errorf("%s: should be refused", bad)
		}
	}
}

func TestPendingCellsInData(t *testing.T) {
	screen := json.RawMessage(`{"version":1,"id":"my-apps","title":"t","icon":"i","blocks":[{"type":"stackbars","labels":{"$data":"apps.ranges.0.labels"},"series":{"$data":"apps.ranges.0.series"},"pending":{"$data":"apps.ranges.0.pending"}}]}`)
	good := `{"ranges":[{"key":"day","label":"하루","labels":["12/12","12/13"],"series":[{"name":"새 설치","values":[3,0]}],"pending":[1]}]}`
	if w := DataWarnings([]json.RawMessage{screen}, "apps", []byte(good)); len(w) != 0 {
		t.Errorf("good bundle warned: %v", w)
	}
	none := `{"ranges":[{"key":"day","label":"하루","labels":["12/12"],"series":[{"name":"새 설치","values":[3]}]}]}`
	if w := DataWarnings([]json.RawMessage{screen}, "apps", []byte(none)); len(w) != 0 {
		t.Errorf("no pending key means no cells waiting, got %v", w)
	}
	bad := `{"ranges":[{"key":"day","label":"하루","labels":["12/12"],"series":[{"name":"새 설치","values":[3]}],"pending":["12/13"]}]}`
	if w := DataWarnings([]json.RawMessage{screen}, "apps", []byte(bad)); len(w) == 0 {
		t.Errorf("a pending list of dates should warn")
	}
}

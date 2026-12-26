package uicatalog

import "testing"

func TestValidateInput(t *testing.T) {
	const list = `{"type":"list","items":{"$data":"memo.items"}}`
	for name, c := range map[string]struct {
		blocks string
		ok     bool
	}{
		"with its list": {`{"type":"input","to":"memo.items","placeholder":"Write"},` + list, true},
		"no to":         {`{"type":"input"},` + list, false},
		"no list":       {`{"type":"input","to":"memo.items"}`, false},
		"other list":    {`{"type":"input","to":"memo.other"},` + list, false},
		"deck":          {`{"type":"input","to":"deck.items"},{"type":"list","items":{"$data":"deck.items"}}`, false},
		"twice":         {`{"type":"input","to":"memo.items"},{"type":"input","to":"memo.items"},` + list, false},
	} {
		if _, err := Validate([]byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + c.blocks + `]}`)); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

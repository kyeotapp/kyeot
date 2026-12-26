package uicatalog

import "testing"

func TestValidateNotes(t *testing.T) {
	for name, c := range map[string]struct {
		blocks string
		ok     bool
	}{
		"notes":       {`{"type":"list","notes":true,"items":{"$data":"memo.items"}}`, true},
		"off":         {`{"type":"list","notes":false,"items":[]}`, true},
		"fixed items": {`{"type":"list","notes":true,"items":[]}`, false},
		"deep path":   {`{"type":"list","notes":true,"items":{"$data":"memo.a.b"}}`, false},
		"deck":        {`{"type":"list","notes":true,"items":{"$data":"deck.items"}}`, false},
		"with remove": {`{"type":"list","notes":true,"remove":"{title}","items":{"$data":"memo.items"}}`, false},
		"two":         {`{"type":"list","notes":true,"items":{"$data":"memo.items"}},{"type":"list","notes":true,"items":{"$data":"memo.other"}}`, false},
	} {
		if _, err := Validate([]byte(`{"version":1,"id":"a","title":"t","icon":"i","blocks":[` + c.blocks + `]}`)); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

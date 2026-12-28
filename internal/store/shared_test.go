package store

import (
	"encoding/json"
	"os"
	"testing"
)

// The app's tests solve the same cases (internal/uicatalog/testdata/shared/README.md).
func TestSharedRowKeys(t *testing.T) {
	raw, err := os.ReadFile("../uicatalog/testdata/shared/row_keys.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string
		Row  any
		Key  *string
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, c := range cases {
		if got := RowKey(c.Row); c.Key == nil || got != *c.Key {
			t.Errorf("%s: %q", c.Name, got)
		}
	}
}

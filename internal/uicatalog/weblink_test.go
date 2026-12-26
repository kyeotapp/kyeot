package uicatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

// A row's link to a web address: the plain shapes are refused with the shape that works, and that shape passes.
func TestWebLinkHint(t *testing.T) {
	for _, bad := range []string{`"https://example.com"`, `{"url":"https://example.com"}`, `{"title":"a","url":"https://example.com"}`} {
		err := checkLink(json.RawMessage(bad))
		if err == nil || !strings.Contains(err.Error(), webLinkHint) {
			t.Errorf("%s: %v, want the web address hint", bad, err)
		}
	}
	if err := checkLink(json.RawMessage(`{"title":"a","sheet":[{"type":"link","title":"Open","url":"https://example.com"}]}`)); err != nil {
		t.Fatal(err)
	}
}

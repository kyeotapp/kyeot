package uicatalog

import (
	"fmt"
	"testing"
)

// The topic picks the page an agent is sent to after a rejection, so the closest cause must win and the reason text must not change.
func TestRejectionTopics(t *testing.T) {
	spec := func(blocks string) []byte {
		return []byte(`{"version":1,"id":"t","title":"t","blocks":[` + blocks + `]}`)
	}
	for name, tc := range map[string]struct{ blocks, want string }{
		"unknown prop":         {`{"type":"stat","label":"a","value":1,"nope":1}`, "component/stat"},
		"bad link":             {`{"type":"list","items":[{"title":"a","link":{"url":"https://example.com"}}]}`, TopicLinks},
		"block inside a sheet": {`{"type":"list","items":[{"title":"a","link":{"sheet":[{"type":"stat","label":"a"}]}}]}`, "component/stat"},
		"sheet in a sheet":     {`{"type":"button","label":"a","sheet":[{"type":"button","label":"b","sheet":[{"type":"text","text":"x"}]}]}`, TopicLinks},
		"button open":          {`{"type":"button","label":"a","open":"Not An Id"}`, TopicLinks},
		"button without say":   {`{"type":"button","label":"a"}`, "component/button"},
		"refresh with nothing": {`{"type":"refresh"}`, TopicRefresh},
		"two picks":            {`{"type":"pick","items":[{"label":"a"},{"label":"b"}]},{"type":"pick","items":[{"label":"a"},{"label":"b"}]}`, "component/pick"},
		"unknown component":    {`{"type":"nope"}`, ""},
	} {
		_, err := Validate(spec(tc.blocks))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if got := Topic(err); got != tc.want {
			t.Errorf("%s: topic %q, want %q (%v)", name, got, tc.want, err)
		}
	}
	if _, err := Validate([]byte(`{"version":2}`)); err == nil || Topic(err) != "" {
		t.Errorf("a spec-level error has no topic: %v", err)
	}
	base := fmt.Errorf("x")
	if got := withTopic("a", base).Error(); got != "x" {
		t.Errorf("marking changed the text: %q", got)
	}
	if Topic(fmt.Errorf("outer: %w", withTopic("in", withTopic("deep", base)))) != "deep" || Topic(nil) != "" {
		t.Error("the innermost mark must win")
	}
}

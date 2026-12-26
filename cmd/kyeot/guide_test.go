package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
)

// kyeot guide prints what GET /guide serves, with no server and no data folder.
func TestGuideCommandPrintsPages(t *testing.T) {
	t.Setenv("KYEOT_DB", "/nonexistent/kyeot.db") // nothing may be opened or created
	for args, want := range map[string]func() (string, error){
		"":                 func() (string, error) { return guide.Index(guide.WS) },
		"notes":            func() (string, error) { return guide.Page("notes", guide.WS) },
		"template/revenue": func() (string, error) { return guide.TemplateCard("revenue", guide.WS) },
		"component/stat":   func() (string, error) { return guide.ComponentCard(nil, "", guide.WS) },
	} {
		var out bytes.Buffer
		if err := runGuide(strings.Fields(args), &out); err != nil {
			t.Fatalf("kyeot guide %s: %v", args, err)
		}
		if exp, err := want(); err == nil && out.String() != exp {
			t.Errorf("kyeot guide %s differs from the page", args)
		}
		if strings.Contains(out.String(), "```call") || !strings.HasPrefix(out.String(), "> ") {
			t.Errorf("kyeot guide %s is not a rendered page:\n%.300s", args, out.String())
		}
	}
	var card bytes.Buffer
	if runGuide([]string{"component/stat"}, &card); !strings.Contains(card.String(), "| `value` | number | yes |") {
		t.Errorf("component card:\n%s", card.String())
	}
	for _, bad := range []string{"nope", "../start", "component/nope", "template/nope", "Start"} {
		var out bytes.Buffer
		if err := runGuide([]string{bad}, &out); err == nil || out.Len() != 0 {
			t.Errorf("kyeot guide %s: want an error and no output, got %v %q", bad, err, out.String())
		}
	}
	if err := runGuide([]string{"a", "b"}, new(bytes.Buffer)); err == nil {
		t.Error("two pages at once is a usage error")
	}
}

package guide_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/guide/guidelint"
)

// The pages, component notes and template notes every agent reads pass the lint. A failure names the file, the line
// and what to do; the checks themselves are tested in guidelint.
func TestGuideLint(t *testing.T) {
	problems := guidelint.Check(guidelint.General(), guidelint.Options{Dialects: []guide.Dialect{guide.WS}})
	byFile := map[string]int{}
	for _, p := range problems {
		byFile[p.Path]++
		t.Errorf("%s", p)
	}
	if len(problems) > 0 {
		var files []string
		for f, n := range byFile {
			files = append(files, f+" "+strings.Repeat("#", min(n, 40)))
		}
		sort.Strings(files)
		t.Logf("%d problems in %d files:\n%s", len(problems), len(byFile), strings.Join(files, "\n"))
	}
}

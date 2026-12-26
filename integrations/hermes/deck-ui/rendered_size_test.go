package deckui

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
)

// Size limits in bytes of what a Hermes agent really reads. The page lint caps the source, but the bridge writes every
// call out as "save this file, then run this curl", so the page the agent gets is larger than its source.
const (
	maxRenderedPage = 6500 // any page as GET /guide/<page> on the bridge answers it, Hermes addition included
	maxSkill        = 6500 // SKILL.md: front matter, preamble and the rendered start page; Hermes loads it whole
)

// Every page as the bridge serves it stays under maxRenderedPage, and SKILL.md under maxSkill. A page that fails
// here is too long for the reader even when its source passes the page lint: cut text, or move a side topic to its own page.
// Measure again with: go test -count=1 -run TestRenderedPagesStayShort ./integrations/hermes/deck-ui/
func TestRenderedPagesStayShort(t *testing.T) {
	type size struct {
		name string
		n    int
	}
	var over []size
	total := 0
	for _, name := range append(guide.Pages(), OwnPages()...) {
		text, err := Page(name, "http://"+defaultAddr)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		total++
		if len(text) > maxRenderedPage {
			over = append(over, size{name, len(text)})
		}
	}
	if total < 20 {
		t.Fatalf("only %d pages rendered", total)
	}
	sort.Slice(over, func(i, j int) bool { return over[i].n > over[j].n })
	if len(over) > 0 {
		var lines []string
		for _, o := range over {
			lines = append(lines, fmt.Sprintf("  %-16s %d bytes, %d over", o.name, o.n, o.n-maxRenderedPage))
		}
		t.Errorf("%d pages are over %d bytes as the bridge serves them (calls written out as curl commands):\n%s", len(over), maxRenderedPage, strings.Join(lines, "\n"))
	}
	skill, err := Generated()
	if err != nil {
		t.Fatal(err)
	}
	if len(skill) > maxSkill {
		t.Errorf("SKILL.md is %d bytes, %d over %d: shorten pages/preamble.md or internal/guide/pages/start.md", len(skill), len(skill)-maxSkill, maxSkill)
	}
	t.Logf("%d pages rendered; SKILL.md is %d bytes", total, len(skill))
}

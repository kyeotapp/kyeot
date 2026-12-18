package uicatalog

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The skill's "Options per component" table is hand-written. It must name only real props and cover every component.
func TestSkillOptionTableMatchesCatalog(t *testing.T) {
	raw, err := os.ReadFile("../../integrations/hermes/deck-ui/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	sec := string(raw)
	start := strings.Index(sec, "Options per component:")
	if start < 0 {
		t.Fatal(`SKILL.md has no "Options per component:" table`)
	}
	sec = sec[start:]
	sec = sec[:strings.Index(sec, "\n\n|")+1+strings.Index(sec[strings.Index(sec, "\n\n|")+1:], "\n\n")]
	tick := regexp.MustCompile("^`([A-Za-z]+)`")
	covered := map[string]bool{}
	for _, line := range strings.Split(sec, "\n") {
		cells := strings.Split(strings.Trim(line, "| "), "|")
		if !strings.HasPrefix(line, "| `") || len(cells) < 2 {
			continue
		}
		var comps []string
		for _, m := range regexp.MustCompile("`([a-z]+)`").FindAllStringSubmatch(cells[0], -1) {
			if _, ok := cat.Components[m[1]]; !ok {
				t.Errorf("row %q names unknown component %q", cells[0], m[1])
			}
			comps = append(comps, m[1])
			covered[m[1]] = true
		}
		for _, seg := range strings.Split(dropParens(cells[1]), ", ") {
			m := tick.FindStringSubmatch(strings.TrimSpace(seg))
			if m == nil {
				continue
			}
			for _, c := range comps {
				if _, ok := propOf(c, m[1]); !ok {
					t.Errorf("SKILL lists block option %q for %s, the catalog has no such prop", m[1], c)
				}
			}
		}
	}
	for name := range cat.Components {
		if !covered[name] && !skillTableSkips[name] {
			t.Errorf("component %q has no row in the SKILL option table", name)
		}
	}
}

// Whole-tab parts and the part call are explained elsewhere in the skill.
var skillTableSkips = map[string]bool{"rooms": true, "routines": true, "costs": true, "use": true}

func dropParens(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
}

package uicatalog

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func blockTypes(raw []byte) string {
	var out []string
	for _, b := range blocksOf(raw) {
		out = append(out, headOf(b).Type)
	}
	return strings.Join(out, " ")
}

const opened = "period stat stats bars hbars hbars budget"

// The starter stays the old block, and what it opens into is the costs template the app offers.
func TestCostsOpenIntoTheTemplate(t *testing.T) {
	starters := Starters()
	i := slices.IndexFunc(starters, func(s Starter) bool { return s.ID == "costs" })
	if got := blockTypes(starters[i].Raw); got != "costs" {
		t.Fatalf("older apps take only the old block from a starter: %s", got)
	}
	exp := ExpandCosts(starters[i].Raw, nil)
	templates := Templates()
	j := slices.IndexFunc(templates, func(x Template) bool { return x.ID == "costs" })
	for _, lang := range []string{"ko", "en"} {
		want := blocksOf(templates[j].In(lang).Spec)
		got := blocksOf(exp)
		if len(got) != 7 || len(got) != len(want) {
			t.Fatalf("%s: %d blocks, the template has %d", lang, len(got), len(want))
		}
		for k := range got {
			if sortedJSON(got[k]) != sortedJSON(want[k]) {
				t.Errorf("%s blocks[%d]: %s, the template has %s", lang, k, got[k], want[k])
			}
		}
	}
	if _, err := Validate(exp); err != nil {
		t.Fatal(err)
	}
	if notes := append(BlankNotes(exp), Warnings(exp)...); len(notes) != 0 {
		t.Errorf("the opened costs screen has notes: %q", notes)
	}
	if read := BundlesNamed(exp); len(read) != 0 {
		t.Errorf("it reads bundles %v: callers that look only at bundles do not open costs", read)
	}
	for _, c := range Look(exp, nil, nil).Checks {
		if c.Result == "fix" {
			t.Errorf("ui.view of the costs screen: %+v", c)
		}
	}
}

func sortedJSON(raw []byte) string {
	var v any
	json.Unmarshal(raw, &v)
	out, _ := json.Marshal(v)
	return string(out)
}

func TestExpandCostsKeepsTheRest(t *testing.T) {
	parts := mustPart(t, moneyCard)
	use := `{"type":"use","part":"money-card","with":{"label":"a","value":1,"daily":[]}}`
	if got := blockTypes(ExpandCosts(costsSpec(`{"type":"divider"},`+use+`,{"type":"costs"},{"type":"divider"}`), parts)); got != "divider use "+opened+" divider" {
		t.Errorf("uses stay: %s", got)
	}
	plain := costsSpec(`{"type":"divider"}`)
	if got := ExpandCosts(plain, nil); string(got) != string(plain) {
		t.Errorf("a screen without costs changed: %s", got)
	}
	fill := func(n int) string { return strings.Repeat(`{"type":"divider"},`, n) }
	if got := len(blocksOf(ExpandCosts(costsSpec(fill(53)+`{"type":"costs"}`), nil))); got != 60 {
		t.Errorf("60 blocks fit: %d", got)
	}
	if got := len(blocksOf(ExpandCosts(costsSpec(fill(54)+`{"type":"costs"}`), nil))); got != 55 {
		t.Errorf("61 blocks are over the limit, so costs stays: %d", got)
	}
	// the use draws 3 blocks: the agent must not read a screen it cannot put back
	if got := len(blocksOf(ExpandCosts(costsSpec(fill(51)+use+`,{"type":"costs"}`), parts))); got != 53 {
		t.Errorf("a use counts as the blocks it draws: %d", got)
	}
}

// drawn is the app's number, at the agent's. The app shows uses expanded; costs too when it says so.
func TestAgentBlockOfACostsScreen(t *testing.T) {
	parts := mustPart(t, moneyCard)
	use := `{"type":"use","part":"money-card","with":{"label":"a","value":1,"daily":[]}}`
	first, middle := `{"type":"costs"},{"type":"stat","label":"a","value":1}`, `{"type":"divider"},{"type":"costs"},{"type":"divider"}`
	mixed := use + `,{"type":"costs"},` + use + `,{"type":"divider"}`
	big := strings.Repeat(`{"type":"divider"},`, 54) + `{"type":"costs"},{"type":"divider"}` // over 60 opened: the app still draws costs opened
	for _, c := range []struct {
		name, blocks string
		drawn        int
		costsDrawn   bool
		label        string
		at           int
		typ, part    string
	}{
		{"new app, first of costs", first, 0, true, "", 0, "period", ""},
		{"new app, last of costs", first, 6, true, "", 6, "budget", ""},
		{"new app, after costs", first, 7, true, "", 7, "", ""},
		{"new app, before costs", middle, 0, true, "", 0, "", ""},
		{"new app, inside costs", middle, 4, true, "", 4, "bars", ""},
		{"new app, behind costs", middle, 8, true, "", 8, "", ""},
		{"new app, the first use", mixed, 2, true, "", 0, "", "money-card"},
		{"new app, costs behind a use", mixed, 3, true, "", 1, "period", ""},
		{"new app, end of costs behind a use", mixed, 9, true, "", 7, "budget", ""},
		{"new app, the second use", mixed, 12, true, "", 8, "", "money-card"},
		{"new app, behind both", mixed, 13, true, "", 9, "", ""},
		{"old app, a part of costs", first, 0, false, "기간 막대", 3, "bars", ""},
		{"old app, a part of costs in English", first, 0, false, "By source", 4, "hbars", ""},
		{"old app, costs without a part", first, 0, false, "비용", 1, "stat", ""},
		{"old app, after costs", first, 1, false, "a", 7, "", ""},
		{"old app, before costs", middle, 0, false, "", 0, "", ""},
		{"old app, behind costs", middle, 2, false, "", 8, "", ""},
		{"old app, costs behind a use", mixed, 3, false, "Monthly budget", 7, "budget", ""},
		{"old app, the second use", mixed, 6, false, "", 8, "", "money-card"},
		{"old app, behind both", mixed, 7, false, "", 9, "", ""},
		{"new app, a part of costs the agent reads whole", big, 57, true, "", 54, "costs", ""},
		{"new app, behind costs the agent reads whole", big, 61, true, "", 55, "", ""},
		{"two costs", `{"type":"costs"},{"type":"costs"}`, 8, true, "", 8, "stat", ""},
	} {
		at, typ, part := AgentBlock(costsSpec(c.blocks), parts, c.drawn, c.costsDrawn, c.label)
		if at != c.at || typ != c.typ || part != c.part {
			t.Errorf("%s: got %d %q %q, want %d %q %q", c.name, at, typ, part, c.at, c.typ, c.part)
		}
	}
	over := costsSpec(`{"type":"costs"},` + strings.TrimSuffix(strings.Repeat(`{"type":"divider"},`, 54), ","))
	if at, typ, _ := AgentBlock(over, nil, 0, false, "Forecast"); at != 0 || typ != "costs" {
		t.Errorf("an older app and the agent both have costs whole: %d %q", at, typ)
	}
}

// Every name an older app gives a part of costs points at the block that shows it.
func TestOldCostsPartNames(t *testing.T) {
	for i, names := range map[int][2]string{0: {"기간 고르기", "Choose period"}, 1: {"쓴 돈", "Spent"}, 3: {"기간 막대", "Over time"},
		4: {"어디서 썼나", "By source"}, 5: {"예상 비용", "Forecast"}, 6: {"한 달 예산", "Monthly budget"}} {
		for _, n := range names {
			if got := oldCostsPart(n); got != i {
				t.Errorf("%s: block %d, want %d", n, got, i)
			}
		}
	}
}

func TestExpandCostsKeepsHideConditions(t *testing.T) {
	raw := []byte(`{"version": 1, "id": "c", "title": "c", "icon": "chart.bar", "blocks": [{"type": "costs", "hideWhenData": "off"}]}`)
	got := blocksOf(ExpandCosts(raw, nil))
	if len(got) != len(cat.Expands["costs"]) {
		t.Fatalf("%d blocks", len(got))
	}
	for i, b := range got {
		var x struct {
			Type         string `json:"type"`
			HideWhenData string `json:"hideWhenData"`
		}
		json.Unmarshal(b, &x)
		if x.Type != headOf(cat.Expands["costs"][i]).Type || x.HideWhenData != "off" {
			t.Errorf("blocks[%d] = %s", i, b)
		}
	}
}

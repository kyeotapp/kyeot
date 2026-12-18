package uicatalog

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Agents read prop limits from the catalog before uploading, so the validator's prop limits must be there and agree across components.
func TestCatalogCarriesValidatorLimits(t *testing.T) {
	for _, name := range []string{"decimals", "limit", "highlight", "ratio", "days"} {
		if _, ok := numberRange[name]; !ok {
			t.Errorf("number prop %q has no min/max in the catalog", name)
		}
	}
	for typ, c := range cat.Components {
		for name, p := range c.Props {
			if p.Kind == "number" && numberRange[name] != (numRange{}) && (p.Min == nil || p.Max == nil) {
				t.Errorf("%s.%s: other components give %q a range, this one does not", typ, name, name)
			}
			if p.Min != nil && p.Max != nil && numberRange[name] != (numRange{*p.Min, *p.Max, p.Integer}) {
				t.Errorf("%s.%s: range differs from another component's %q", typ, name, name)
			}
			if name == "ranges" && (p.MinItems != 2 || p.MaxItems != 6) {
				t.Errorf("%s.ranges: minItems/maxItems %d/%d", typ, p.MinItems, p.MaxItems)
			}
		}
	}
	l := cat.Limits
	if l.MaxTextLength == 0 || l.MaxItems == 0 || l.MaxNumber == 0 || l.MaxSheetBlocks == 0 || l.MaxEntries == 0 {
		t.Fatalf("catalog limits missing: %+v", l)
	}
}

// One past each catalog limit is rejected and the limit itself passes.
func TestCatalogLimitsAreEnforced(t *testing.T) {
	scr := func(b string) []byte {
		return []byte(`{"version":1,"id":"a","title":"t","blocks":[` + b + `]}`)
	}
	n := func(typ, name string) float64 { return *cat.Components[typ].Props[name].Max }
	ml := func(typ, name string) int { return cat.Components[typ].Props[name].MaxLength }
	picks := func(k int) string {
		var p []string
		for i := range k {
			p = append(p, fmt.Sprintf(`{"key":"k%d","label":"c%d"}`, i, i))
		}
		return `[` + strings.Join(p, ",") + `]`
	}
	rng := func(k int) string {
		var r []string
		for i := range k {
			r = append(r, fmt.Sprintf(`{"key":"r%d","label":"r%d"}`, i, i))
		}
		return `[` + strings.Join(r, ",") + `]`
	}
	names := func(k int) string {
		var b []string
		for i := range k {
			b = append(b, fmt.Sprintf(`"b%d"`, i))
		}
		return `[` + strings.Join(b, ",") + `]`
	}
	maxRanges := cat.Components["line"].Props["ranges"].MaxItems
	for name, tc := range map[string]struct{ ok, bad string }{
		"rank.limit": {fmt.Sprintf(`{"type":"rank","items":[],"limit":%g}`, n("rank", "limit")), fmt.Sprintf(`{"type":"rank","items":[],"limit":%g}`, n("rank", "limit")+1)},
		"calendar.days": {fmt.Sprintf(`{"type":"calendar","items":[],"days":%g}`, n("calendar", "days")),
			fmt.Sprintf(`{"type":"calendar","items":[],"days":%g}`, n("calendar", "days")+1)},
		"stat.decimals": {fmt.Sprintf(`{"type":"stat","label":"a","value":1,"decimals":%g}`, n("stat", "decimals")),
			fmt.Sprintf(`{"type":"stat","label":"a","value":1,"decimals":%g}`, n("stat", "decimals")+1)},
		"list.titleStatus": {fmt.Sprintf(`{"type":"list","title":"a","items":[],"titleStatus":%q}`, strings.Repeat("x", ml("list", "titleStatus"))),
			fmt.Sprintf(`{"type":"list","title":"a","items":[],"titleStatus":%q}`, strings.Repeat("x", ml("list", "titleStatus")+1))},
		"button.note": {fmt.Sprintf(`{"type":"button","label":"a","say":"b","note":%q}`, strings.Repeat("x", ml("button", "note"))),
			fmt.Sprintf(`{"type":"button","label":"a","say":"b","note":%q}`, strings.Repeat("x", ml("button", "note")+1))},
		"button.sentText": {fmt.Sprintf(`{"type":"button","label":"a","say":"b","quiet":true,"sentText":%q}`, strings.Repeat("x", ml("button", "sentText"))),
			fmt.Sprintf(`{"type":"button","label":"a","say":"b","quiet":true,"sentText":%q}`, strings.Repeat("x", ml("button", "sentText")+1))},
		"refresh.bundles": {`{"type":"refresh","bundles":` + names(cat.Components["refresh"].Props["bundles"].MaxItems) + `}`,
			`{"type":"refresh","bundles":` + names(cat.Components["refresh"].Props["bundles"].MaxItems+1) + `}`},
		"refresh.bundles empty": {`{"type":"refresh","bundles":` + names(cat.Components["refresh"].Props["bundles"].MinItems) + `}`,
			`{"type":"refresh","bundles":` + names(cat.Components["refresh"].Props["bundles"].MinItems-1) + `}`},
		"pick.items": {`{"type":"pick","items":` + picks(cat.Components["pick"].Props["items"].MaxItems) + `}`,
			`{"type":"pick","items":` + picks(cat.Components["pick"].Props["items"].MaxItems+1) + `}`},
		"line.ranges": {`{"type":"line","labels":["a"],"series":[{"name":"s","values":[1]}],"ranges":` + rng(maxRanges) + `}`,
			`{"type":"line","labels":["a"],"series":[{"name":"s","values":[1]}],"ranges":` + rng(maxRanges+1) + `}`},
		"text": {fmt.Sprintf(`{"type":"text","text":%q}`, strings.Repeat("x", cat.Limits.MaxTextLength)),
			fmt.Sprintf(`{"type":"text","text":%q}`, strings.Repeat("x", cat.Limits.MaxTextLength+1))},
	} {
		if !json.Valid(scr(tc.ok)) || !json.Valid(scr(tc.bad)) {
			t.Fatalf("%s: test JSON is broken", name)
		}
		if _, err := Validate(scr(tc.ok)); err != nil {
			t.Errorf("%s at the limit: %v", name, err)
		}
		if _, err := Validate(scr(tc.bad)); err == nil {
			t.Errorf("%s one past the limit passed", name)
		}
	}
}

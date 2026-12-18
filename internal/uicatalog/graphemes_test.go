package uicatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

// Expected counts match Intl.Segmenter (the app's counter) except where noted.
var graphemeCases = []struct {
	s    string
	want int
}{
	{"", 0},
	{"Revenue", 7},
	{"수익", 2},
	{"\r\n", 1},
	{"e\u0301", 1},        // combining acute
	{"a\u0308\u0301b", 2}, // two combining marks
	{"\u1112\u1161\u11ab\u1100\u1173\u11af", 2}, // 한글 as conjoining jamo (NFD)
	{"👍🏽", 1},      // skin tone
	{"👨‍👩‍👧‍👦", 1}, // ZWJ family
	{"🏳️‍🌈", 1},    // flag ZWJ with VS16
	{"❤️", 1},      // VS16
	{"🇰🇷🇯🇵", 2},    // regional indicator pairs
	{"🇰🇷🇯", 2},     // odd regional indicator
	{"🏴\U000E0067\U000E0062\U000E0073\U000E0063\U000E0074\U000E007F", 1}, // tag sequence
	{"1️⃣", 1},      // keycap
	{"क्षि", 2},     // Intl says 1 (GB9c conjunct); we count higher
	{"a\u200db", 2}, // ZWJ not between pictographs
}

func TestGraphemeCount(t *testing.T) {
	for _, c := range graphemeCases {
		if got := graphemeCount(c.s); got != c.want {
			t.Errorf("graphemeCount(%q) = %d, want %d", c.s, got, c.want)
		}
	}
}

func TestValidateTitleCountsGraphemes(t *testing.T) {
	spec := func(title string) []byte {
		b, _ := json.Marshal(title)
		return []byte(`{"version":1,"id":"a","title":` + string(b) + `,"icon":"i","blocks":[{"type":"divider"}]}`)
	}
	ok := map[string]string{
		"20 hangul":          strings.Repeat("가", 20),
		"20 ascii":           strings.Repeat("a", 20),
		"20 ZWJ families":    strings.Repeat("👨‍👩‍👧‍👦", 20),
		"20 skin-tone emoji": strings.Repeat("👍🏽", 20),
		"20 combining e":     strings.Repeat("e\u0301", 20),
		"20 NFD hangul":      strings.Repeat("\u1112\u1161\u11ab", 20),
		"20 flags":           strings.Repeat("🇰🇷", 20),
		"1 char":             "가",
	}
	for name, title := range ok {
		if _, err := Validate(spec(title)); err != nil {
			t.Errorf("%s: rejected: %v", name, err)
		}
	}
	bad := map[string]string{
		"empty":           "",
		"21 hangul":       strings.Repeat("가", 21),
		"21 ascii":        strings.Repeat("a", 21),
		"21 ZWJ families": strings.Repeat("👨‍👩‍👧‍👦", 21),
		"21 combining e":  strings.Repeat("e\u0301", 21),
		"21 NFD hangul":   strings.Repeat("\u1112\u1161\u11ab", 21),
	}
	for name, title := range bad {
		if _, err := Validate(spec(title)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

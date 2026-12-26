package uicatalog

import (
	"math"
	"testing"
)

// The widths are what Apple's own text engine gives for the system font (NSString.size), in em of the size, without letter spacing.
func TestTextWidthMatchesTheSystemFont(t *testing.T) {
	const fox, run = "The quick brown fox jumps over the lazy dog", "오늘 아침 7시 30분에 한강 공원에서 5.2km 달리기"
	for _, c := range []struct {
		s    string
		size float64
		bold bool
		em   float64
	}{
		{fox, 12, false, 21.0303}, {fox, 13, true, 21.5676}, {fox, 14, false, 20.5684}, {fox, 15, true, 21.1477}, {fox, 16, false, 20.1904}, {fox, 17, true, 20.7278}, {fox, 28, false, 18.9448},
		{run, 12, false, 20.5129}, {run, 14, false, 20.3517}, {run, 16, false, 20.2199}, {run, 17, true, 20.2736},
	} {
		got := textWidth(c.s, typeStyle{size: c.size, bold: c.bold}, 1) / c.size
		if math.Abs(got-c.em)/c.em > 0.01 {
			t.Errorf("%.20q at %v (bold %v) is %.3f em, the system font %.3f", c.s, c.size, c.bold, got, c.em)
		}
	}
	// Large type is the size it is drawn at, not the base size's look scaled up.
	if a, b := textWidth(fox, typeStyle{size: 12}, 1.5), textWidth(fox, typeStyle{size: 18}, 1); math.Abs(a-b) > 0.001 {
		t.Errorf("12 at 1.5 is %v, 18 is %v", a, b)
	}
}

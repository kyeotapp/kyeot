package uicatalog

import "unicode"

// Advance widths in em of the iOS system font, measured per character (space to ~) in regular and semibold at 17 points; tracking gives the rest. Hangul, kana and Chinese characters all take wideEm.
var (
	regularEm = [95]float64{0.256, 0.286, 0.452, 0.604, 0.604, 0.9, 0.686, 0.271, 0.356, 0.356, 0.446, 0.604, 0.271, 0.446, 0.271, 0.279, 0.604, 0.438, 0.578, 0.602, 0.618, 0.593, 0.611, 0.562, 0.613, 0.611, 0.271, 0.271, 0.604, 0.604, 0.604, 0.487, 0.893, 0.648, 0.632, 0.69, 0.701, 0.57, 0.547, 0.721, 0.717, 0.242, 0.513, 0.633, 0.542, 0.849, 0.717, 0.746, 0.61, 0.746, 0.628, 0.612, 0.608, 0.712, 0.648, 0.942, 0.653, 0.63, 0.636, 0.356, 0.279, 0.356, 0.604, 0.521, 0.475, 0.526, 0.589, 0.534, 0.589, 0.546, 0.336, 0.584, 0.563, 0.222, 0.221, 0.518, 0.228, 0.845, 0.558, 0.565, 0.585, 0.584, 0.365, 0.489, 0.338, 0.558, 0.517, 0.749, 0.499, 0.518, 0.514, 0.356, 0.233, 0.356, 0.604}
	boldEm    = [95]float64{0.241, 0.314, 0.51, 0.631, 0.631, 0.97, 0.707, 0.304, 0.386, 0.386, 0.454, 0.631, 0.304, 0.454, 0.304, 0.298, 0.639, 0.469, 0.603, 0.628, 0.646, 0.621, 0.641, 0.585, 0.648, 0.641, 0.304, 0.304, 0.631, 0.631, 0.631, 0.515, 0.898, 0.686, 0.655, 0.707, 0.714, 0.587, 0.563, 0.73, 0.743, 0.274, 0.553, 0.665, 0.559, 0.869, 0.733, 0.756, 0.634, 0.756, 0.654, 0.636, 0.625, 0.726, 0.678, 0.969, 0.685, 0.663, 0.645, 0.386, 0.298, 0.386, 0.631, 0.549, 0.475, 0.55, 0.612, 0.552, 0.612, 0.565, 0.369, 0.607, 0.591, 0.247, 0.247, 0.555, 0.254, 0.884, 0.586, 0.584, 0.608, 0.608, 0.396, 0.516, 0.372, 0.586, 0.542, 0.795, 0.535, 0.552, 0.531, 0.386, 0.259, 0.386, 0.631}
)

const wideEm = 0.865

// typeStyle is one of the app's text sizes in points.
type typeStyle struct {
	size, spacing float64
	bold          bool
}

var (
	headlineText = typeStyle{17, -0.2, true}
	bodyText     = typeStyle{16, -0.1, false}
	subText      = typeStyle{14, 0, false}
	labelText    = typeStyle{13, 0, true}
	captionText  = typeStyle{12, 0, false}
	buttonText   = typeStyle{15, 0, true}
)

func charEm(r rune, bold bool) float64 {
	switch {
	case r >= ' ' && r <= '~' && bold:
		return boldEm[r-' ']
	case r >= ' ' && r <= '~':
		return regularEm[r-' ']
	case r >= 0x1100:
		if r >= 0x1F000 {
			return 1.25
		}
		if unicode.Is(unicode.Mn, r) || r == 0x200D || r == 0xFE0F {
			return 0
		}
		return wideEm
	}
	return 0.6
}

// tracking is what the system font adds to each of its own characters at this size, in em of it: small text is set wider. Hangul stays the same.
func tracking(size float64) float64 {
	at := [][2]float64{{12, 0.0254}, {13, 0.0195}, {14, 0.0146}, {15, 0.0098}, {16, 0.0059}, {17, 0}, {28, -0.0231}}
	if size <= at[0][0] {
		return at[0][1]
	}
	for i := 1; i < len(at); i++ {
		if a, b := at[i-1], at[i]; size <= b[0] {
			return a[1] + (b[1]-a[1])*(size-a[0])/(b[0]-a[0])
		}
	}
	return at[len(at)-1][1]
}

// textWidth is how wide s is on one line, in points.
func textWidth(s string, t typeStyle, scale float64) float64 {
	w, size := 0.0, t.size*scale
	track := tracking(size)
	for _, r := range s {
		em := charEm(r, t.bold)
		if r >= ' ' && r <= '~' {
			em += track
		}
		w += em*size + t.spacing
	}
	return w
}

// fitsLines reports whether s fits in width within lines lines, broken at spaces as the app does.
func fitsLines(s string, t typeStyle, scale, width float64, lines int) bool {
	const slack = 1 // rounding between the phone and this table
	if textWidth(s, t, scale) <= width+slack {
		return true
	}
	if width < t.size*scale { // not one letter: other texts took the row. Breaking words into it would never end
		return false
	}
	used, x := 1, 0.0
	space := textWidth(" ", t, scale)
	word := 0.0
	flush := func() {
		for word > width+slack { // a word longer than a line is broken inside
			if x > 0 {
				used, x = used+1, 0
			}
			word -= width
			used++
		}
		if word == 0 {
			return
		}
		if x > 0 && x+space+word > width+slack {
			used, x = used+1, word
		} else if x > 0 {
			x += space + word
		} else {
			x = word
		}
		word = 0
	}
	for _, r := range s {
		switch r {
		case '\n':
			flush()
			used, x = used+1, 0
		case ' ':
			flush()
		default:
			word += textWidth(string(r), t, scale)
		}
	}
	flush()
	return used <= lines
}

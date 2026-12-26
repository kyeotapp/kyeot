package uicatalog

import "unicode"

// Advance widths in em of the iOS system font, measured per character (space to ~) in regular and semibold. Hangul, kana and Chinese characters all take wideEm.
var (
	regularEm = [95]float64{0.205, 0.267, 0.403, 0.604, 0.604, 0.808, 0.669, 0.254, 0.322, 0.322, 0.4, 0.604, 0.215, 0.429, 0.215, 0.279, 0.606, 0.443, 0.566, 0.592, 0.604, 0.585, 0.617, 0.547, 0.6, 0.617, 0.215, 0.215, 0.604, 0.604, 0.604, 0.489, 0.875, 0.635, 0.604, 0.686, 0.679, 0.552, 0.528, 0.707, 0.699, 0.225, 0.495, 0.601, 0.524, 0.831, 0.699, 0.731, 0.578, 0.731, 0.599, 0.593, 0.581, 0.696, 0.631, 0.924, 0.635, 0.612, 0.617, 0.322, 0.279, 0.322, 0.604, 0.514, 0.5, 0.502, 0.554, 0.501, 0.554, 0.512, 0.304, 0.549, 0.539, 0.206, 0.205, 0.485, 0.204, 0.803, 0.527, 0.531, 0.549, 0.549, 0.308, 0.465, 0.301, 0.527, 0.483, 0.715, 0.468, 0.486, 0.468, 0.322, 0.216, 0.322, 0.604}
	boldEm    = [95]float64{0.2, 0.3, 0.442, 0.627, 0.633, 0.863, 0.691, 0.269, 0.362, 0.362, 0.442, 0.633, 0.232, 0.437, 0.232, 0.295, 0.639, 0.468, 0.591, 0.617, 0.633, 0.612, 0.641, 0.563, 0.632, 0.641, 0.232, 0.232, 0.633, 0.633, 0.633, 0.519, 0.883, 0.673, 0.628, 0.704, 0.693, 0.566, 0.542, 0.72, 0.719, 0.251, 0.537, 0.636, 0.537, 0.851, 0.709, 0.746, 0.604, 0.745, 0.626, 0.619, 0.595, 0.704, 0.663, 0.952, 0.668, 0.647, 0.626, 0.362, 0.295, 0.362, 0.642, 0.546, 0.5, 0.532, 0.583, 0.53, 0.582, 0.541, 0.338, 0.578, 0.569, 0.229, 0.229, 0.521, 0.229, 0.843, 0.56, 0.559, 0.579, 0.578, 0.345, 0.498, 0.337, 0.56, 0.518, 0.765, 0.508, 0.526, 0.493, 0.362, 0.233, 0.362, 0.633}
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
			return 1
		}
		if unicode.Is(unicode.Mn, r) || r == 0x200D || r == 0xFE0F {
			return 0
		}
		return wideEm
	}
	return 0.6
}

// textWidth is how wide s is on one line, in points.
func textWidth(s string, t typeStyle, scale float64) float64 {
	w := 0.0
	for _, r := range s {
		w += charEm(r, t.bold)*t.size*scale + t.spacing
	}
	return w
}

// fitsLines reports whether s fits in width within lines lines, broken at spaces as the app does.
func fitsLines(s string, t typeStyle, scale, width float64, lines int) bool {
	const slack = 1 // rounding between the phone and this table
	if textWidth(s, t, scale) <= width+slack {
		return true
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

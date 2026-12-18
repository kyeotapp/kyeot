package uicatalog

import "unicode"

// graphemeCount counts user-perceived characters with a stdlib subset of UAX #29.
// Rare scripts may count differently from a full segmenter.
func graphemeCount(s string) int {
	n := 0
	var prev rune
	first, riOdd, pictBase := true, false, false
	for _, r := range s {
		if first || breaks(prev, r, riOdd, pictBase) {
			n++
			riOdd, pictBase = false, false
		}
		if isRegional(r) {
			riOdd = !riOdd
		}
		if isPictographic(r) {
			pictBase = true
		}
		prev, first = r, false
	}
	return n
}

func breaks(prev, r rune, riOdd, pictBase bool) bool {
	switch {
	case prev == '\r' && r == '\n':
		return false
	case isControl(prev) || isControl(r):
		return true
	case hangulJoins(prev, r):
		return false
	case isExtend(r) || r == 0x200D || unicode.Is(unicode.Mc, r) || r == 0x0E33 || r == 0x0EB3:
		return false
	case prev == 0x200D && pictBase && isPictographic(r):
		return false
	case isRegional(prev) && isRegional(r) && riOdd:
		return false
	}
	return true
}

func isControl(r rune) bool {
	return r == '\r' || r == '\n' || (unicode.Is(unicode.Cc, r)) || r == 0x2028 || r == 0x2029
}

func isExtend(r rune) bool {
	return unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) ||
		(r >= 0x1F3FB && r <= 0x1F3FF) || // skin tone
		(r >= 0xE0020 && r <= 0xE007F) // tag sequence
}

func isRegional(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

func isPictographic(r rune) bool {
	return (r >= 0x1F000 && r <= 0x1FAFF && !isRegional(r) && !(r >= 0x1F3FB && r <= 0x1F3FF)) ||
		(r >= 0x2600 && r <= 0x27BF) || (r >= 0x2B00 && r <= 0x2BFF) ||
		r == 0x00A9 || r == 0x00AE || r == 0x203C || r == 0x2049 || r == 0x2122 ||
		(r >= 0x2190 && r <= 0x21FF) || (r >= 0x2300 && r <= 0x23FF)
}

type hangul int

const (
	hNone hangul = iota
	hL
	hV
	hT
	hLV
	hLVT
)

func hangulKind(r rune) hangul {
	switch {
	case (r >= 0x1100 && r <= 0x115F) || (r >= 0xA960 && r <= 0xA97C):
		return hL
	case (r >= 0x1160 && r <= 0x11A7) || (r >= 0xD7B0 && r <= 0xD7C6):
		return hV
	case (r >= 0x11A8 && r <= 0x11FF) || (r >= 0xD7CB && r <= 0xD7FB):
		return hT
	case r >= 0xAC00 && r <= 0xD7A3:
		if (r-0xAC00)%28 == 0 {
			return hLV
		}
		return hLVT
	}
	return hNone
}

func hangulJoins(prev, r rune) bool {
	a, b := hangulKind(prev), hangulKind(r)
	switch a {
	case hL:
		return b == hL || b == hV || b == hLV || b == hLVT
	case hLV, hV:
		return b == hV || b == hT
	case hLVT, hT:
		return b == hT
	}
	return false
}

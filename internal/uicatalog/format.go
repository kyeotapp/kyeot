package uicatalog

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// countUnits count things, so a whole number of them never gets decimals.
var countUnits = []string{"개", "건", "회", "명", "번", "곳", "대", "pcs", "items", "times"}

// formatValue writes a number as the app does in Korean (formatValue in the app's ui/env.tsx, testdata/shared/numbers.json). Not a number: "—".
// decimals is nil when the part leaves it to the size of the number.
func formatValue(v any, unit string, decimals any) string {
	f, ok := v.(float64)
	if !ok {
		return "—"
	}
	abs, whole := math.Abs(f), f == math.Trunc(f)
	d, given := decimals.(float64)
	digits := 3
	switch {
	case whole && slices.Contains(countUnits, unit):
		digits = 0
	case given && d >= 0:
		digits = int(min(6, math.Floor(d+0.5)))
	case abs >= 100 || whole:
		digits = 0
	case abs >= 1:
		digits = 2
	case unit == "USD" && abs < 0.01:
		digits = 4
	}
	body := new(big.Rat).SetFloat64(abs).FloatString(digits) // a half goes up, as toFixed does; strconv would take it to the even digit
	number, frac, dot := strings.Cut(body, ".")
	for i := len(number) - 3; i > 0; i -= 3 {
		number = number[:i] + "," + number[i:]
	}
	if dot {
		number += "." + frac
	}
	if f < 0 && strings.Trim(body, "0.") != "" {
		number = "-" + number
	}
	switch unit {
	case "":
		return number
	case "USD":
		return "$" + number
	case "KRW":
		return "₩" + number
	}
	if first, _ := utf8.DecodeRuneInString(unit); first == '%' || unicode.Is(unicode.Hangul, first) {
		return number + unit
	}
	return number + " " + unit
}

// written is a value in a place for words: a number stays as it was sent, without commas.
func written(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return plain(v)
}

// chartRows are the parts whose rows all have a number, in the unit and decimals of the block. Without a number the app counts 0, bars wait.
var chartRows = []string{"bars", "hbars", "donut", "funnel", "treemap", "rank"}

// appValue stands for a deck value, which only the app has.
const appValue = "(a value of the app)"

// rowValue is the value of a row as the app writes it, with the unit and decimals of its block.
func rowValue(typ string, o map[string]any, unit string, decimals any) string {
	v := o["value"]
	_, isNumber := v.(float64)
	switch {
	case typ == "stats":
		if t, ok := o["text"].(string); ok {
			return t
		}
		if d, ok := o["decimals"].(float64); ok {
			decimals = d
		}
		unit = plain(o["unit"])
	case slices.Contains(chartRows, typ):
		if !isNumber && v != appValue && typ != "bars" {
			v = 0.0
		}
	case typ == "keyvalue" && isNumber:
		unit = ""
	default:
		return plain(v)
	}
	if v == appValue {
		return appValue
	}
	return formatValue(v, unit, decimals)
}

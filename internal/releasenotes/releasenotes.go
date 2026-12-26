// Package releasenotes reads and checks the text of a server release: what the app tells people a new version changes.
package releasenotes

import (
	"regexp"
	"strings"
	"unicode"
)

const (
	MaxLines = 5   // per language
	MaxRunes = 200 // per line
)

var (
	noteTail  = regexp.MustCompile(`\s+by\s+@\S+\s+in\s+\S+\s*$`)
	noteLink  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	noteURL   = regexp.MustCompile(`https?://\S+`)
	noteMarks = strings.NewReplacer("**", "", "__", "", "`", "", "#", "", "[", "", "]", "")
)

// List takes the "## 바뀐 점" or "## Changes" section if there is one, else the list lines,
// and keeps only plain text: no control or direction characters, markdown marks, links, or PR credits.
func List(body string) []string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	if sec := section(lines, func(t string) bool { return strings.EqualFold(t, "## Changes") || t == "## 바뀐 점" }); sec != nil {
		lines = sec
	}
	return cleanLines(lines)
}

// headings maps a release-body heading to the language of the lines under it.
var headings = map[string]string{"## changes": "en", "## 바뀐 점": "ko"}

// ByLang reads each language's own section ("## Changes" English, "## 바뀐 점" Korean). Nil when the body has neither.
func ByLang(body string) map[string][]string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var out map[string][]string
	for head, lang := range headings {
		sec := section(lines, func(t string) bool { return strings.ToLower(t) == head })
		if notes := cleanLines(sec); len(notes) > 0 {
			if out == nil {
				out = map[string][]string{}
			}
			out[lang] = notes
		}
	}
	return out
}

// cleanLines keeps at most five list lines as plain text.
func cleanLines(lines []string) []string {
	var out []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "* ") && !strings.HasPrefix(l, "- ") {
			continue
		}
		l = noteTail.ReplaceAllString(l[2:], "")
		l = noteLink.ReplaceAllString(l, "$1")
		l = noteURL.ReplaceAllString(l, "")
		l = noteMarks.Replace(l)
		l = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == 0x200b || r == 0xfeff {
				return -1
			}
			return r
		}, l)
		l = strings.Join(strings.Fields(l), " ")
		if l == "" {
			continue
		}
		if r := []rune(l); len(r) > MaxRunes {
			l = string(r[:MaxRunes])
		}
		out = append(out, l)
		if len(out) == MaxLines {
			break
		}
	}
	return out
}

func section(lines []string, head func(string) bool) []string {
	start := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if start < 0 && head(t) {
			start = i + 1
			continue
		}
		if start >= 0 && strings.HasPrefix(t, "## ") {
			return lines[start:i]
		}
	}
	if start >= 0 {
		return lines[start:]
	}
	return nil
}

// Check returns one line per problem that would leave people without notes, or with cut ones: both languages are needed,
// each a list of 1 to MaxLines short lines. Korean lines follow the app's own wording (해요 style).
func Check(body string) []string {
	var out []string
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for _, head := range []string{"## Changes", "## 바뀐 점"} {
		var items []string
		for _, l := range section(lines, func(t string) bool { return t == head }) {
			l = strings.TrimSpace(l)
			switch {
			case l == "":
			case !strings.HasPrefix(l, "- ") && !strings.HasPrefix(l, "* "):
				out = append(out, head+": not a list line, the app would drop it: "+l)
			default:
				items = append(items, l)
			}
		}
		if len(items) == 0 {
			out = append(out, head+": missing or empty")
			continue
		}
		if len(items) > MaxLines {
			out = append(out, head+": too many lines, the app shows the first 5")
		}
		for _, l := range items {
			clean := cleanLines([]string{l})
			if len(clean) == 0 {
				out = append(out, head+": a line without text: "+l)
				continue
			}
			if strings.Contains(l, "TODO") {
				out = append(out, head+": unfinished: "+l)
			}
			if len([]rune(l)) > MaxRunes {
				out = append(out, head+": over 200 characters, the app would cut it: "+l)
			}
			if head == "## 바뀐 점" && !strings.HasSuffix(strings.TrimSuffix(clean[0], "."), "요") {
				out = append(out, head+": should end in 해요 style: "+l)
			}
		}
	}
	if len(out) == 0 && strings.Index(body, "## Changes") > strings.Index(body, "## 바뀐 점") {
		out = append(out, "put ## Changes first: older apps show the first section")
	}
	return out
}

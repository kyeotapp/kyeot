package server

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	mdFence     = regexp.MustCompile("^(```|~~~)")
	mdHeading   = regexp.MustCompile(`^#{1,6}(\s+|$)`)
	mdQuote     = regexp.MustCompile(`^(>\s?)+`)
	mdSubtext   = regexp.MustCompile(`^-#\s+`) // Discord small print
	mdListMark  = regexp.MustCompile(`^([-*+]|\d{1,3}[.)])\s+(\[[ xX]\]\s+)?`)
	mdTableRule = regexp.MustCompile(`^\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?$`)
	mdHrule     = regexp.MustCompile(`^([-*_]\s*){3,}$`)
	mdLink      = regexp.MustCompile(`!?\[([^\]]*)\]\((?:[^()\s]|\([^()\s]*\))*\)`)
	mdBold      = regexp.MustCompile(`(^|[^\w*])\*\*(\S(?:.*?\S)?)\*\*($|[^\w*])`)
	mdBoldU     = regexp.MustCompile(`\b__(\S(?:.*?\S)?)__\b`)
	mdStrike    = regexp.MustCompile(`~~(\S(?:.*?\S)?)~~`)
	mdItalic    = regexp.MustCompile(`(^|[^\w*])\*(\S(?:[^*]*?\S)?)\*`)
	mdCode      = regexp.MustCompile("`+([^`]*)`+")

	boldLine   = regexp.MustCompile(`^(\*\*[^*]+\*\*|__[^_]+__)$`)
	bareStatus = regexp.MustCompile(`(?i)^[\w \[\]()-]*(fail|error|blocked)[\w \[\]()-]*$`) // "script failed": the reason is on a later line
)

const minSummaryRunes = 8

// routineText is the part of a routine result its notification shows: the first line, or all of it when that line
// is only a title, a lead-in ending in ":", a bare status, or too short to say what happened.
func routineText(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(dropHidden(s)), "\n")
	first = strings.TrimSpace(first)
	if mdHeading.MatchString(first) || boldLine.MatchString(first) || strings.HasPrefix(first, "|") {
		return s
	}
	plain := pushText(first, pushBodyRunes)
	if utf8.RuneCountInString(plain) < minSummaryRunes || strings.HasSuffix(plain, ":") || bareStatus.MatchString(plain) {
		return s
	}
	return first
}

// dropHidden removes zero-width characters, except a joiner inside an emoji such as 👩‍💻.
func dropHidden(s string) string {
	r := []rune(s)
	out := make([]rune, 0, len(r))
	for i, c := range r {
		switch c {
		case 0x200B, 0x200C, 0x2060, 0xFEFF:
			continue
		case 0x200D:
			if i == 0 || i == len(r)-1 || !emojiPart(r[i-1]) || !emojiPart(r[i+1]) {
				continue
			}
		}
		out = append(out, c)
	}
	return string(out)
}

func emojiPart(r rune) bool { return r == 0xFE0F || unicode.In(r, unicode.So, unicode.Sk) }

// pushText turns an agent's markdown into one plain line of at most max runes for a notification.
// A cut lands on a space or a path separator, and ends in "…".
func pushText(s string, max int) string {
	var parts []string
	for _, line := range strings.Split(dropHidden(s), "\n") {
		line = strings.TrimSpace(line)
		if mdFence.MatchString(line) || mdTableRule.MatchString(line) || mdHrule.MatchString(line) {
			continue
		}
		line = mdQuote.ReplaceAllString(line, "")
		line = mdHeading.ReplaceAllString(line, "")
		line = mdSubtext.ReplaceAllString(line, "")
		line = mdListMark.ReplaceAllString(line, "")
		if strings.HasPrefix(line, "|") || strings.HasSuffix(line, "|") {
			line = strings.ReplaceAll(strings.Trim(line, "|"), "|", " ")
		}
		line = inlinePlain(line)
		if line = strings.Join(strings.Fields(line), " "); line == "" {
			continue
		}
		parts = append(parts, line)
	}
	return cutAtSpace(strings.Join(parts, " "), max)
}

// inlinePlain leaves the inside of code spans as written.
func inlinePlain(s string) string {
	var b strings.Builder
	at := 0
	for _, m := range mdCode.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(emphasisPlain(s[at:m[0]]))
		b.WriteString(s[m[2]:m[3]])
		at = m[1]
	}
	b.WriteString(emphasisPlain(s[at:]))
	return b.String()
}

func emphasisPlain(s string) string {
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdBold.ReplaceAllString(s, "$1$2$3")
	s = mdBoldU.ReplaceAllString(s, "$1")
	s = mdStrike.ReplaceAllString(s, "$1")
	return mdItalic.ReplaceAllString(s, "$1$2")
}

func cutAtSpace(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	head := string(r[:max-1]) // room for the ellipsis
	at := strings.LastIndex(head, " ")
	if i := strings.LastIndexAny(head, "/\\"); i+1 > at {
		at = i + 1 // inside a long path or URL: end on its separator
	}
	if at > 0 && utf8.RuneCountInString(head[:at]) > max/2 {
		head = head[:at]
	}
	return strings.TrimRight(head, " ") + "…"
}

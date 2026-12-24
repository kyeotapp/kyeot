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

	boldLine    = regexp.MustCompile(`^[^\p{L}\p{N}*_]*(\*{2,3}[^*]+\*{2,3}|__[^_]+__)$`) // marks and emoji may lead
	setextRule  = regexp.MustCompile(`^=+$`)
	dateEnd     = regexp.MustCompile(`(^|[·|(-]\s*)\d{1,4}[./-]\d{1,2}([./-]\d{1,2})?\.?\)?(\s*\(\S{1,3}\))?$`)                // "Weekly contests · 12/21"
	sentenceEnd = regexp.MustCompile(`([.!?。！？다]|[^개]요)$`)                                                                     // 개요 (overview) is a title
	bareStatus  = regexp.MustCompile(`(?i)^[\w \[\]()-]*(fail|error|blocked|exited with)[\w \[\]()-]*\.?$|^[^:：]*실패[^\s:：]*$`) // the reason is on a later line
)

const (
	minSummaryRunes  = 8
	titleRunes       = 20 // up to this long and not ending like a sentence, a line reads as a title
	routineNameRunes = 60 // keeps the sentence after the name inside pushBodyRunes
)

// routineText is the part of a routine result its notification shows: the first line, or all of it when that line
// alone would hide the news (a title, a lead-in ending in ":", a bare status, too short). All of it starts with the
// same line, so a doubtful line counts as a title.
func routineText(s string) string {
	first, rest, _ := strings.Cut(strings.TrimSpace(dropHidden(s)), "\n")
	first = strings.TrimSpace(first)
	second, _, _ := strings.Cut(rest, "\n")
	if mdHeading.MatchString(first) || boldLine.MatchString(first) || strings.HasPrefix(first, "|") || setextRule.MatchString(strings.TrimSpace(second)) {
		return s
	}
	plain := pushText(first, pushBodyRunes)
	n := utf8.RuneCountInString(plain)
	switch {
	case n < minSummaryRunes,
		n <= titleRunes && !sentenceEnd.MatchString(plain),
		strings.HasSuffix(plain, ":"), strings.HasSuffix(plain, "："),
		dateEnd.MatchString(plain), bareStatus.MatchString(plain):
		return s
	}
	return first
}

// rawError matches a body that is program output: a failure whose sender left ok out, such as an older bridge.
var rawError = regexp.MustCompile(`Traceback \(most|^(script failed|monitor source failed|BLOCKED (\(configuration\)|The assembled prompt)|blocked \(unrunnable job\)|Script execution failed:|Script exited with code -?[1-9]|[\w.]*(Error|Exception): )`)

// routineFailedText is empty when nothing of the name is left as plain text.
func routineFailedText(name string) string {
	if name = pushText(name, routineNameRunes); name == "" {
		return ""
	}
	return name + " 실행이 실패했어요"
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
		if mdFence.MatchString(line) || mdTableRule.MatchString(line) || mdHrule.MatchString(line) || setextRule.MatchString(line) {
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

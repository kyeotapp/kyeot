package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode"
)

const (
	notesMax     = 5
	noteRunes    = 200
	notesMaxBody = 256 << 10
)

var (
	noteTail  = regexp.MustCompile(`\s+by\s+@\S+\s+in\s+\S+\s*$`)
	noteLink  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	noteURL   = regexp.MustCompile(`https?://\S+`)
	noteMarks = strings.NewReplacer("**", "", "__", "", "`", "", "#", "", "[", "", "]", "")
)

// fetchNotes GETs one release from the GitHub API and returns at most five plain lines for people.
// A release whose tag is not v<version> gives no notes.
func fetchNotes(ctx context.Context, client *http.Client, url, version, current string) ([]string, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, errors.New("not https")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(url, version), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "kyeot/"+current)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var rel struct {
		Tag  string `json:"tag_name"`
		Body string `json:"body"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, notesMaxBody)).Decode(&rel); err != nil {
		return nil, err
	}
	if rel.Tag != "v"+version {
		return nil, fmt.Errorf("tag %q is not v%s", rel.Tag, version)
	}
	return releaseNotes(rel.Body), nil
}

// releaseNotes takes the "## 바뀐 점" or "## Changes" section if there is one, else the list lines,
// and keeps only plain text: no control or direction characters, markdown marks, links, or PR credits.
func releaseNotes(body string) []string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	if sec := section(lines); sec != nil {
		lines = sec
	}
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
		if r := []rune(l); len(r) > noteRunes {
			l = string(r[:noteRunes])
		}
		out = append(out, l)
		if len(out) == notesMax {
			break
		}
	}
	return out
}

func section(lines []string) []string {
	start := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if start < 0 && (strings.EqualFold(t, "## Changes") || t == "## 바뀐 점") {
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

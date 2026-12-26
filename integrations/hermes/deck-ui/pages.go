package deckui

import (
	"embed"
	"io/fs"
	"slices"
	"strings"

	"github.com/kyeotapp/kyeot/internal/guide"
)

// pages holds what only Hermes reads: its own pages, the preamble of SKILL.md, and <page>.after.md, which is appended
// to the general page of that name. They ship in this binary and are never fetched.
//
//go:embed pages/*.md
var pageFiles embed.FS

const (
	preamblePage = "preamble"
	afterSuffix  = ".after"
)

func pageFile(name string) (string, bool) {
	b, err := pageFiles.ReadFile("pages/" + name + ".md")
	return string(b), err == nil
}

func pageNames(keep func(name string) bool) []string {
	entries, _ := fs.ReadDir(pageFiles, "pages")
	var out []string
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".md"); ok && keep(n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// OwnPages lists the pages only a Hermes bridge serves.
func OwnPages() []string {
	return pageNames(func(n string) bool { return guide.ValidName(n) && n != preamblePage })
}

// Additions lists the general pages that get a Hermes addition.
func Additions() []string {
	var out []string
	for _, n := range pageNames(func(n string) bool { return strings.HasSuffix(n, afterSuffix) }) {
		out = append(out, strings.TrimSuffix(n, afterSuffix))
	}
	return out
}

// Preamble is the Hermes-only text that goes in front of the start page in SKILL.md.
func Preamble() string {
	s, _ := pageFile(preamblePage)
	return s
}

// PageSource is the unrendered text a bridge serves for name: a Hermes page, or the general page with its Hermes addition.
func PageSource(name string) (string, bool) {
	if !guide.ValidName(name) || name == preamblePage {
		return "", false
	}
	if src, ok := pageFile(name); ok {
		return src, true
	}
	src, ok := guide.Source(name)
	if !ok {
		return "", false
	}
	if after, ok := pageFile(name + afterSuffix); ok {
		src = strings.TrimRight(src, "\n") + "\n\n" + after
	}
	return src, true
}

// Page is a page as a bridge at base serves it, with calls written as curl commands for that address.
func Page(name, base string) (string, error) { return PageTagged(name, base, "") }

// PageTagged is Page with the body files of its calls named with tag (BridgeTagged).
func PageTagged(name, base, tag string) (string, error) {
	src, ok := PageSource(name)
	if !ok {
		return "", guide.ErrNotFound
	}
	text, err := guide.Render(src, BridgeTagged(base, tag))
	return deckAddress(text, base), err
}

// deckToken is what a Hermes page writes where this bridge's own address goes, inside a routine prompt or a script.
const deckToken = "{DECK}"

func deckAddress(text, base string) string { return strings.ReplaceAll(text, deckToken, base) }

// SkillVersion is the version written into the generated SKILL.md.
const SkillVersion = "2.0.0"

// description is what Hermes shows its model: only the first 57 characters reach the system prompt, so they say when to read the skill.
const description = "Kyeot (곁) app: tabs, screens, notes, routines. Start here before you build or change a tab or screen, write down or find a note, handle a message sent from a screen, or create or edit any routine."

const frontMatterText = `---
name: deck-ui
description: "` + description + `"
version: ` + SkillVersion + `
author: kyeot
license: MIT
platforms: [macos, linux]
metadata:
  hermes:
    tags: [kyeot, 곁, UI, tab, 탭, dashboard, 대시보드, screen, 화면, note, 메모, routine, 루틴]
---
`

// Generated is SKILL.md as built from the pages: the front matter, the preamble, then the start page written for the
// default local address. The checked-in file must equal it (TestSkillIsGenerated); `go generate ./integrations/hermes/deck-ui` rewrites it.
func Generated() ([]byte, error) {
	start, err := Page(guide.Start, "http://"+defaultAddr)
	if err != nil {
		return nil, err
	}
	return []byte(frontMatterText + "\n" + deckAddress(strings.TrimSpace(Preamble()), "http://"+defaultAddr) + "\n\n" + start), nil
}

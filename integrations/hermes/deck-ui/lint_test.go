package deckui

import (
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/guide/guidelint"
)

// hermesDocs is what only a Hermes bridge serves, as lint documents.
func hermesDocs() []guidelint.Doc {
	var docs []guidelint.Doc
	for _, n := range OwnPages() {
		text, _ := pageFile(n)
		docs = append(docs, guidelint.Doc{Path: "integrations/hermes/deck-ui/pages/" + n + ".md", Name: n, Kind: guidelint.Page, Hermes: true, Text: text})
	}
	for _, n := range Additions() {
		text, _ := pageFile(n + afterSuffix)
		docs = append(docs, guidelint.Doc{Path: "integrations/hermes/deck-ui/pages/" + n + afterSuffix + ".md", Name: n, Kind: guidelint.Addition, Hermes: true, Text: text})
	}
	return append(docs, guidelint.Doc{Path: "integrations/hermes/deck-ui/pages/preamble.md", Name: preamblePage, Kind: guidelint.Preamble, Hermes: true, Text: Preamble()})
}

// The Hermes pages pass the same lint as the general ones, read together with them: links, reach from the start page
// and topics cross the two sets. Problems in the general files are reported by TestGuideLint in internal/guide; here
// only the Hermes files and what the additions do to a general page (its size) count.
func TestHermesPagesLint(t *testing.T) {
	general := guidelint.General()
	alone := map[guidelint.Problem]bool{}
	for _, p := range guidelint.Check(general, guidelint.Options{Dialects: []guide.Dialect{guide.WS}}) {
		alone[p] = true
	}
	opts := guidelint.Options{Dialects: []guide.Dialect{guide.WS, Bridge("http://" + defaultAddr)}}
	for _, p := range guidelint.Check(append(general, hermesDocs()...), opts) {
		if !alone[p] {
			t.Errorf("%s", p)
		}
	}
}

// A Hermes page never takes the name of a general page (it would hide it on the bridge), every addition has a general
// page to follow, and every general page still renders once its addition is appended.
func TestHermesPagesSitBesideTheGeneralOnes(t *testing.T) {
	general := guide.Pages()
	for _, n := range OwnPages() {
		if slices.Contains(general, n) {
			t.Errorf("pages/%s.md hides the general page %s on the bridge: rename it, or make it pages/%s.after.md", n, n, n)
		}
	}
	for _, n := range Additions() {
		if !slices.Contains(general, n) {
			t.Errorf("pages/%s.after.md follows no general page: there is no internal/guide/pages/%s.md", n, n)
		}
	}
	for _, n := range append(general, OwnPages()...) {
		text, err := Page(n, "http://"+defaultAddr)
		if err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		if strings.Contains(text, "```call") {
			t.Errorf("%s: a call block was left unrendered", n)
		}
	}
	if _, ok := PageSource(preamblePage); ok {
		t.Error("the preamble is part of SKILL.md, not a page to serve")
	}
	for _, n := range OwnPages() { // {DECK} is this bridge's address, the same value as the header line
		src, _ := pageFile(n)
		text, _ := Page(n, "http://127.0.0.1:1/h/KEY")
		if strings.Contains(text, deckToken) {
			t.Errorf("%s: {DECK} was left in the page", n)
		}
		if strings.Contains(src, deckToken) && strings.Count(text, "http://127.0.0.1:1/h/KEY") < 2 {
			t.Errorf("%s: {DECK} did not become the bridge address", n)
		}
	}
	if skill, _ := Generated(); strings.Contains(string(skill), deckToken) {
		t.Error("SKILL.md still holds {DECK}")
	}
	for _, n := range guide.Pages() { // the websocket has no such address
		if text, _ := guide.Page(n, guide.WS); strings.Contains(text, deckToken) {
			t.Errorf("the general page %s holds {DECK}, which only the bridge can fill", n)
		}
	}
}

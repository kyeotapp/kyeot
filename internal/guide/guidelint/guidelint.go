// Package guidelint checks the agent pages the way a compiler checks code: sizes, shape, links, calls, examples run
// through the real validator, numbers against the catalog, and one home per topic. It is imported only by tests
// (internal/guide for the general pages, integrations/hermes/deck-ui for the Hermes ones), so it is not in the binary.
package guidelint

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// Kind is what a file is; the checks differ by kind.
type Kind int

const (
	Start         Kind = iota // the map page
	Page                      // one job
	Preamble                  // an adapter's text in front of the start page
	Addition                  // an adapter's text appended to the page of the same name
	ComponentNote             // appended to a component card
	TemplateNote              // appended to a template card
)

// Doc is one markdown file.
type Doc struct {
	Path   string // from the repo root, for messages
	Name   string // page, component or template name
	Kind   Kind
	Hermes bool // an adapter's file: it may name the adapter's own tools and addresses
	Text   string
}

// Problem is one finding. Msg says what is wrong and what to do.
type Problem struct {
	Path string
	Line int
	Msg  string
}

func (p Problem) String() string { return fmt.Sprintf("%s:%d: %s", p.Path, p.Line, p.Msg) }

// Size limits in bytes.
const (
	MaxPage     = 6000
	MaxStart    = 4500
	MaxPreamble = 1100
	MaxNote     = 2500
)

// General is the files every agent reads, from the binary's own embed.
func General() []Doc {
	var docs []Doc
	for _, n := range guide.Pages() {
		text, _ := guide.Source(n)
		kind := Page
		if n == guide.Start {
			kind = Start
		}
		docs = append(docs, Doc{Path: "internal/guide/pages/" + n + ".md", Name: n, Kind: kind, Text: text})
	}
	for _, n := range guide.ComponentNotes() {
		text, _ := guide.ComponentNote(n)
		docs = append(docs, Doc{Path: "internal/guide/components/" + n + ".md", Name: n, Kind: ComponentNote, Text: text})
	}
	for _, n := range guide.TemplateNotes() {
		text, _ := guide.TemplateNote(n)
		docs = append(docs, Doc{Path: "internal/guide/templates/" + n + ".md", Name: n, Kind: TemplateNote, Text: text})
	}
	return docs
}

// Options are what the files are checked against.
type Options struct {
	Dialects []guide.Dialect // every call must render in each
}

// Check runs every check over docs, which must hold the whole set a reader can reach (links and topics cross files).
func Check(docs []Doc, o Options) []Problem {
	c := &checker{docs: docs, o: o, pages: map[string]bool{}}
	for _, d := range docs {
		if d.Kind == Start || d.Kind == Page {
			c.pages[d.Name] = true
		}
	}
	for _, d := range docs {
		c.size(d)
		c.skeleton(d)
		c.rulesHaveReasons(d)
		c.imperatives(d)
		c.forbidden(d)
		c.links(d)
		c.calls(d)
		c.examples(d)
		c.limits(d)
		c.owners(d)
		c.icons(d)
	}
	c.reachable()
	c.everyActionShown()
	c.notesHaveCards()
	c.mustCarry()
	slices.SortStableFunc(c.out, func(a, b Problem) int {
		if a.Path != b.Path {
			return strings.Compare(a.Path, b.Path)
		}
		return a.Line - b.Line
	})
	return c.out
}

type checker struct {
	docs  []Doc
	o     Options
	pages map[string]bool
	out   []Problem
	shown map[string]bool // actions that appear in a call block
}

func (c *checker) add(d Doc, line int, format string, a ...any) {
	c.out = append(c.out, Problem{d.Path, line, fmt.Sprintf(format, a...)})
}

// line is one line of a file with what surrounds it.
type line struct {
	n      int
	text   string
	fenced bool // inside a fenced block, or a fence itself
	table  bool
	step   bool // inside a numbered step, continuation lines included
}

var stepStart = regexp.MustCompile(`^(\s*)\d+\.\s`)

func scan(text string) []line {
	var out []line
	fenced, stepIndent := false, -1
	for i, t := range strings.Split(text, "\n") {
		l := line{n: i + 1, text: t}
		trimmed := strings.TrimLeft(t, " \t")
		indent := len(t) - len(trimmed)
		if strings.HasPrefix(trimmed, "```") {
			l.fenced = true
			fenced = !fenced
		} else if fenced {
			l.fenced = true
		}
		switch m := stepStart.FindStringSubmatch(t); {
		case l.fenced:
		case m != nil:
			stepIndent = len(m[1])
		case trimmed != "" && indent <= stepIndent:
			stepIndent = -1
		}
		l.step = stepIndent >= 0
		l.table = !l.fenced && strings.HasPrefix(trimmed, "|")
		out = append(out, l)
	}
	return out
}

func (c *checker) size(d Doc) {
	limit, what := MaxPage, "a page"
	switch d.Kind {
	case Start:
		limit, what = MaxStart, "the start page"
	case Preamble:
		limit, what = MaxPreamble, "a preamble"
	case ComponentNote, TemplateNote:
		limit, what = MaxNote, "a note file"
	case Addition:
		return // counted with its page below
	}
	n := len(d.Text)
	if d.Kind == Page {
		for _, a := range c.docs {
			if a.Kind == Addition && a.Name == d.Name {
				n += len(a.Text)
			}
		}
	}
	if n > limit {
		c.add(d, 1, "%d bytes, and %s holds at most %d: move a side topic to its own page or cut %d bytes", n, what, limit, n-limit)
	}
}

// cells splits a table row; \| stays inside a cell.
func cells(row string) []string {
	row = strings.TrimSpace(row)
	row = strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|")
	var out []string
	cur := ""
	for i := 0; i < len(row); i++ {
		switch {
		case row[i] == '\\' && i+1 < len(row) && row[i+1] == '|':
			cur += `\|`
			i++
		case row[i] == '|':
			out = append(out, strings.TrimSpace(cur))
			cur = ""
		default:
			cur += string(row[i])
		}
	}
	return append(out, strings.TrimSpace(cur))
}

func isDivider(row string) bool {
	for _, cell := range cells(row) {
		if strings.Trim(cell, "-: ") != "" {
			return false
		}
	}
	return true
}

func headerIs(row string, want ...string) bool {
	return slices.Equal(cells(row), want)
}

func (c *checker) skeleton(d Doc) {
	if d.Kind != Page {
		return
	}
	lines := scan(d.Text)
	find := func(pred func(line) bool) int {
		for _, l := range lines {
			if !l.fenced && pred(l) {
				return l.n
			}
		}
		return 0
	}
	if len(lines) == 0 || !strings.HasPrefix(lines[0].text, "# ") {
		c.add(d, 1, "a page starts with its title: put `# Title` on the first line")
	}
	when := find(func(l line) bool { return strings.HasPrefix(l.text, "Use this page when:") })
	if when == 0 || strings.TrimSpace(strings.TrimPrefix(lines[when-1].text, "Use this page when:")) == "" {
		c.add(d, max(when, 1), "no `Use this page when: …` line: add it under the title, in one line")
	}
	notFor := find(func(l line) bool { return strings.HasPrefix(l.text, "Not for:") })
	switch {
	case notFor == 0:
		c.add(d, 1, "no `Not for: thing → guide/other` line: add it under `Use this page when:`")
	case !linkPattern.MatchString(lines[notFor-1].text):
		c.add(d, notFor, "`Not for:` names no page: say where each thing goes with → guide/<page>")
	}
	if find(func(l line) bool { return l.text == "## Steps" || l.text == "## Reference" }) == 0 {
		c.add(d, 1, "no `## Steps` or `## Reference` section: add the one that fits")
	}
	rules := find(func(l line) bool { return l.text == "## Rules" })
	next := find(func(l line) bool { return l.text == "## Next" })
	table := func(after int, name string, header ...string) {
		if after == 0 {
			c.add(d, 1, "no `## %s` section with a `| %s |` table: add it", name, strings.Join(header, " | "))
			return
		}
		for _, l := range lines[after:] {
			if strings.HasPrefix(l.text, "## ") {
				break
			}
			if l.table {
				if !headerIs(l.text, header...) {
					c.add(d, l.n, "the table under `## %s` starts `| %s |`", name, strings.Join(header, " | "))
				}
				return
			}
		}
		c.add(d, after, "`## %s` has no table: add `| %s |` rows", name, strings.Join(header, " | "))
	}
	table(rules, "Rules", "Rule", "Why")
	table(next, "Next", "If", "Read")
	if rules != 0 && next != 0 && next < rules {
		c.add(d, next, "`## Next` comes after `## Rules`")
	}
	if next != 0 {
		for _, l := range lines[next:] {
			if !l.fenced && strings.HasPrefix(l.text, "## ") {
				break // a section after Next is allowed; an adapter's addition is appended there too
			}
			if l.table && !isDivider(l.text) && !headerIs(l.text, "If", "Read") && !linkPattern.MatchString(l.text) {
				c.add(d, l.n, "a `## Next` row names no page: end it with → guide/<page>")
			}
		}
	}
}

// rulesHaveReasons: every row of a | Rule | Why | table has both cells.
func (c *checker) rulesHaveReasons(d Doc) {
	in := false
	for _, l := range scan(d.Text) {
		switch {
		case !l.table:
			in = false
		case headerIs(l.text, "Rule", "Why"):
			in = true
		case in && !isDivider(l.text):
			if row := cells(l.text); len(row) != 2 || row[0] == "" || row[1] == "" {
				c.add(d, l.n, "a rule without its reason: fill the `Why` cell in one line (two cells per row; write a | inside a cell as \\|)")
			}
		}
	}
}

var imperative = regexp.MustCompile(`(?i)\b(do not|never|always|must)\b`)

// imperatives: a command outside a table row or a numbered step is a rule without a reason.
func (c *checker) imperatives(d Doc) {
	if d.Kind == Preamble {
		return
	}
	for _, l := range scan(d.Text) {
		if l.fenced || l.table || l.step {
			continue
		}
		if m := imperative.FindString(l.text); m != "" {
			c.add(d, l.n, "%q outside a table row or a numbered step: move the sentence into the Rules table with its reason, or into the step it belongs to", m)
		}
	}
}

// forbiddenWords are things only one adapter has. A general page that names them tells every other agent something false.
var forbiddenWords = []*regexp.Regexp{
	regexp.MustCompile(`\bcurl\b`), regexp.MustCompile(`7701`), regexp.MustCompile(`127\.0\.0\.1`), regexp.MustCompile(`\blocalhost\b`),
	regexp.MustCompile(`\$DECK\b`), regexp.MustCompile(`/tmp\b`), regexp.MustCompile(`\bjq\b`), regexp.MustCompile(`\bcronjob\b`),
	regexp.MustCompile(`~/\.hermes`), regexp.MustCompile(`\bskill_view\b`), regexp.MustCompile(`\{DECK\}`),
}

func (c *checker) forbidden(d Doc) {
	if d.Hermes {
		return
	}
	for i, t := range strings.Split(d.Text, "\n") {
		for _, re := range forbiddenWords {
			if m := re.FindString(t); m != "" {
				c.add(d, i+1, "%q belongs to one adapter: write the action as a ```call block and let the connection render it, or move the sentence to that adapter's pages", m)
			}
		}
	}
}

var linkPattern = regexp.MustCompile(`→\s*guide/((?:component/|template/)?[a-z0-9][a-z0-9-]*)`)

func links(text string) []string {
	var out []string
	for _, m := range linkPattern.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

var (
	components = guide.Components(uicatalog.Raw)
	templates  = func() []string {
		var ids []string
		for _, t := range uicatalog.Templates() {
			ids = append(ids, t.ID)
		}
		return ids
	}()
)

func (c *checker) known(target string) bool {
	if name, ok := strings.CutPrefix(target, "component/"); ok {
		return slices.Contains(components, name)
	}
	if id, ok := strings.CutPrefix(target, "template/"); ok {
		return slices.Contains(templates, id)
	}
	return c.pages[target]
}

func (c *checker) links(d Doc) {
	for _, l := range scan(d.Text) {
		for _, target := range links(l.text) {
			if !c.known(target) {
				c.add(d, l.n, "→ guide/%s leads nowhere: name an existing page, component or template, or write the missing page", target)
			}
		}
	}
}

// reachable: every page is at most two links from the start page.
func (c *checker) reachable() {
	out := map[string][]string{}
	var start *Doc
	for i, d := range c.docs {
		switch d.Kind {
		case Start:
			start = &c.docs[i]
			fallthrough
		case Page, Addition:
			out[d.Name] = append(out[d.Name], links(d.Text)...)
		}
	}
	if start == nil {
		return
	}
	depth := map[string]int{start.Name: 0}
	queue := []string{start.Name}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		for _, to := range out[at] {
			if _, seen := depth[to]; !seen && c.pages[to] {
				depth[to] = depth[at] + 1
				queue = append(queue, to)
			}
		}
	}
	for _, d := range c.docs {
		if d.Kind != Page {
			continue
		}
		if n, ok := depth[d.Name]; !ok {
			c.add(d, 1, "no page links here, so no reader finds it: link it from the start page or from a page the start page links to")
		} else if n > 2 {
			c.add(d, 1, "%d links away from the start page: link it from the start page or from a page the start page links to", n)
		}
	}
}

func (c *checker) calls(d Doc) {
	if c.shown == nil {
		c.shown = map[string]bool{}
	}
	for _, b := range guide.Blocks(d.Text) {
		head, ok := strings.CutPrefix(b.Info, "call")
		if !ok {
			continue
		}
		if d.Kind == ComponentNote || d.Kind == TemplateNote {
			c.add(d, b.Line, "a card holds no call: show the block or the bundle as ```json block / ```json bundle=<name> and leave the call to a page")
			continue
		}
		if b.Open {
			c.add(d, b.Line, "the call block is never closed: end it with a line of ```")
			continue
		}
		call, err := guide.ParseCall(head, b.Body)
		if err != nil {
			c.add(d, b.Line, "%v. The actions and their scalars are the table in internal/guide/actions.go", err)
			continue
		}
		c.shown[call.Action.Name] = true
		for _, dialect := range c.o.Dialects {
			if _, err := dialect.Call(call); err != nil {
				c.add(d, b.Line, "the call does not render: %v", err)
			}
		}
	}
}

func (c *checker) everyActionShown() {
	var general *Doc
	for i, d := range c.docs {
		if d.Kind == Start {
			general = &c.docs[i]
		}
	}
	if general == nil {
		return
	}
	for _, a := range guide.Actions {
		if !c.shown[a.Name] {
			c.out = append(c.out, Problem{general.Path, 0, fmt.Sprintf("no page shows `%s` as a ```call block, so no reader learns it: add the call to the page whose job it is", a.Name)})
		}
	}
}

// example is one tagged JSON example of a file.
type example struct {
	line  int
	raw   json.RawMessage
	name  string // bundle name
	warns bool
	block bool // one block the lint wrapped in a screen
	hit   bool // drew a warning
}

func (c *checker) examples(d Doc) {
	var specs, bundles []*example
	parts := map[string]uicatalog.Part{}
	blocks := guide.Blocks(d.Text)
	for _, b := range blocks { // parts first: a spec on the page may use one
		if head, ok := strings.CutPrefix(b.Info, "call"); ok && strings.HasPrefix(strings.TrimSpace(head), "ui.part.put") && json.Valid([]byte(b.Body)) {
			p, err := uicatalog.ValidatePart([]byte(b.Body))
			if err != nil {
				c.add(d, b.Line, "the server rejects this part: %v", err)
				continue
			}
			parts[p.ID] = p
		}
	}
	for _, b := range blocks {
		body := []byte(b.Body)
		if head, ok := strings.CutPrefix(b.Info, "call"); ok {
			call, err := guide.ParseCall(head, b.Body)
			if err != nil || !json.Valid(body) {
				continue // a <placeholder> payload
			}
			switch call.Action.Name {
			case "ui.put":
				specs = append(specs, &example{line: b.Line, raw: body})
			case "data.put":
				bundles = append(bundles, &example{line: b.Line, raw: body, name: call.Arg("name")})
			case "ui.layout":
				var tabs []string
				if json.Unmarshal(body, &tabs) != nil || len(tabs) == 0 {
					c.add(d, b.Line, "the payload of ui.layout is a JSON array of tab ids, like [\"revenue\", \"todos\"]")
				}
			}
			continue
		}
		tags := strings.Fields(b.Info)
		if len(tags) < 2 || tags[0] != "json" {
			continue
		}
		ex := &example{line: b.Line, raw: body}
		kind := ""
		for _, tag := range tags[1:] {
			name, isBundle := strings.CutPrefix(tag, "bundle=")
			switch {
			case tag == "warns":
				ex.warns = true
			case tag == "spec" || tag == "block":
				kind = tag
			case isBundle && uicatalog.ValidBundleName(name):
				kind, ex.name = "bundle", name
			default:
				c.add(d, b.Line, "unknown example tag %q: use `json spec`, `json block`, `json bundle=<name>`, add `warns` for one meant to draw a warning, or plain `json` for a fragment", tag)
			}
		}
		if !json.Valid(body) {
			c.add(d, b.Line, "a tagged example must be real JSON so the validator can run it: fix it, or tag it plain `json` if it is a fragment")
			continue
		}
		switch kind {
		case "spec":
			specs = append(specs, ex)
		case "block":
			ex.raw = json.RawMessage(`{"version":1,"id":"example","title":"Example","blocks":[` + b.Body + `]}`)
			ex.block = true
			specs = append(specs, ex)
		case "bundle":
			bundles = append(bundles, ex)
		}
	}
	var good []*example
	for _, s := range specs {
		exp, _, err := uicatalog.Expand(s.raw, parts)
		if err != nil {
			c.add(d, s.line, "the server rejects this example: %v. Fix the example (catalog: internal/uicatalog/catalog.json)", err)
			continue
		}
		s.raw = exp
		w := uicatalog.Warnings(exp)
		if !s.block { // a lone block is wrapped in a screen, so what is said about the whole screen does not apply to it
			w = append(w, uicatalog.BlankNotes(exp)...)
		}
		if len(w) > 0 {
			s.hit = true
			if !s.warns {
				c.add(d, s.line, "the server warns about this example: %s. Fix it, or add `warns` to the tag if the warning is the point", strings.Join(w, " / "))
			}
		}
		good = append(good, s)
	}
	for _, b := range bundles {
		var obj map[string]any
		if json.Unmarshal(b.raw, &obj) != nil || obj == nil {
			c.add(d, b.line, "a bundle is one JSON object: wrap the value in { }")
			continue
		}
		for _, s := range good {
			w := uicatalog.DataWarnings([]json.RawMessage{s.raw}, b.name, b.raw)
			if len(w) == 0 {
				continue
			}
			s.hit, b.hit = true, true
			if !s.warns && !b.warns {
				c.add(d, b.line, "the bundle `%s` does not fit the spec at line %d: %s. Fix one of them, or add `warns` to the tag of the one meant to show the mistake", b.name, s.line, w[0].Reason)
			}
		}
		for _, t := range uicatalog.TemplateContracts() { // on a template's card, its bundle must fill the template: a reader who copies it gets the tab
			if d.Kind != TemplateNote || t.ID != d.Name || t.Bundle != b.name {
				continue
			}
			if w := uicatalog.DataWarnings([]json.RawMessage{t.Spec}, b.name, b.raw); len(w) > 0 {
				b.hit = true
				if !b.warns {
					c.add(d, b.line, "the bundle `%s` does not fill the template `%s`: %s. Follow the shape %s", b.name, t.ID, w[0].Reason, t.Shape)
				}
			}
		}
	}
	for _, ex := range append(specs, bundles...) {
		if ex.warns && !ex.hit {
			c.add(d, ex.line, "tagged `warns`, but the server accepts it without a warning: drop the tag, or change the example so it shows the mistake")
		}
	}
}

func (c *checker) notesHaveCards() {
	for _, d := range c.docs {
		switch {
		case d.Kind == ComponentNote && !slices.Contains(components, d.Name):
			c.add(d, 1, "the catalog has no component %q, so this note is never served: rename the file to a component of internal/uicatalog/catalog.json or delete it", d.Name)
		case d.Kind == TemplateNote && !slices.Contains(templates, d.Name):
			c.add(d, 1, "there is no template %q, so this note is never served: rename the file to a template id of internal/uicatalog/templates.json or delete it", d.Name)
		}
	}
}

// limitRule finds one catalog limit written in prose. Rules run in order and each consumes what it matched, so the
// narrower wording goes first.
type limitRule struct {
	re    *regexp.Regexp
	limit string
	per   int // the page writes the limit divided by this (KB)
}

var limitRules = []limitRule{
	{regexp.MustCompile(`(?i)\b(\d[\d,]*) blocks in a (?:bottom )?sheet`), "maxSheetBlocks", 1},
	{regexp.MustCompile(`(?i)\b(\d[\d,]*) blocks\b`), "maxBlocks", 1},
	{regexp.MustCompile("`blocks`: 1[–-](\\d[\\d,]*)"), "maxBlocks", 1},
	{regexp.MustCompile(`(?i)\b(\d[\d,]*) (?:tab )?slots\b`), "maxVisibleTabs", 1},
	{regexp.MustCompile(`(?i)\b(\d[\d,]*) screens per agent`), "maxScreens", 1},
	{regexp.MustCompile(`(?i)\b(\d[\d,]*) bundles per agent`), "maxDataBundles", 1},
	{regexp.MustCompile(`(?i)\bspecs?\b[^.|]*?\b(\d[\d,]*) ?KB`), "maxSpecBytes", 1024},
	{regexp.MustCompile(`(?i)\bblocks and (\d[\d,]*) ?KB`), "maxSpecBytes", 1024},
	{regexp.MustCompile(`(?i)\b(?:bundles?|JSON object|value)\b[^.|]*?\b(\d[\d,]*) ?KB`), "maxDataBytes", 1024},
	{regexp.MustCompile(`(?i)\btext up to (\d[\d,]*) characters`), "maxTextLength", 1},
	{regexp.MustCompile(`(?i)\b(\d[\d,]*) items in a list`), "maxItems", 1},
	{regexp.MustCompile(`(?i)\bnumbers up to (\d[\d,]*)`), "maxNumber", 1},
	{regexp.MustCompile("(?i)\\b(\\d[\\d,]*) `?entries`? per"), "maxEntries", 1},
}

var anyKB = regexp.MustCompile(`\b(\d[\d,]*) ?KB\b`)

// Limits reads the catalog's limits.
func Limits() map[string]int {
	var c struct {
		Limits map[string]int `json:"limits"`
	}
	json.Unmarshal(uicatalog.Raw, &c)
	return c.Limits
}

func (c *checker) limits(d Doc) {
	want := Limits()
	for _, l := range scan(d.Text) {
		if l.fenced {
			continue
		}
		text := l.text
		for _, r := range limitRules {
			for {
				m := r.re.FindStringSubmatchIndex(text)
				if m == nil {
					break
				}
				got, _ := strconv.Atoi(strings.ReplaceAll(text[m[2]:m[3]], ",", ""))
				if got*r.per != want[r.limit] {
					c.add(d, l.n, "%q, but the catalog's limits.%s is %d: write %d (internal/uicatalog/catalog.json is the source)", text[m[0]:m[1]], r.limit, want[r.limit], want[r.limit]/r.per)
				}
				text = text[:m[2]] + strings.Repeat("#", m[3]-m[2]) + text[m[3]:]
			}
		}
		for _, m := range anyKB.FindAllStringSubmatch(text, -1) { // a size no rule placed must still be one of the two real ones
			got, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
			if got*1024 != want["maxSpecBytes"] && got*1024 != want["maxDataBytes"] {
				c.add(d, l.n, "%q is neither the spec limit (%dKB) nor the bundle limit (%dKB) of the catalog: write the real one", m[0], want["maxSpecBytes"]/1024, want["maxDataBytes"]/1024)
			}
		}
	}
}

// Topic is one row of the "One topic, one home" table of the page format: the rule lives on Owner, and any other
// file may touch it only on a line that links to Owner.
type Topic struct {
	Owner  string
	Hermes bool // the owner is an adapter page
	Re     *regexp.Regexp
}

// Topics is that table as data. The patterns are the wordings a rule about the topic uses, not every mention of the word.
var Topics = []Topic{
	{Owner: "refresh", Re: regexp.MustCompile("(?i)\\b(?:add|adds|needs?|without|give it|put) (?:a|one|no) `?refresh`?\\b|`refresh` property")},
	{Owner: "actions", Re: regexp.MustCompile("(?i)`quiet`|`chat`|what a (?:button )?tap does")},
	{Owner: "data", Re: regexp.MustCompile("(?i)replaced whole|replaces? the whole bundle|\\bdeck\\.(?:costs|approvals|tasks|routines)\\b")},
	{Owner: "links", Re: regexp.MustCompile(`(?i)\boutside (?:url|address|site|link)s?\b|\bbottom sheet\b`)},
	{Owner: "notes", Re: regexp.MustCompile("(?i)\\bnote\\.add\\b|`\"?notes\"?(?:: true)?`")},
	{Owner: "place", Re: regexp.MustCompile("(?i)\\boff-tab\\b|`place`|\\bplace=(?:tab|off|hidden)\\b|\\btab bar\\b|\\bpin(?:ned|s)?\\b")},
	{Owner: "remove", Re: regexp.MustCompile("(?i)\\blocked screens?\\b|`\"?locked\"?`|\\bui\\.remove\\b")},
	{Owner: "empty", Re: regexp.MustCompile(`(?i)\bhideWhenEmpty\b|\bemptyText\b|\bhide (?:it )?when empty\b`)},
	{Owner: "charts", Re: regexp.MustCompile("(?i)\\bperiod buttons?\\b|`ranges?`|`periods?`")},
	{Owner: "replies", Re: regexp.MustCompile(`(?i)\bthree rejections\b|\bthird rejection\b|\brejected three times\b`)},
	{Owner: "no-fit", Re: regexp.MustCompile(`(?i)\bno component fits\b|\bmissing component\b|\bfeature request\b`)},
	{Owner: "templates", Re: regexp.MustCompile(`\bui\.template\b`)},
	{Owner: "parts", Re: regexp.MustCompile(`(?i)\bcomposite parts?\b|\bui\.part\.put\b`)},
	{Owner: "schedule", Re: regexp.MustCompile(`(?i)\bdaily refresh\b|\bonce a day\b|\bevery (?:day|morning)\b`)},
	{Owner: "routines", Hermes: true, Re: regexp.MustCompile(`(?i)\bcron jobs?\b`)},
	{Owner: "routine-script", Hermes: true, Re: regexp.MustCompile("(?i)\\bscript routines?\\b|`monitor`")},
}

// owners: a topic's rule outside its owner page needs the link to the owner on the same line. Examples in fenced
// blocks are not rules. The start page is the map: every line of it may name a topic.
func (c *checker) owners(d Doc) {
	if d.Kind == Start || d.Kind == Preamble {
		return
	}
	for _, l := range scan(d.Text) {
		if l.fenced || strings.HasPrefix(l.text, "# ") || strings.HasPrefix(l.text, "Use this page when:") {
			continue // an example, or the line that says what the page is for
		}
		linked := links(l.text)
		for _, t := range Topics {
			if d.Name == t.Owner || slices.Contains(linked, t.Owner) {
				continue
			}
			m := t.Re.FindString(l.text)
			if m == "" {
				continue
			}
			if t.Hermes && !d.Hermes {
				c.add(d, l.n, "%q is a topic of the Hermes page %s, and this page is read by every agent: move the sentence to integrations/hermes/deck-ui/pages/", m, t.Owner)
			} else {
				c.add(d, l.n, "%q is a topic whose home is the page %s: move the rule there, or put → guide/%s on this line", m, t.Owner, t.Owner)
			}
		}
	}
}

// MustCarry are sentences a file has to keep word for word: each is a rule a past failure paid for, and a rewrite
// that drops one passes every other check.
var MustCarry = map[string][]string{
	"internal/guide/templates/tracker.md": {
		"Never ask the user for a key or token.",
		"Never offer a number that needs the app's own users to consent before it can be counted",
	},
	"internal/guide/templates/computer.md": {
		"Do not `data.put` under the names `netwatch`, `disk`, or `system`.",
		"Do not create monitoring scripts or routines for them.",
	},
	"internal/guide/templates/reading.md":      {"Put no save or unsave button in a row's `sheet`."},
	"internal/guide/components/connections.md": {"Tell the user once when the `url` is a login URL that sends its result back to this computer."},
	"internal/guide/components/calendar.md":    {"Never copy placeholder text from the existing bundle"},
	"internal/guide/components/bars.md":        {"Never clip them to 0 and never flip the sign."},
	"internal/guide/components/stackbars.md":   {"Never clip them to 0 and never flip the sign."},
	"internal/guide/components/groupbars.md":   {"Never clip them to 0 and never flip the sign."},
}

// mustCarry runs when the set holds the general files (it has a start page that is not an adapter's).
func (c *checker) mustCarry() {
	byPath := map[string]Doc{}
	general := false
	for _, d := range c.docs {
		byPath[d.Path] = d
		general = general || (d.Kind == Start && !d.Hermes && strings.HasPrefix(d.Path, "internal/guide/"))
	}
	if !general {
		return
	}
	for path, wants := range MustCarry {
		d, ok := byPath[path]
		if !ok {
			c.out = append(c.out, Problem{path, 0, "the file is missing, and it must carry: " + strings.Join(wants, " / ")})
			continue
		}
		for _, want := range wants {
			if !strings.Contains(d.Text, want) {
				c.add(d, 1, "the sentence %q is gone: put it back word for word (guidelint.MustCarry lists the sentences a file keeps)", want)
			}
		}
	}
}

var iconName = regexp.MustCompile("`([a-z0-9.]+)`")

// icons: the names listed under ## Reference of the icons page are exactly the catalog's icons.
func (c *checker) icons(d Doc) {
	if d.Kind != Page || d.Name != "icons" || d.Hermes {
		return
	}
	var cat struct {
		Icons []string `json:"icons"`
	}
	json.Unmarshal(uicatalog.Raw, &cat)
	listed := map[string]int{}
	in := false
	for _, l := range scan(d.Text) {
		if strings.HasPrefix(l.text, "## ") {
			in = l.text == "## Reference"
		}
		if !in || !l.table {
			continue
		}
		for _, m := range iconName.FindAllStringSubmatch(l.text, -1) {
			if !slices.Contains(cat.Icons, m[1]) {
				c.add(d, l.n, "`%s` is not an icon of the catalog, and the server replaces a name it does not know: remove it or fix the spelling (internal/uicatalog/catalog.json, icons)", m[1])
			}
			listed[m[1]] = l.n
		}
	}
	for _, name := range cat.Icons {
		if listed[name] == 0 {
			c.add(d, 1, "the catalog's icon `%s` is not in the table under `## Reference`: add it to the row it fits", name)
		}
	}
}

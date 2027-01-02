package server_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
)

type homeCard struct {
	Block string `json:"block,omitempty"`
	Size  string `json:"size,omitempty"`
}
type homeEntry struct {
	Screen  string     `json:"screen,omitempty"`
	Section string     `json:"section,omitempty"`
	Cards   []homeCard `json:"cards,omitempty"`
	Size    string     `json:"size,omitempty"`
}
type homeLayout struct {
	Entries []homeEntry `json:"entries"`
	Removed []string    `json:"removed"`
}

// The home a person arranges is kept per agent: null until then, an emptied home stays empty, null goes back.
func TestHomeLayout(t *testing.T) {
	r := newHomeRig(t)
	if got := r.home(); got != nil {
		t.Fatalf("never arranged = %v, want null", got)
	}
	lead := []homeCard{{}}
	a := homeEntry{Screen: r.a, Cards: []homeCard{{"", "wide"}, {"stat:Today", "half"}}}
	rooms, latest := homeEntry{Section: "rooms"}, homeEntry{Section: "latest"}
	want := homeLayout{[]homeEntry{rooms, a, latest}, []string{r.b}}
	r.put(want, http.StatusNoContent)
	if got := r.home(); got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("kept %+v, want %+v", got, want)
	}

	// refused, and what was there stays
	entries := func(e ...homeEntry) homeLayout { return homeLayout{e, nil} }
	many := make([]homeCard, 62)
	for i := range many {
		many[i] = homeCard{Block: strings.Repeat("x", i+1)}
	}
	for name, bad := range map[string]any{
		"neither screen nor section": entries(homeEntry{Cards: lead}),
		"both screen and section":    entries(homeEntry{Screen: r.a, Section: "rooms", Cards: lead}),
		"unknown section":            entries(homeEntry{Section: "news"}),
		"section with cards":         entries(homeEntry{Section: "rooms", Cards: lead}),
		"section twice":              entries(rooms, rooms),
		"screen without cards":       entries(homeEntry{Screen: r.a}),
		"screen twice":               entries(a, a),
		"unknown size":               entries(homeEntry{Screen: r.a, Cards: []homeCard{{"", "huge"}}}),
		"unknown section size":       entries(homeEntry{Section: "rooms", Size: "huge"}),
		"size beside the cards":      entries(homeEntry{Screen: r.a, Cards: lead, Size: "half"}),
		"same card twice":            entries(homeEntry{Screen: r.a, Cards: []homeCard{{"", "half"}, {"", "wide"}}}),
		"too many cards":             entries(homeEntry{Screen: r.a, Cards: many}),
		"long block":                 entries(homeEntry{Screen: r.a, Cards: []homeCard{{Block: strings.Repeat("x", 401)}}}),
		"too many entries":           entries(make([]homeEntry, 61)...),
		"placed and removed":         homeLayout{[]homeEntry{a}, []string{r.a}},
		"no entries":                 map[string]any{},
		"not a layout":               "x",
	} {
		t.Run(name, func(t *testing.T) { r.put(bad, http.StatusBadRequest) })
	}
	if s := r.h.API("PUT", "/api/agents/"+r.id+"/ui/home", map[string]any{}, nil); s != http.StatusBadRequest {
		t.Fatalf("no home key = %d", s)
	}
	if got := r.home(); got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("a refused put changed the home: %+v", got)
	}

	// a deleted screen leaves both lists; a device that still lists it is not refused
	b := homeEntry{Screen: r.b, Cards: lead}
	if s := r.h.API("DELETE", "/api/agents/"+r.id+"/ui/screens/"+r.b, nil, nil); s >= 300 {
		t.Fatalf("delete screen = %d", s)
	}
	if got := r.home(); len(got.Entries) != 3 || len(got.Removed) != 0 {
		t.Fatalf("after delete %+v", got)
	}
	r.put(entries(b, a), http.StatusNoContent)
	if got := r.home(); len(got.Entries) != 1 || got.Entries[0].Screen != r.a {
		t.Fatalf("stale screen kept %+v", got)
	}

	r.put(homeLayout{}, http.StatusBadRequest) // a null list is not an emptied home
	r.put(homeLayout{[]homeEntry{}, []string{r.a}}, http.StatusNoContent)
	if got := r.home(); got == nil || len(got.Entries) != 0 || len(got.Removed) != 1 {
		t.Fatalf("emptied = %+v, want an empty home", got)
	}
	r.put(nil, http.StatusNoContent)
	if got := r.home(); got != nil {
		t.Fatalf("back to the app's order = %+v, want null", got)
	}
}

// A section keeps the size picked for it, like a card does. One without a size stays without.
func TestHomeSectionSize(t *testing.T) {
	r := newHomeRig(t)
	for _, sizes := range [][2]string{{"half", "wide"}, {"wide", ""}, {"", ""}} {
		want := homeLayout{[]homeEntry{{Section: "rooms", Size: sizes[0]}, {Section: "latest", Size: sizes[1]}}, []string{}}
		r.put(want, http.StatusNoContent)
		if got := r.home(); got == nil || !reflect.DeepEqual(*got, want) {
			t.Fatalf("kept %+v, want %+v", got, want)
		}
	}
}

// A screen made again under a deleted one's id is new to the home: no old cards, and not kept off it.
// Editing a screen that is there keeps what the person arranged.
func TestHomeForgetsADeletedScreen(t *testing.T) {
	makes := map[string]func(r homeRig, id string) int{
		"put": func(r homeRig, id string) int { return r.putScreen(id, "Balance") },
		"revert": func(r homeRig, id string) int {
			return r.h.API("POST", "/api/agents/"+r.id+"/ui/screens/"+id+"/revert", map[string]any{"version": 1}, nil)
		},
	}
	for name, save := range makes {
		t.Run(name, func(t *testing.T) {
			r := newHomeRig(t)
			rooms := homeEntry{Section: "rooms"}
			arranged := homeLayout{[]homeEntry{{Screen: r.a, Cards: []homeCard{{"stat:Today", "half"}}}, rooms}, []string{r.b}}
			r.put(arranged, http.StatusNoContent)
			again := func(id string) {
				t.Helper()
				if s := save(r, id); s >= 300 {
					t.Fatalf("make %s = %d", id, s)
				}
			}
			again(r.a)
			again(r.b)
			if got := r.home(); got == nil || !reflect.DeepEqual(*got, arranged) {
				t.Fatalf("after an edit %+v, want %+v", got, arranged)
			}
			remade := func(id string, want homeLayout) {
				t.Helper()
				if s := r.h.API("DELETE", "/api/agents/"+r.id+"/ui/screens/"+id, nil, nil); s >= 300 {
					t.Fatalf("delete %s = %d", id, s)
				}
				again(id)
				if got := r.home(); got == nil || !reflect.DeepEqual(*got, want) {
					t.Errorf("%s made again: %+v, want %+v", id, got, want)
				}
			}
			remade(r.a, homeLayout{[]homeEntry{rooms}, []string{r.b}}) // its cards named blocks of the old one
			remade(r.b, homeLayout{[]homeEntry{rooms}, []string{}})    // it was kept off the home
		})
	}
}

type homeRig struct {
	t        *testing.T
	h        *decktest.Harness
	id, a, b string
}

func newHomeRig(t *testing.T) homeRig {
	h := decktest.New(t)
	reg := h.CreateAgent("arranger")
	r := homeRig{t, h, reg.Agent.ID, "money", "sleep"}
	for _, id := range []string{r.a, r.b} {
		if s := r.putScreen(id, "Today"); s >= 300 {
			t.Fatalf("put %s = %d", id, s)
		}
	}
	return r
}

func (r homeRig) putScreen(id, label string) int {
	spec := map[string]any{"version": 1, "id": id, "title": id, "icon": "star", "blocks": []any{map[string]any{"type": "stat", "label": label, "value": 1}}}
	return r.h.API("POST", "/api/agents/"+r.id+"/ui/screens?place=off", spec, nil)
}

func (r homeRig) home() *homeLayout {
	r.t.Helper()
	var u struct {
		Home *homeLayout
	}
	if s := r.h.API("GET", "/api/agents/"+r.id+"/ui", nil, &u); s != http.StatusOK {
		r.t.Fatalf("ui = %d", s)
	}
	return u.Home
}

func (r homeRig) put(home any, want int) {
	r.t.Helper()
	if s := r.h.API("PUT", "/api/agents/"+r.id+"/ui/home", map[string]any{"home": home}, nil); s != want {
		r.t.Fatalf("put home = %d, want %d", s, want)
	}
}

package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/guide"
)

func getText(t *testing.T, url string) (int, string, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Content-Type"), string(b)
}

// Any agent reads the pages without a token, as it reads the catalog, and gets calls written as websocket messages.
func TestGuideIsPublicAndWrittenForTheWebsocket(t *testing.T) {
	h := decktest.New(t)
	status, typ, start := getText(t, h.URL+"/guide")
	if status != http.StatusOK || !strings.HasPrefix(typ, "text/markdown") {
		t.Fatalf("GET /guide: %d %s", status, typ)
	}
	if want, _ := guide.Index(guide.WS); start != want || !strings.Contains(start, "→ guide/") {
		t.Fatalf("GET /guide is the start page:\n%s", start)
	}
	if _, _, same := getText(t, h.URL+"/guide/start"); same != start {
		t.Fatal("GET /guide/start differs from GET /guide")
	}
	for _, name := range guide.Pages() {
		status, _, page := getText(t, h.URL+"/guide/"+name)
		if status != http.StatusOK {
			t.Errorf("%s: %d", name, status)
			continue
		}
		if strings.Contains(page, "```call") {
			t.Errorf("%s: a call block was served unrendered", name)
		}
		for _, hermes := range []string{"curl", "7701", "127.0.0.1", h.URL} {
			if strings.Contains(page, hermes) {
				t.Errorf("%s: a page for every agent says %q", name, hermes)
			}
		}
	}
	if _, _, notes := getText(t, h.URL+"/guide/notes"); !strings.Contains(notes, `"type": "note.add"`) {
		t.Errorf("the notes page shows no note.add message:\n%s", notes)
	}
	status, _, card := getText(t, h.URL+"/guide/component/stat")
	if status != http.StatusOK || !strings.Contains(card, "| `value` | number | yes |") {
		t.Errorf("component card: %d\n%s", status, card)
	}
	status, _, card = getText(t, h.URL+"/guide/template/revenue")
	if status != http.StatusOK || !strings.Contains(card, "`revenue`") {
		t.Errorf("template card: %d\n%s", status, card)
	}
}

// Names are checked before any lookup: nothing but a known page, component or template is ever answered.
func TestGuideRefusesOtherNames(t *testing.T) {
	h := decktest.New(t)
	for _, path := range []string{
		"/guide/nope", "/guide/Start", "/guide/start.md", "/guide/preamble", "/guide/routines", "/guide/..%2fcomponents%2fstat", "/guide/%2e%2e",
		"/guide/component/nope", "/guide/component/STAT", "/guide/component/stat.md", "/guide/component/..%2f..%2fpages%2fstart",
		"/guide/template/nope", "/guide/template/revenue%00", "/guide/start/extra", "/guide/component/stat/extra",
	} {
		if status, _, body := getText(t, h.URL+path); status != http.StatusNotFound {
			t.Errorf("%s: %d, want 404\n%.200s", path, status, body)
		}
	}
	res, err := http.Post(h.URL+"/guide/start", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST /guide/start: %d, want 405", res.StatusCode)
	}
}

// A proxy in front of the server must not keep a page: an agent would work by old rules.
func TestGuideIsNeverCached(t *testing.T) {
	h := decktest.New(t)
	for _, path := range []string{"/guide", "/guide/notes", "/guide/component/stat", "/guide/template/revenue"} {
		res, err := http.Get(h.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if got := res.Header.Get("Cache-Control"); res.StatusCode != http.StatusOK || got != "no-store" {
			t.Errorf("%s: %d, Cache-Control %q, want no-store", path, res.StatusCode, got)
		}
	}
}

// The two answers that hand an agent its token also say where its instructions are: "guide" is a path on the same
// server, never a host, and that path serves the start page.
func TestRegistrationAnswersNameTheGuide(t *testing.T) {
	h := decktest.New(t)
	var created struct {
		Agent struct{ ID string }
		Token string
		Guide string
	}
	if s := h.API("POST", "/api/agents", map[string]string{"name": "New"}, &created); s != http.StatusCreated || created.Token == "" {
		t.Fatalf("create: %d", s)
	}
	var issued struct{ Code string }
	h.API("POST", "/api/agents/"+created.Agent.ID+"/pair", nil, &issued)
	res, err := http.Post(h.URL+"/pair/agent", "application/json", strings.NewReader(`{"code":"`+issued.Code+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var paired struct{ Token, Guide string }
	if json.NewDecoder(res.Body).Decode(&paired); res.StatusCode != http.StatusOK || paired.Token == "" {
		t.Fatalf("pair: %d", res.StatusCode)
	}
	for name, got := range map[string]string{"POST /api/agents": created.Guide, "POST /pair/agent": paired.Guide} {
		if got != "/guide" {
			t.Errorf("%s: guide %q, want the path /guide", name, got)
			continue
		}
		if status, _, text := getText(t, h.URL+got); status != http.StatusOK || !strings.Contains(text, "→ guide/") {
			t.Errorf("%s: its guide path does not serve the start page: %d", name, status)
		}
	}
}

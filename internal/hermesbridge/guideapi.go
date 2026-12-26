package hermesbridge

import (
	"cmp"
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"regexp"

	deckui "github.com/kyeotapp/kyeot/integrations/hermes/deck-ui"
	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// The agent pages on the local address. Page text comes only from this binary: the general pages of internal/guide plus
// the Hermes pages of deckui, with every call written as a curl command for this bridge's own address. Nothing the deck
// sends is served as a page. A component card takes its words (names, description, note) from this binary's catalog and
// only the property table from the deck's, so the table lists what the validating server accepts: property names, kinds,
// enum values and field names that have the shape of identifiers, and numbers. Anything else in the deck's catalog is dropped.

// uiBase is this bridge's own local address as its agent must call it, with its profile key when it has one.
func (b *Bridge) uiBase() string {
	b.mu.Lock()
	addr := cmp.Or(b.uiAddr, b.cfg.UIAddr)
	b.mu.Unlock()
	if b.cfg.UIRouter != nil {
		addr = b.cfg.UIRouter.Addr()
	}
	base := "http://" + addr
	if b.cfg.UIKey != "" {
		base += "/h/" + b.cfg.UIKey
	}
	return base
}

var guideValue = regexp.MustCompile(`^(component/|template/)?[a-z0-9][a-z0-9-]{0,39}$`)

// guideName passes on the deck's guide value only when it has the shape of a page or card name; it becomes part of an address the agent calls.
func guideName(v string) string {
	if !guideValue.MatchString(v) {
		return ""
	}
	return v
}

// fileTag is a fresh short tag for the body file names of one served page, so a file left by an earlier conversation
// never has the name a page shows now.
func fileTag() string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	var buf [4]byte
	rand.Read(buf[:])
	for i, c := range buf {
		buf[i] = letters[int(c)%len(letters)]
	}
	return string(buf[:])
}

func (b *Bridge) guideRoutes(m *http.ServeMux) {
	send := func(w http.ResponseWriter, text string, err error) {
		w.Header().Set("Cache-Control", "no-store")
		switch {
		case errors.Is(err, guide.ErrNotFound):
			writeUI(w, http.StatusNotFound, uiResult{Reason: "no such guide page; GET /guide is the start page"})
		case err != nil:
			log.Printf("guide: %v", err)
			writeUI(w, http.StatusInternalServerError, uiResult{Reason: "the guide page could not be written"})
		default:
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Write([]byte(text))
		}
	}
	m.HandleFunc("GET /guide", func(w http.ResponseWriter, r *http.Request) {
		text, err := deckui.PageTagged(guide.Start, b.uiBase(), fileTag())
		send(w, text, err)
	})
	m.HandleFunc("GET /guide/{page}", func(w http.ResponseWriter, r *http.Request) {
		text, err := deckui.PageTagged(r.PathValue("page"), b.uiBase(), fileTag()) // the name is checked before the lookup
		send(w, text, err)
	})
	m.HandleFunc("GET /guide/component/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if !guide.ValidName(name) {
			send(w, "", guide.ErrNotFound)
			return
		}
		var deck []byte // nil when the deck's cannot be read: the card is then this binary's own
		if raw, status, err := b.deckCatalog(r.Context()); err == nil && status == http.StatusOK && len(guide.Components(raw)) > 0 {
			deck = raw
		}
		text, err := guide.ComponentCardFrom(uicatalog.Raw, deck, name, deckui.Bridge(b.uiBase()))
		send(w, text, err)
	})
	m.HandleFunc("GET /guide/template/{id}", func(w http.ResponseWriter, r *http.Request) {
		text, err := guide.TemplateCard(r.PathValue("id"), deckui.Bridge(b.uiBase()))
		send(w, text, err)
	})
}

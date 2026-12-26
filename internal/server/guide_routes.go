package server

import (
	"errors"
	"log"
	"net/http"

	"github.com/kyeotapp/kyeot/internal/guide"
)

// guideRoutes serves the agent pages as text, with calls written as websocket messages. No authentication, like
// GET /ui/catalog: pages are fixed text from the binary and carry nothing of this server (no address, name or data).
func (s *Server) guideRoutes(m *http.ServeMux) {
	send := func(w http.ResponseWriter, text string, err error) {
		switch {
		case errors.Is(err, guide.ErrNotFound):
			http.Error(w, "no such guide page; GET /guide lists the pages", http.StatusNotFound)
		case err != nil:
			log.Printf("guide: %v", err)
			http.Error(w, "guide page could not be written", http.StatusInternalServerError)
		default:
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store") // a proxy must not hand an agent yesterday's rules
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Write([]byte(text))
		}
	}
	m.HandleFunc("GET /guide", func(w http.ResponseWriter, r *http.Request) {
		text, err := guide.Index(guide.WS)
		send(w, text, err)
	})
	m.HandleFunc("GET /guide/{page}", func(w http.ResponseWriter, r *http.Request) {
		text, err := guide.Page(r.PathValue("page"), guide.WS) // the name is checked before the lookup
		send(w, text, err)
	})
	m.HandleFunc("GET /guide/component/{name}", func(w http.ResponseWriter, r *http.Request) {
		text, err := guide.ComponentCard(servedCatalog, r.PathValue("name"), guide.WS)
		send(w, text, err)
	})
	m.HandleFunc("GET /guide/template/{id}", func(w http.ResponseWriter, r *http.Request) {
		text, err := guide.TemplateCard(r.PathValue("id"), guide.WS)
		send(w, text, err)
	})
}

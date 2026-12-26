package server

import (
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/kyeotapp/kyeot/internal/push"
	"github.com/kyeotapp/kyeot/internal/store"
)

var releaseVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// versionRoutes reports the server version, protocol, feature labels, accepted motion-character names, and the agent cap. Read by the install script and the app. No auth.
func (s *Server) versionRoutes() {
	s.mux.HandleFunc("GET /version", func(w http.ResponseWriter, r *http.Request) {
		if !releaseVersion.MatchString(s.opts.Version) {
			http.Error(w, "개발판 서버라 버전이 없다", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		body := map[string]any{"version": s.opts.Version, "protocol": Protocol, "minClientProtocol": MinClientProtocol, "features": s.features(), "avatarPresets": store.MotionPresets, "maxAgents": maxAgents, "closed": s.closed.Load(), "serverId": s.store.ServerID()}
		if relay, ok := s.opts.Push.(*push.Relay); ok {
			body["pushRelay"] = relay.Address()
		}
		if v := s.latestVersion(); v != "" {
			body["latest"] = v                                         // newest public release, from the daily update check
			if n := s.notes.Load(); n != nil && (*n)[0].Release == v { // two checks at once may leave notes of the version before
				newest := (*n)[0]
				if len(newest.Notes) > 0 {
					body["latestNotes"] = newest.Notes
				}
				if len(newest.ByLang) > 0 {
					body["latestNotesByLang"] = newest.ByLang // {"en": [...], "ko": [...]}, only languages the release wrote
				}
				if versionLess(s.opts.Version, v) {
					body["newReleases"] = *n // newest first; a release without notes is still listed. Missing means the notes could not be read
				}
			}
		}
		json.NewEncoder(w).Encode(body)
	})
}

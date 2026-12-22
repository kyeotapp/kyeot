package server

import (
	"net/http"
	"slices"

	"github.com/kyeotapp/kyeot/internal/store"
)

// muteKind maps a push kind to what a person can turn off. "" for kinds that cannot be turned off per agent (join, report, ones added later).
func muteKind(kind string) string {
	switch kind {
	case "task.done", "task.failed":
		return store.MuteAnswer
	case "approval":
		return store.MuteApproval
	case "routine", "routine.failed":
		return store.MuteRoutine
	}
	return ""
}

// Per-agent push choices, stored per person and applied to all their phones.
func (s *Server) pushMuteRoutes() {
	s.mux.HandleFunc("GET /api/push/mutes", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		m, err := s.store.PushMutes(owner)
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"agents": m})
		}
		return err
	}))

	s.mux.HandleFunc("PUT /api/push/mutes/{agentId}", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Off   *bool     `json:"off"`
			Kinds *[]string `json:"kinds"`
		}
		if err := decodeList(r, &b); err != nil || b.Off == nil || b.Kinds == nil {
			return reject(http.StatusBadRequest, "off and kinds are required")
		}
		for _, k := range *b.Kinds {
			if !slices.Contains(store.MuteKinds, k) {
				return reject(http.StatusBadRequest, "kinds must be answer, approval or routine")
			}
		}
		id := r.PathValue("agentId")
		if !s.store.CanMuteAgent(owner, id) {
			return reject(http.StatusNotFound, "agent not found")
		}
		if err := s.store.SetPushMute(owner, id, store.PushMute{Off: *b.Off, Kinds: *b.Kinds}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}

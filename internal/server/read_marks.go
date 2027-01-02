package server

import (
	"log"
	"net/http"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

const readMarksMax = 1000

// Read marks: how far a person has seen each room and conversation, the same on all their devices. Nobody else is told, the room owner included.
func (s *Server) readMarkRoutes() {
	s.mux.HandleFunc("GET /api/read-marks", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		m, err := s.store.ReadMarks(owner)
		if err == nil {
			writeJSON(w, http.StatusOK, m)
		}
		return err
	}))

	s.mux.HandleFunc("POST /api/read-marks", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Items []protocol.ReadMark `json:"items"`
		}
		if err := decodeList(r, &b); err != nil || len(b.Items) == 0 || len(b.Items) > readMarksMax {
			return reject(http.StatusBadRequest, "items must hold 1 to 1000 marks")
		}
		for _, i := range b.Items {
			if !store.ReadKindOK(i.Kind) || i.ID == "" || i.At < 1 {
				return reject(http.StatusBadRequest, "kind (room or task), id and at are required")
			}
		}
		err := s.hub.locked(func() error {
			moved, err := s.store.MarkRead(owner, b.Items)
			if err == nil && len(moved) > 0 {
				s.hub.toClients(owner, protocol.ClientMessage{Type: "read.marks", Items: moved})
			}
			return err
		})
		if err == nil {
			w.WriteHeader(http.StatusNoContent) // the same whether an id was skipped or not
		}
		return err
	}))
}

// purgeReadMarks drops conversation marks older than store.ReadMarkKeep. Failures are only logged.
func (s *Server) purgeReadMarks(now time.Time) {
	if err := s.store.PurgeReadMarks(now.Add(-store.ReadMarkKeep).UnixMilli()); err != nil {
		log.Printf("read marks purge failed (server keeps running): %v", err)
	}
}

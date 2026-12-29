package server

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

const (
	inboxPage    = 30
	inboxPageMax = 100
	inboxReadMax = 1000
)

// The inbox: finished answers per person, so every phone shows the same ones as read. Approvals and joins are not in it.
func (s *Server) inboxRoutes() {
	s.mux.HandleFunc("GET /api/inbox", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		limit := inboxPage
		if v := r.URL.Query().Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return reject(http.StatusBadRequest, "limit must be a positive number")
			}
			limit = min(n, inboxPageMax)
		}
		var before store.InboxSeen
		if v := r.URL.Query().Get("before"); v != "" {
			at, id, ok := strings.Cut(v, ":")
			n, err := strconv.ParseInt(at, 10, 64)
			if !ok || err != nil || n < 1 || id == "" {
				return reject(http.StatusBadRequest, "before must be a next value")
			}
			before = store.InboxSeen{ID: id, At: n}
		}
		box, err := s.store.Inbox(owner, before, limit)
		if err != nil {
			return err
		}
		if box.More {
			last := box.Read[len(box.Read)-1]
			box.Next = strconv.FormatInt(last.At, 10) + ":" + last.ID
		}
		writeJSON(w, http.StatusOK, box)
		return nil
	}))

	s.mux.HandleFunc("POST /api/inbox/read", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Items []store.InboxSeen `json:"items"`
		}
		if err := decodeList(r, &b); err != nil || len(b.Items) == 0 || len(b.Items) > inboxReadMax {
			return reject(http.StatusBadRequest, "items must hold 1 to 1000 conversations")
		}
		for _, i := range b.Items {
			if i.ID == "" || i.At < 1 {
				return reject(http.StatusBadRequest, "id and at are required")
			}
		}
		return s.inboxWrite(w, owner, func() (bool, error) { return s.store.ReadInbox(owner, b.Items) })
	}))

	s.mux.HandleFunc("DELETE /api/inbox/{id}", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		at, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
		if err != nil || at < 1 {
			return reject(http.StatusBadRequest, "at is required")
		}
		return s.inboxWrite(w, owner, func() (bool, error) { return s.store.RemoveInbox(owner, r.PathValue("id"), at) })
	}))
}

// inboxWrite answers 204 and tells that person's screens only if something changed.
func (s *Server) inboxWrite(w http.ResponseWriter, owner string, write func() (bool, error)) error {
	err := s.hub.locked(func() error {
		changed, err := write()
		if err == nil && changed {
			s.hub.inboxChanged(owner)
		}
		return err
	})
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}

// inboxChanged tells every screen of that person to read the inbox again. Caller holds h.mu.
func (h *hub) inboxChanged(ownerID string) {
	h.toClients(ownerID, protocol.ClientMessage{Type: "inbox"})
}

// purgeInbox drops answers read longer than store.InboxKeep ago. Failures are only logged.
func (s *Server) purgeInbox(now time.Time) {
	if err := s.store.PurgeInbox(now.Add(-store.InboxKeep).UnixMilli()); err != nil {
		log.Printf("inbox purge failed (server keeps running): %v", err)
	}
}

package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

// removedAgent is one row of GET /api/agents/removed. Local means this computer's Hermes, which the server reattaches by itself.
type removedAgent struct {
	store.RemovedAgent
	Local bool `json:"local,omitempty"`
}

// restoredAgent is the answer of POST /api/agents/{id}/restore. An agent on another computer gets a pairing code for that same agent.
type restoredAgent struct {
	Agent     protocol.Agent `json:"agent"`
	Local     bool           `json:"local,omitempty"`
	Code      string         `json:"code,omitempty"`
	ExpiresAt int64          `json:"expiresAt,omitempty"`
}

func (s *Server) removedRoutes() {
	s.mux.HandleFunc("GET /api/agents/removed", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		list, err := s.store.RemovedAgents(owner)
		if err != nil {
			return err
		}
		local := s.localAgentIDs(owner)
		out := make([]removedAgent, len(list))
		for i, a := range list {
			out[i] = removedAgent{a, local[a.ID]}
		}
		writeJSON(w, http.StatusOK, out)
		return nil
	}))

	s.mux.HandleFunc("POST /api/agents/{id}/restore", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		id := r.PathValue("id")
		if !s.store.RemovedAgentOwnedBy(id, owner) {
			return reject(http.StatusNotFound, "agent not found")
		}
		if ok, err := s.restoreLocalByID(r.Context(), owner, id); err != nil {
			return restoreErr(err)
		} else if ok {
			a, err := s.store.Agent(id)
			if err == nil {
				writeJSON(w, http.StatusOK, restoredAgent{Agent: a, Local: true})
			}
			return err
		}
		a, _, err := s.hub.RestoreAgent(owner, id)
		if err != nil {
			return restoreErr(err)
		}
		code, exp := s.pairs.issue(owner, id)
		noKeep(w)
		writeJSON(w, http.StatusOK, restoredAgent{Agent: a, Code: code, ExpiresAt: exp.UnixMilli()})
		return nil
	}))

	s.mux.HandleFunc("DELETE /api/agents/{id}/removed", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		id := r.PathValue("id")
		p, err := s.store.PurgeRemovedAgent(owner, id)
		if err != nil {
			return restoreErr(err)
		}
		log.Printf("removed agent purged on request: owner %s agent %s", owner, id)
		s.dropPurged("removed agent purge (asked)", p)
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}

func restoreErr(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return reject(http.StatusNotFound, "agent not found")
	}
	return err
}

// localAgentIDs are the agent ids in this computer's Hermes id files. Only the server owner has them.
func (s *Server) localAgentIDs(owner string) map[string]bool {
	out := map[string]bool{}
	if owner != s.store.OwnerID() || s.store.HandedOver() {
		return out
	}
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.list == nil {
		return out
	}
	for _, p := range l.list() {
		if id, err := s.localAgentID(p.IDPath); err == nil && id != "" {
			out[id] = true
		}
	}
	return out
}

// restoreLocalByID brings back this computer's Hermes agent and attaches it again. false if the id is not one of this computer's profiles.
func (s *Server) restoreLocalByID(ctx context.Context, owner, id string) (bool, error) {
	if !s.localAgentIDs(owner)[id] {
		return false, nil
	}
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range l.list() {
		if pid, err := s.localAgentID(p.IDPath); err != nil || pid != id {
			continue
		}
		_, token, err := s.hub.RestoreAgent(owner, id)
		if err != nil {
			return true, err
		}
		if err := ctx.Err(); err != nil {
			return true, err
		}
		return true, s.startLocal(p, token)
	}
	return false, nil
}

// purgeRemoved deletes agents unlinked longer than store.RemovedKeep ago. Failures are only logged.
func (s *Server) purgeRemoved(now time.Time) {
	p, err := s.store.PurgeRemovedAgents(now.Add(-store.RemovedKeep).UnixMilli())
	if err != nil {
		log.Printf("removed agent purge failed (server keeps running): %v", err)
		return
	}
	if len(p.Agents) == 0 {
		return
	}
	s.dropPurged("removed agent purge", p)
	log.Printf("removed agent purge: agents %d, uploads %d", len(p.Agents), len(p.Uploads))
}

// dropPurged forgets pairing codes, attachment files and this computer's Hermes id files of agents the store just purged.
func (s *Server) dropPurged(why string, p store.PurgedAgents) {
	for _, id := range p.Agents {
		s.pairs.drop(id)
	}
	s.removeUploadFiles(why, p.Uploads)
	s.forgetLocalIDFiles(why, p.Agents)
}

// forgetLocalIDFiles deletes id files naming a purged agent, so the next start does not attach that profile as a new empty agent.
func (s *Server) forgetLocalIDFiles(why string, ids []string) {
	if len(ids) == 0 {
		return
	}
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.list == nil {
		return
	}
	for _, p := range l.list() {
		id, err := s.localAgentID(p.IDPath)
		if err != nil || id == "" || !slices.Contains(ids, id) {
			continue
		}
		if err := os.Remove(p.IDPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("%s: agent id file %s: %v", why, p.IDPath, err)
		}
	}
}

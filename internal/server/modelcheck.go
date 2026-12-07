package server

import (
	"context"
	"crypto/rand"
	"net/http"
	"slices"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

type modelCheck struct {
	req    string
	result chan string
}

func (s *Server) modelCheck(w http.ResponseWriter, r *http.Request, owner string) error {
	id := r.PathValue("id")
	h := s.hub
	check, p, err := h.startModelCheck(owner, id)
	if err != nil {
		return err
	}
	defer func() {
		h.mu.Lock()
		delete(h.modelChecks, id)
		h.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(r.Context(), 16*time.Second)
	defer cancel()
	result := "unknown"
	select {
	case result = <-check.result:
	case <-p.ctx.Done():
	case <-ctx.Done():
	}
	writeJSON(w, http.StatusOK, map[string]string{"result": result})
	return nil
}

func (h *hub) startModelCheck(owner, id string) (*modelCheck, *peer, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.store.AgentOwnedBy(id, owner) {
		return nil, nil, reject(http.StatusNotFound, "agent not found")
	}
	agent, err := h.store.Agent(id)
	if err != nil {
		return nil, nil, err
	}
	p := h.agents[id]
	if p == nil || h.closing || !slices.Contains(agent.Features, protocol.FeatureModelCheck) {
		return nil, nil, reject(http.StatusConflict, "model check unavailable")
	}
	if h.modelChecks[id] != nil {
		return nil, nil, reject(http.StatusConflict, "model check in progress")
	}
	if h.modelChecks == nil {
		h.modelChecks = make(map[string]*modelCheck)
	}
	check := &modelCheck{req: rand.Text(), result: make(chan string, 1)}
	h.modelChecks[id] = check
	p.send(protocol.ServerMessage{Type: "model.check", Req: check.req})
	return check, p, nil
}

func (h *hub) recordModelAuth(a store.AgentAuth, msg protocol.AgentMessage) error {
	check := h.modelChecks[a.ID]
	if msg.Req != "" && (check == nil || check.req != msg.Req) {
		return nil
	}
	switch msg.Result {
	case "ok", "failed":
		agent, err := h.store.Agent(a.ID)
		if err != nil {
			return err
		}
		if agent.Info == nil || agent.Info.ModelAuth != msg.Result {
			if err := h.store.SetModelAuth(a.ID, a.OwnerID, msg.Result); err != nil {
				return err
			}
			agent, err = h.store.Agent(a.ID)
			if err != nil {
				return err
			}
			h.toClients(a.OwnerID, protocol.ClientMessage{Type: "agent", Agent: &agent})
		}
	case "unknown":
	default: // an answer the server cannot read still ends the waiting check
		msg.Result = "unknown"
	}
	if msg.Req != "" {
		select {
		case check.result <- msg.Result:
		default:
		}
	}
	return nil
}

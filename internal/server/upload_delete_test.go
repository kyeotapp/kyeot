package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
)

func TestDeleteUnsentUploadFreesQuota(t *testing.T) {
	dir := t.TempDir()
	h := decktest.NewWith(t, func(o *server.Options) { o.UploadQuota, o.UploadDir = 10, dir })
	a := h.CreateAgent("Agent A")
	h.StartFakeAgent(a.Token)
	waitState(t, h.URL, a.Agent.ID, protocol.AgentIdle)

	var up protocol.Attachment
	if s := h.Post("/api/uploads?name=a", "text/plain", []byte("12345678"), &up); s != http.StatusCreated {
		t.Fatalf("first: %d", s)
	}
	if s := h.Post("/api/uploads?name=b", "text/plain", []byte("12345678"), nil); s != http.StatusRequestEntityTooLarge {
		t.Fatalf("quota full: %d", s)
	}
	tokB := invite(t, h, "Bob")
	if s := h.APIAs(tokB, "DELETE", "/api/uploads/"+up.ID, nil, nil); s != http.StatusNotFound {
		t.Fatalf("someone else deletes: %d", s)
	}
	if s := h.API("DELETE", "/api/uploads/"+up.ID, nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete: %d", s)
	}
	if _, err := os.Stat(filepath.Join(dir, up.ID)); !os.IsNotExist(err) {
		t.Fatalf("file left on disk: %v", err)
	}
	if s := h.API("DELETE", "/api/uploads/"+up.ID, nil, nil); s != http.StatusNotFound {
		t.Fatalf("second delete: %d", s)
	}
	var again protocol.Attachment
	if s := h.Post("/api/uploads?name=c", "text/plain", []byte("12345678"), &again); s != http.StatusCreated {
		t.Fatalf("quota freed: %d", s)
	}

	var task protocol.Task
	if s := h.API("POST", "/api/tasks", map[string]any{"agentId": a.Agent.ID, "text": "look", "attachments": []string{again.ID}}, &task); s != http.StatusCreated {
		t.Fatalf("attach: %d", s)
	}
	if s := h.API("DELETE", "/api/uploads/"+again.ID, nil, nil); s != http.StatusNotFound {
		t.Fatalf("sent attachment must stay: %d", s)
	}
	if s := h.API("GET", "/api/uploads/"+again.ID, nil, nil); s != http.StatusOK {
		t.Fatalf("sent attachment readable: %d", s)
	}
}

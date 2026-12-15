package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

const serverNameMax = 40

// cleanServerName trims the name and rejects control, bidi and zero-width characters and more than 40 characters.
func cleanServerName(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if len([]rune(v)) > serverNameMax {
		return "", false
	}
	for _, r := range v {
		switch {
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r), r >= 0x200B && r <= 0x200D, r == 0xFEFF:
			return "", false
		}
	}
	return v, true
}

// suggestedServerName is this computer's name without .local, offered only to its owner while the server has no name.
func suggestedServerName() string {
	return strings.TrimSuffix(hostName(), ".local")
}

// toAllClients sends to every screen of every person. Call it inside locked.
func (h *hub) toAllClients(msg protocol.ClientMessage) {
	data, _ := json.Marshal(msg)
	for p := range h.clients {
		p.sendRaw(data)
	}
}

func (s *Server) serverNameRoutes() {
	s.mux.HandleFunc("PUT /api/server/name", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		if s.role(owner) != "owner" {
			return reject(http.StatusForbidden, "only the server owner names the server")
		}
		if s.closed.Load() {
			return reject(http.StatusConflict, "server closed")
		}
		var b struct{ Name string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&b) != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		name, ok := cleanServerName(b.Name)
		if !ok {
			return reject(http.StatusBadRequest, "name 은 40자 이하, 제어 문자 없이")
		}
		err := s.hub.locked(func() error {
			if name == s.store.ServerName() {
				return nil // same name: no write, no notice
			}
			if err := s.store.SetServerName(name); err != nil {
				return err
			}
			s.hub.toAllClients(protocol.ClientMessage{Type: "server", Server: &protocol.ServerInfo{Name: name}})
			return nil
		})
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]string{"name": name})
		return nil
	}))
}

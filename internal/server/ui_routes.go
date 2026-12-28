package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/kyeotapp/kyeot/internal/store"
)

func (s *Server) uiRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /ui/catalog", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(servedCatalog)
	})

	m.HandleFunc("GET /api/agents/{id}/ui", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		state, err := s.hub.UI(owner, r.PathValue("id"))
		if err == nil {
			writeJSON(w, http.StatusOK, state)
		}
		return err
	}))

	m.HandleFunc("POST /api/agents/{id}/ui/screens", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 70<<10))
		if err != nil {
			return reject(http.StatusBadRequest, "body too large")
		}
		note, err := s.hub.PutScreen(owner, r.PathValue("id"), raw, r.URL.Query().Get("place"))
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "note": note})
		return nil
	}))

	m.HandleFunc("GET /api/agents/{id}/ui/chats", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		chats, err := s.hub.ScreenChats(owner, r.PathValue("id"))
		if err == nil {
			writeJSON(w, http.StatusOK, chats)
		}
		return err
	}))

	m.HandleFunc("POST /api/agents/{id}/ui/screens/{sid}/chat", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Text  string     `json:"text"`
			About string     `json:"about"`
			Lang  string     `json:"lang"`
			Block *ChatBlock `json:"block"`
			Draft bool       `json:"draft"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&b) != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		task, err := s.hub.SendScreenChat(owner, r.PathValue("id"), r.PathValue("sid"), strings.TrimSpace(b.Text), strings.TrimSpace(b.About), b.Lang, b.Block, b.Draft)
		if err == nil {
			writeJSON(w, http.StatusOK, task)
		}
		return err
	}))

	m.HandleFunc("DELETE /api/agents/{id}/ui/screens/{sid}", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		if err := s.hub.RemoveScreen(owner, r.PathValue("id"), r.PathValue("sid")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	for _, act := range []string{"save", "discard"} {
		m.HandleFunc("POST /api/agents/{id}/ui/screens/{sid}/draft/"+act, s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
			var b struct {
				Stop    bool `json:"stop"`
				IfEmpty bool `json:"ifEmpty"` // discard: only a draft that holds nothing
			}
			if r.ContentLength != 0 && json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<10)).Decode(&b) != nil {
				return reject(http.StatusBadRequest, "invalid json")
			}
			var err error
			if act == "discard" {
				err = s.hub.DiscardDraft(owner, r.PathValue("id"), r.PathValue("sid"), b.Stop, b.IfEmpty)
			} else {
				err = s.hub.SaveDraft(owner, r.PathValue("id"), r.PathValue("sid"), b.Stop)
			}
			if err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		}))
	}

	m.HandleFunc("DELETE /api/agents/{id}/ui/data/{name}", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		if err := s.hub.RemoveData(owner, r.PathValue("id"), r.PathValue("name")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	m.HandleFunc("PUT /api/agents/{id}/ui/data/{name}/marks", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Key   string   `json:"key"`
			To    *string  `json:"to"`
			Among []string `json:"among"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<10)).Decode(&b) != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		prev, err := s.hub.SetMark(owner, r.PathValue("id"), r.PathValue("name"), b.Key, b.To, b.Among)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"previous": prev})
		return nil
	}))

	m.HandleFunc("PUT /api/agents/{id}/ui/data/{name}/rows", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			List string   `json:"list"`
			Key  string   `json:"key"`
			Text *string  `json:"text"`
			Was  []string `json:"was"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 512<<10)).Decode(&b) != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		row, err := s.hub.SetRow(owner, r.PathValue("id"), r.PathValue("name"), b.List, b.Key, b.Text, b.Was)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"key": b.Key, "row": row})
		return nil
	}))

	m.HandleFunc("PATCH /api/agents/{id}/ui/data/{name}/notes", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			List string `json:"list"`
			NoteListPatch
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<10)).Decode(&b) != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		if err := s.hub.SetNoteList(owner, r.PathValue("id"), r.PathValue("name"), b.List, b.NoteListPatch); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	m.HandleFunc("PUT /api/agents/{id}/ui/data/{name}/remind", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			List string `json:"list"`
			Key  string `json:"key"`
			At   int64  `json:"at"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16<<10)).Decode(&b) != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		if err := s.hub.SetRemind(owner, r.PathValue("id"), r.PathValue("name"), b.List, b.Key, b.At); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	m.HandleFunc("POST /api/agents/{id}/ui/data/{name}/digest", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			List string `json:"list"`
			Key  string `json:"key"`
			URL  string `json:"url"`
			Lang string `json:"lang"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10)).Decode(&b) != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		if err := s.hub.AskDigest(owner, r.PathValue("id"), r.PathValue("name"), b.List, b.Key, b.URL, b.Lang); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	m.HandleFunc("PUT /api/agents/{id}/ui/hidden", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Hidden []string `json:"hidden"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10)).Decode(&b) != nil || b.Hidden == nil {
			return reject(http.StatusBadRequest, "hidden is required")
		}
		if err := s.hub.SetHidden(owner, r.PathValue("id"), b.Hidden); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	m.HandleFunc("PUT /api/agents/{id}/ui/order", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Order []string `json:"order"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10)).Decode(&b) != nil || b.Order == nil {
			return reject(http.StatusBadRequest, "order is required")
		}
		if err := s.hub.SetOffOrder(owner, r.PathValue("id"), b.Order); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	pickHidden := s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Slot   string   `json:"slot"`
			Hidden []string `json:"hidden"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10)).Decode(&b) != nil || b.Hidden == nil {
			return reject(http.StatusBadRequest, "slot and hidden are required")
		}
		if err := s.hub.SetPickHidden(owner, r.PathValue("id"), b.Slot, b.Hidden, r.Method == http.MethodPost); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	m.HandleFunc("PUT /api/agents/{id}/ui/pick-hidden", pickHidden)
	m.HandleFunc("POST /api/agents/{id}/ui/pick-hidden", pickHidden)

	m.HandleFunc("PUT /api/agents/{id}/ui/pinned", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Pinned []string `json:"pinned"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10)).Decode(&b) != nil || b.Pinned == nil {
			return reject(http.StatusBadRequest, "pinned is required")
		}
		if err := s.hub.SetPinned(owner, r.PathValue("id"), b.Pinned); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	// {home: {entries: [{screen, cards: [{block, size}]} | {section, size}], removed: [screen]}}, or {home: null} to go back to the app's own order
	m.HandleFunc("PUT /api/agents/{id}/ui/home", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var raw map[string]json.RawMessage
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&raw) != nil || raw["home"] == nil {
			return reject(http.StatusBadRequest, "home is required")
		}
		var l *store.HomeLayout
		if json.Unmarshal(raw["home"], &l) != nil || (l != nil && l.Entries == nil) {
			return reject(http.StatusBadRequest, "home is {entries, removed} or null")
		}
		if err := s.hub.SetHome(owner, r.PathValue("id"), l); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	m.HandleFunc("PUT /api/agents/{id}/ui/locked", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Locked []string `json:"locked"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10)).Decode(&b) != nil || b.Locked == nil {
			return reject(http.StatusBadRequest, "locked is required")
		}
		if err := s.hub.SetLocked(owner, r.PathValue("id"), b.Locked); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	// One screen on or off: {id, on}. The whole-list PUTs above stay for older apps
	toggle := func(list string) http.HandlerFunc {
		return s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
			var b struct {
				ID string `json:"id"`
				On *bool  `json:"on"`
			}
			if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<10)).Decode(&b) != nil || b.ID == "" || b.On == nil {
				return reject(http.StatusBadRequest, "id and on are required")
			}
			if err := s.hub.ToggleScreen(owner, r.PathValue("id"), list, b.ID, *b.On); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		})
	}
	for _, list := range []string{"locked", "pinned", "hidden"} {
		m.HandleFunc("POST /api/agents/{id}/ui/"+list, toggle(list))
	}

	m.HandleFunc("PUT /api/agents/{id}/ui/tabs", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Tabs []string `json:"tabs"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10)).Decode(&b) != nil || b.Tabs == nil {
			return reject(http.StatusBadRequest, "tabs is required")
		}
		if err := s.hub.SetTabs(owner, r.PathValue("id"), b.Tabs); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	m.HandleFunc("GET /api/agents/{id}/ui/parts", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		rows, err := s.hub.Parts(owner, r.PathValue("id"))
		if err == nil {
			writeJSON(w, http.StatusOK, rows)
		}
		return err
	}))

	m.HandleFunc("DELETE /api/agents/{id}/ui/parts/{pid}", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		if err := s.hub.RemovePart(owner, r.PathValue("id"), r.PathValue("pid")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	m.HandleFunc("GET /api/agents/{id}/ui/parts/{pid}/versions", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		rows, err := s.hub.PartVersions(owner, r.PathValue("id"), r.PathValue("pid"))
		if err == nil {
			writeJSON(w, http.StatusOK, versionList(rows))
		}
		return err
	}))

	m.HandleFunc("POST /api/agents/{id}/ui/parts/{pid}/revert", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Version int `json:"version"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<10)).Decode(&b) != nil || b.Version < 1 {
			return reject(http.StatusBadRequest, "version is required")
		}
		if err := s.hub.RevertPart(owner, r.PathValue("id"), r.PathValue("pid"), b.Version); err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return nil
	}))

	m.HandleFunc("GET /api/agents/{id}/ui/parts/{pid}/preview", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		blocks, err := s.hub.PartPreview(owner, r.PathValue("id"), r.PathValue("pid"))
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"blocks": blocks})
		}
		return err
	}))

	m.HandleFunc("GET /api/agents/{id}/ui/screens/{sid}/versions", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		rows, err := s.hub.ScreenVersions(owner, r.PathValue("id"), r.PathValue("sid"))
		if err == nil {
			writeJSON(w, http.StatusOK, versionList(rows))
		}
		return err
	}))

	m.HandleFunc("POST /api/agents/{id}/ui/screens/{sid}/revert", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Version int `json:"version"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<10)).Decode(&b) != nil || b.Version < 1 {
			return reject(http.StatusBadRequest, "version is required")
		}
		if err := s.hub.RevertScreen(owner, r.PathValue("id"), r.PathValue("sid"), b.Version); err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return nil
	}))
}

type version struct {
	Version   int             `json:"version"`
	CreatedAt int64           `json:"createdAt"`
	Spec      json.RawMessage `json:"spec"`
}

func versionList(rows []store.ScreenRow) []version {
	out := make([]version, len(rows))
	for i, row := range rows {
		out[i] = version{row.Version, row.UpdatedAt, row.Spec}
	}
	return out
}

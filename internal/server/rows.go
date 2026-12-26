package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// maxRowText is the longest text of a typed or edited row, in characters.
const maxRowText = 10000

var typedKey = regexp.MustCompile(`^` + store.OwnPrefix + `[A-Za-z0-9-]{8,64}$`)

// SetRow types, edits or deletes (text nil) one row of a list for the owner, without the agent. The list must be a notes list on a saved screen.
// A typed row's key comes from the app, so sending it twice makes one row. It returns the row as drawn, nil when deleted.
// was holds the texts the app last knew the note to have: when another device has changed it since, or the agent took the row away, nothing is saved (409). nil skips that check.
func (h *hub) SetRow(ownerID, agentID, name, list, key string, text *string, was []string) (row json.RawMessage, err error) {
	typed := strings.HasPrefix(key, store.OwnPrefix)
	switch {
	case key == "" || len(key) > store.MaxMarkKey || (typed && !typedKey.MatchString(key)):
		return nil, reject(http.StatusBadRequest, "key 는 줄의 이름이나 "+store.OwnPrefix+"<영문, 숫자, - 8~64자>")
	case text != nil && strings.TrimSpace(*text) == "":
		return nil, reject(http.StatusBadRequest, "빈 글은 저장하지 않는다")
	case text != nil && utf8.RuneCountInString(*text) > maxRowText:
		return nil, reject(http.StatusBadRequest, "글은 "+strconv.Itoa(maxRowText)+"자까지")
	}
	err = h.ownedUI(ownerID, agentID, func() error {
		if ok, err := h.takesRows(agentID, name+"."+list); err != nil {
			return err
		} else if !ok || h.sensorWrite(agentID, name) {
			return reject(http.StatusNotFound, "메모장이 아닌 목록 "+name+"."+list)
		}
		var base map[string]any
		if !typed {
			raw, err := h.store.DataRaw(agentID)
			if err != nil {
				return err
			}
			if base = store.FindRow(raw[name].Value, list, key); base == nil {
				users, err := h.store.UserRows(agentID)
				if err != nil {
					return err
				}
				i := slices.IndexFunc(users[name], func(u store.UserRow) bool { return u.List == list && u.Key == key })
				if i < 0 || users[name][i].Row == nil {
					if text != nil && was != nil { // it went away while the owner was writing: the app keeps the text as a note of its own
						return reject(http.StatusConflict, "그 사이 없어진 줄이다")
					}
					return reject(http.StatusNotFound, "없는 줄")
				}
				json.Unmarshal(users[name][i].Row, &base)
			}
		}
		note := ""
		if text != nil {
			note = strings.TrimSpace(*text)
			if was != nil {
				users, err := h.store.UserRows(agentID)
				if err != nil {
					return err
				}
				for _, u := range users[name] {
					if u.List == list && u.Key == key && u.Row != nil && u.Text != note && !slices.ContainsFunc(was, func(s string) bool { return strings.TrimSpace(s) == u.Text }) {
						return reject(http.StatusConflict, "다른 기기에서 고친 메모다")
					}
				}
			}
			row = store.TypedRow(note, base)
		}
		if text == nil { // nobody will read these summaries
			if err := h.cancelDigests(ownerID, agentID, name, list, key); err != nil {
				return err
			}
		}
		if err := h.store.SetUserRow(ownerID, agentID, name, list, key, note, row, false); errors.Is(err, store.ErrTooManyRows) {
			return reject(http.StatusBadRequest, "이 목록이 가득 찼다. 메모 "+strconv.Itoa(store.MaxTypedRows)+"개, 글 "+strconv.Itoa(store.MaxTypedBytes>>10)+"KB 까지")
		} else if err != nil {
			return err
		}
		h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: agentID})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return row, nil
}

// cancelDigests ends the running link summaries of one note, or of the whole bundle when key is empty. Caller holds h.mu.
func (h *hub) cancelDigests(ownerID, agentID, name, list, key string) error {
	going, err := h.store.NoteDigestTasks(agentID, name, list, key)
	if err != nil {
		return err
	}
	for _, id := range going {
		if err := h.cancelTask(ownerID, agentID, id); err != nil {
			return err
		}
	}
	return nil
}

// seeRows records first-seen times for the rows of every list the owner keeps notes in. Call it after a screen or bundle is saved.
func (h *hub) seeRows(ownerID, agentID string) error {
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return err
	}
	if screens, err = h.expanded(agentID, screens); err != nil {
		return err
	}
	var raw map[string]store.DataRow
	for _, s := range screens {
		for _, to := range uicatalog.NoteLists(s.Spec) {
			if raw == nil {
				if raw, err = h.store.DataRaw(agentID); err != nil {
					return err
				}
			}
			name, list, _ := strings.Cut(to, ".")
			if err := h.store.SeeRows(ownerID, agentID, name, list, raw[name].Value); err != nil {
				return err
			}
		}
	}
	return nil
}

// takesRows tells whether a saved screen keeps notes in this list.
func (h *hub) takesRows(agentID, to string) (bool, error) {
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return false, err
	}
	if screens, err = h.expanded(agentID, screens); err != nil {
		return false, err
	}
	return slices.ContainsFunc(screens, func(s store.ScreenRow) bool { return slices.Contains(uicatalog.NoteLists(s.Spec), to) }), nil
}

// agentsOwn takes the owner's rows back out of a bundle an agent puts, so what is stored stays the agent's, and says which deleted rows stay deleted.
func (h *hub) agentsOwn(agentID, name string, stored, value json.RawMessage) (json.RawMessage, string, error) {
	users, err := h.store.UserRows(agentID)
	if err != nil {
		return nil, "", err
	}
	own, again := store.WithoutUserRows(stored, value, users[name])
	if len(again) == 0 {
		return own, "", nil
	}
	if len(again) > 5 {
		again = append(again[:5], "외 "+strconv.Itoa(len(again)-5)+"개")
	}
	return own, "사용자가 지운 줄이라 숨겨 둔다: " + strings.Join(again, ", ") + ". 다시 올리지 않아도 된다", nil
}

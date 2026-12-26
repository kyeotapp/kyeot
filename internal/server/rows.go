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
const maxRowText = 2000

var typedKey = regexp.MustCompile(`^` + store.OwnPrefix + `[A-Za-z0-9-]{8,64}$`)

// SetRow types, edits or deletes (text nil) one row of a list for the owner, without the agent. The list must be one an input part on a saved screen writes to.
// A typed row's key comes from the app, so sending it twice makes one row. It returns the row as drawn, nil when deleted.
func (h *hub) SetRow(ownerID, agentID, name, list, key string, text *string) (row json.RawMessage, err error) {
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
			return reject(http.StatusNotFound, "적는 칸이 없는 목록 "+name+"."+list)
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
				if i < 0 {
					return reject(http.StatusNotFound, "없는 줄")
				}
				json.Unmarshal(users[name][i].Row, &base)
			}
		}
		if text != nil {
			row = store.TypedRow(strings.TrimSpace(*text), base)
		}
		if err := h.store.SetUserRow(ownerID, agentID, name, list, key, row); errors.Is(err, store.ErrTooManyRows) {
			return reject(http.StatusBadRequest, "한 목록에 적는 줄은 "+strconv.Itoa(store.MaxTypedRows)+"개까지")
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

// takesRows tells whether an input part on one of the agent's saved screens writes to this list.
func (h *hub) takesRows(agentID, to string) (bool, error) {
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return false, err
	}
	if screens, err = h.expanded(agentID, screens); err != nil {
		return false, err
	}
	return slices.ContainsFunc(screens, func(s store.ScreenRow) bool { return slices.Contains(uicatalog.Inputs(s.Spec), to) }), nil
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

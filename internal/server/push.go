package server

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/kyeotapp/kyeot/internal/push"
	"github.com/kyeotapp/kyeot/internal/store"
)

const pushBodyRunes = 120

// deviceHeader is how the app tells a screen connection which phone it is on: the deviceId this server issued it at registration. A connection without it is treated as every device of the owner.
const deviceHeader = "X-Kyeot-Device"

// deviceID is the id this server issued to one phone at registration: 128 random bits, lowercase hex. Unique only within one account.
var deviceID = regexp.MustCompile(`^[0-9a-f]{32}$`)

const (
	answerFallback   = "답이 도착했어요"
	approvalFallback = "확인이 필요해요"
)

// notify pushes only to people whose app is closed. With members, also to members of shared rooms holding that task as a post (routine results only). Called under the hub lock.
func (h *hub) notify(a store.AgentAuth, taskID, body, fallback string, members bool) {
	screen := h.store.ScreenOfTask(taskID)
	if h.push == nil || (h.store.TaskHidden(taskID) && screen == "") {
		return
	}
	title := a.ID
	if ag, err := h.store.Agent(a.ID); err == nil {
		title = cmp.Or(ag.Name, title)
	}
	body = strings.TrimSpace(body) // before the cut, so leading blanks don't eat the 120 runes
	if r := []rune(body); len(r) > pushBodyRunes {
		body = string(r[:pushBodyRunes])
	}
	n := push.Notice{Title: title, Body: cmp.Or(body, fallback), TaskID: taskID, AgentID: a.ID, ScreenID: screen}
	to := []string{a.OwnerID}
	if members {
		to = append(to, h.audience(a.OwnerID, taskID)...)
	}
	for _, owner := range to {
		h.pushTo(owner, n)
	}
}

func (h *hub) pushTo(owner string, n push.Notice) {
	n.ServerID = h.store.ServerID()
	open := map[string]bool{} // phones whose app is open now
	for p, o := range h.clients {
		if o != owner {
			continue
		}
		if p.device == "" {
			return // a web tab, a phone not registered here yet, or an older app can't say which phone it is: treat all of them as open
		}
		open[p.device] = true
	}
	devices, err := h.store.Devices(owner)
	if err != nil || len(devices) == 0 {
		return
	}
	h.pushes.Add(1)
	go func() {
		defer h.pushes.Done()
		for _, d := range devices {
			if d.Platform != "ios" || open[d.DeviceID] {
				continue
			}
			ctx, cancel := context.WithTimeout(h.pushCtx, 20*time.Second)
			err := h.push.Send(ctx, push.Device{Token: d.Token, Env: d.Env}, n)
			cancel()
			switch {
			case err == nil:
			case errors.Is(err, push.ErrBadToken):
				log.Printf("push %s…: invalid, removing (%v)", d.Token[:8], err)
				if err := h.store.DeleteDevice(owner, d.Token); err != nil {
					log.Printf("push %s…: remove: %v", d.Token[:8], err)
				}
			default:
				log.Printf("push %s…: %v", d.Token[:8], err)
			}
		}
	}()
}

var deviceToken = regexp.MustCompile(`^[0-9a-fA-F]{32,200}$`)

func (s *Server) deviceRoutes() {
	s.mux.HandleFunc("POST /api/devices", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct{ Token, Platform, Env, DeviceID string }
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<10)).Decode(&b); err != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		if !deviceToken.MatchString(b.Token) {
			return reject(http.StatusBadRequest, "token must be 32-200 hex characters")
		}
		if b.Platform != "ios" {
			return reject(http.StatusBadRequest, "platform must be ios")
		}
		if b.Env != push.EnvSandbox && b.Env != push.EnvProduction {
			return reject(http.StatusBadRequest, "env must be sandbox or production")
		}
		d := store.Device{Token: b.Token, Platform: b.Platform, Env: b.Env, DeviceID: b.DeviceID}
		var err error
		if deviceID.MatchString(b.DeviceID) {
			err = s.store.SaveDevice(owner, d)
		} else { // first registration (or an older app): keep the id this token already has, else issue this phone's id for this server
			id := make([]byte, 16)
			rand.Read(id)
			d.DeviceID = hex.EncodeToString(id)
			b.DeviceID, err = s.store.SaveNewDevice(owner, d)
		}
		if errors.Is(err, store.ErrDeviceTaken) {
			return reject(http.StatusConflict, "this device is registered to another account")
		}
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]string{"deviceId": b.DeviceID})
		return nil
	}))

	s.mux.HandleFunc("DELETE /api/devices/{token}", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		token := r.PathValue("token")
		if !deviceToken.MatchString(token) {
			return reject(http.StatusBadRequest, "token must be 32-200 hex characters")
		}
		if err := s.store.DeleteDevice(owner, token); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}

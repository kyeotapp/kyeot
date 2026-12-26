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

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/push"
	"github.com/kyeotapp/kyeot/internal/store"
)

const pushBodyRunes = 120

// deviceHeader is how the app tells a screen connection which phone it is on: the deviceId this server issued it at registration. A connection without it is treated as every device of the owner.
const deviceHeader = "X-Kyeot-Device"

// deviceID is the id this server issued to one phone at registration: 128 random bits, lowercase hex. Unique only within one account.
var deviceID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// approvalPushBody is what the push says about an approval: the plain-words effect, never the raw command or the
// English classification. An agent that sends neither effect nor any description gets its first question line.
func approvalPushBody(msg protocol.AgentMessage) words {
	switch {
	case msg.Kind == "choice":
		return asWritten(msg.Question)
	case msg.Effect != "":
		return asWritten(msg.Effect)
	case msg.Why != "" || msg.Context != "" || len(msg.Impact) > 0:
		return noEffect
	}
	line, _, _ := strings.Cut(strings.TrimSpace(msg.Question), "\n")
	return asWritten(line)
}

// notify pushes only to people whose app is closed. With members, also to members of shared rooms holding that task as a post (routine results only). Called under the hub lock.
// Each returned channel gives one person's pushTo result.
func (h *hub) notify(a store.AgentAuth, taskID string, body, fallback words, kind string, members bool) (sent []<-chan bool) {
	screen := h.store.ScreenOfTask(taskID)
	if h.push == nil || (h.store.TaskHidden(taskID) && screen == "") {
		return nil
	}
	var name string
	if ag, err := h.store.Agent(a.ID); err == nil {
		name = ag.Name
	}
	title := cmp.Or(name, a.ID)
	notice := func(lang string) push.Notice {
		text := pushText(body.in(lang), pushBodyRunes)
		if rawError.MatchString(text) {
			text = ""
		}
		n := push.Notice{Title: title, Body: cmp.Or(text, fallback.in(lang)), TaskID: taskID, AgentID: a.ID, ScreenID: screen, Kind: kind, From: name, Text: text}
		if kind == "task.failed" { // the relay's own text already says it failed
			n.From, n.Text = "", name
		}
		return n
	}
	to := []string{a.OwnerID}
	if members {
		to = append(to, h.audience(a.OwnerID, taskID)...)
	}
	mk := muteKind(kind)
	for _, owner := range to {
		if mk != "" && h.store.PushMuted(owner, a.ID, mk) {
			continue
		}
		if ok := h.pushTo(owner, notice); ok != nil {
			sent = append(sent, ok)
		}
	}
	return sent
}

// pushTo sends each phone the notice in its own language; notice runs outside the hub lock.
// It returns nil when nothing is to be sent, else a channel that gives whether any phone's push was accepted.
func (h *hub) pushTo(owner string, notice func(lang string) push.Notice) <-chan bool {
	return h.pushPhones(owner, true, notice)
}

// pushPhones is pushTo. tabCounts false: an open web tab does not keep phones quiet, for what the owner asked to be told at a set time.
func (h *hub) pushPhones(owner string, tabCounts bool, notice func(lang string) push.Notice) <-chan bool {
	open := map[string]bool{} // phones whose app is open now
	for p, o := range h.clients {
		if o != owner {
			continue
		}
		if p.device == "" && !tabCounts {
			continue
		}
		if p.device == "" {
			return nil // a web tab, a phone not registered here yet, or an older app can't say which phone it is: treat all of them as open
		}
		open[p.device] = true
	}
	devices, err := h.store.Devices(owner)
	if err != nil || len(devices) == 0 {
		return nil
	}
	result := make(chan bool, 1)
	h.pushes.Add(1)
	go func() {
		defer h.pushes.Done()
		accepted := false
		defer func() { result <- accepted }()
		for _, d := range devices {
			_, relay := h.push.(*push.Relay)
			if d.Platform != "ios" || open[d.DeviceID] || relay != (d.RelayGrant != "") {
				continue
			}
			n := notice(d.Lang)
			n.ServerID = h.store.ServerID()
			to := push.Device{Token: d.Token, Env: d.Env, Grant: d.RelayGrant}
			if key := push.ParseRelayKey(d.RelayKey); relay && key != nil && n.Text != "" {
				if ctr, err := h.store.NextRelayCtr(owner, d.Token); err == nil {
					to.Key, to.Ctr = key, ctr
				}
			}
			ctx, cancel := context.WithTimeout(h.pushCtx, 20*time.Second)
			err := h.push.Send(ctx, to, n)
			cancel()
			accepted = accepted || err == nil || errors.Is(err, push.ErrWrongEnv) // a wrong env was still delivered
			switch {
			case err == nil:
			case errors.Is(err, push.ErrBadToken):
				if relay {
					log.Printf("push relay: %.8s invalid, removing", push.GrantID(d.RelayGrant))
				} else {
					log.Printf("push: invalid device, removing")
				}
				if err := h.store.DeleteInvalidDevice(owner, d); err != nil {
					log.Printf("push: device removal failed")
				}
			default:
				if relay {
					log.Printf("push relay: %.8s: %v", push.GrantID(d.RelayGrant), err)
				} else {
					log.Printf("push: %v", err)
				}
			}
		}
	}()
	return result
}

var deviceToken = regexp.MustCompile(`^[0-9a-fA-F]{32,200}$`)

func (s *Server) deviceRoutes() {
	s.mux.HandleFunc("POST /api/devices", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		var b struct {
			Token, Platform, Env, DeviceID string
			RelayGrant                     string  `json:"relay_grant"`
			RelayKey                       *string `json:"relay_key"` // plan D: the phone's key for this grant. Absent keeps the stored one, "" clears it
			Lang                           string  // the app's language: ko or en
		}
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<10)).Decode(&b); err != nil {
			return reject(http.StatusBadRequest, "invalid json")
		}
		if b.Lang != "ko" && b.Lang != "en" {
			b.Lang = ""
		}
		_, relay := s.opts.Push.(*push.Relay)
		var d store.Device
		if relay {
			id := push.GrantID(b.RelayGrant)
			if id == "" || b.Token != "" {
				return reject(http.StatusBadRequest, "valid relay_grant required")
			}
			if b.RelayKey != nil && *b.RelayKey != "" && push.ParseRelayKey(*b.RelayKey) == nil {
				return reject(http.StatusBadRequest, "relay_key must be 32 bytes, base64url")
			}
			d = store.Device{Token: "g_" + id, Platform: "ios", DeviceID: b.DeviceID, RelayGrant: b.RelayGrant, KeepKey: b.RelayKey == nil}
			if b.RelayKey != nil {
				d.RelayKey = *b.RelayKey
			}
		} else {
			if b.RelayGrant != "" {
				return reject(http.StatusBadRequest, "relay unavailable")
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
			d = store.Device{Token: b.Token, Platform: b.Platform, Env: b.Env, DeviceID: b.DeviceID}
		}
		d.Lang = b.Lang
		var err error
		if deviceID.MatchString(b.DeviceID) {
			err = s.store.SaveDevice(owner, d)
		} else { // first registration (or an older app): keep the id this token already has, else issue this phone's id for this server
			id := make([]byte, 16)
			rand.Read(id)
			d.DeviceID = hex.EncodeToString(id)
			b.DeviceID, err = s.store.SaveNewDevice(owner, d)
		}
		if errors.Is(err, store.ErrGrantRevoked) {
			return reject(http.StatusConflict, "revoked_grant")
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

	s.mux.HandleFunc("DELETE /api/devices/relay/{grantId}", s.api(func(w http.ResponseWriter, r *http.Request, owner string) error {
		id := r.PathValue("grantId")
		if !push.ValidGrantID(id) {
			return reject(http.StatusBadRequest, "invalid grant id")
		}
		if err := s.store.DeleteDevice(owner, "g_"+id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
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

func (s *Server) relayRevocationLoop(relay *push.Relay) {
	defer s.bg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		grants, err := s.store.RelayRevocations()
		if err != nil {
			log.Printf("push: could not read pending revocations")
		}
		for _, grant := range grants {
			if s.ctx.Err() != nil {
				return
			}
			err := relay.Revoke(s.ctx, grant)
			if err != nil {
				log.Printf("push relay: %v", err)
				if err := s.store.RetryRelayRevocation(grant, time.Hour); err != nil {
					log.Printf("push relay: could not schedule retry")
				}
				continue
			}
			if err := s.store.FinishRelayRevocation(grant); err != nil {
				log.Printf("push: could not record revocation")
			}
		}
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

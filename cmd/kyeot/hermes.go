package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	deckui "github.com/kyeotapp/kyeot/integrations/hermes/deck-ui"
	"github.com/kyeotapp/kyeot/internal/hermesbridge"
	"github.com/kyeotapp/kyeot/internal/server"
)

// startHermes finds this computer's Hermes profiles and tells the server. With KYEOT_HERMES=off (0, false, no) it does not look.
// If an agent id file exists (default: KYEOT_HERMES_AGENT_FILE, hermes-agent in the data folder by default; other profiles append .<profile>), consent is assumed and it connects at once. Otherwise it connects when the app's connect is tapped.
func startHermes(srv *server.Server, addr, dataDir string) {
	if isOff(getenv("HERMES")) {
		return
	}
	idPath := env("HERMES_AGENT_FILE", env("HERMES_TOKEN_FILE", filepath.Join(dataDir, "hermes-agent")))
	name := env("HERMES_NAME", "Hermes")
	var router *hermesbridge.UIRouter
	if ui := hermesbridge.FromEnv().UIAddr; ui != "" {
		router = hermesbridge.NewUIRouter(ui)
	}
	srv.SetLocalHermesList(func() []server.LocalHermes {
		var out []server.LocalHermes
		for _, p := range hermesbridge.Profiles() {
			out = append(out, localProfile(p, addr, idPath, name, router))
		}
		return out
	})
	if !slices.ContainsFunc(hermesbridge.Profiles(), func(p hermesbridge.Profile) bool { return p.HasKey }) {
		log.Print("Hermes adapter off: API_SERVER_KEY not found (environment, HERMES_HOME/.env, or the profile's .env)")
		return
	}
	consented, err := srv.ResumeLocalHermes()
	switch {
	case err != nil:
		log.Printf("Hermes adapter off: %v", err)
	case !consented:
		log.Print("Hermes found. It connects when you connect from the app")
	}
}

// localProfile turns one profile into the server's LocalHermes. The on-Mac screen address shares one router:
// default uses /ui/… (the deck-ui skill knows that address literally), other profiles use /h/<key>/ui/… and the skill is installed with that address.
func localProfile(p hermesbridge.Profile, addr, idPath, defaultName string, router *hermesbridge.UIRouter) server.LocalHermes {
	cfg := p.Config
	cfg.UIRouter = router
	l := server.LocalHermes{ID: p.ID, Name: defaultName, Label: p.Name, Model: p.Model, Gateway: p.Gateway, IDPath: idPath, NoUI: router == nil}
	if p.ID != "default" {
		l.Name, l.IDPath = p.Name, idPath+"."+p.ID
	}
	l.Find = func() (bool, bool) { return p.Found, p.HasKey }
	l.Probe = func(ctx context.Context) string {
		pr := probeHermes(ctx, cfg)
		if pr == "unreachable" && p.Gateway == "stopped" {
			return "gateway_off"
		}
		return pr
	}
	keyPath := l.IDPath + ".ui-key"
	l.Start = func(ctx context.Context, token string) { runHermes(ctx, addr, token, profileUI(cfg, p.ID, keyPath)) }
	return l
}

// profileUI adds a screen key to non-default profiles. If the key cannot be made, screen upload is turned off, so it never leaks to the default address.
func profileUI(cfg hermesbridge.Config, id, keyPath string) hermesbridge.Config {
	if id == "default" || cfg.UIRouter == nil {
		return cfg
	}
	cfg.UIProfile = true
	key, err := uiKey(keyPath)
	if err != nil {
		log.Printf("Hermes %s: could not create screen key, screen upload is off: %v", id, err)
		cfg.UIRouter, cfg.UIAddr, key = nil, "", ""
	}
	cfg.UIKey = key
	return cfg
}

// uiKey reads or creates the profile's screen address key and keeps it at 600.
func uiKey(path string) (string, error) {
	if raw, err := os.ReadFile(path); err == nil {
		if k := strings.TrimSpace(string(raw)); hermesbridge.UIKeyPattern.MatchString(k) {
			return k, nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	k := base64.RawURLEncoding.EncodeToString(buf)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return k, os.WriteFile(path, []byte(k+"\n"), 0o600)
}

// probeHermes checks whether the Hermes API is reachable and returns a problem code.
func probeHermes(ctx context.Context, cfg hermesbridge.Config) string {
	err := hermesbridge.Ping(ctx, cfg)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, hermesbridge.ErrBadKey):
		return "bad_key"
	default:
		log.Printf("Hermes unreachable: %v", err)
		return "unreachable"
	}
}

// runHermes connects Hermes on the same computer. The server measures sensors itself, so the bridge does not start them.
func runHermes(ctx context.Context, addr, token string, cfg hermesbridge.Config) {
	cfg.DeckURL = localURL(addr)
	cfg.AgentToken = token
	log.Printf("Hermes adapter: %s → %s", redact(cfg.HermesURL), cfg.DeckURL)
	if err := hermesbridge.New(skillWithAddress(cfg)).Run(ctx); err != nil && ctx.Err() == nil {
		log.Printf("Hermes adapter stopped: %v", err)
	}
}

// installSkill installs the deck-ui skill on Hermes that opens the screen address, written for that address (BRIDGE_UI_ADDR, default 7701). A copy whose content differs from
// this binary's is replaced whatever version it claims, so an edit by the agent cannot stay. A failure does not stop the conversation.
// A profile gets it in its own profile folder, with its own key address. The log never quotes the file.
// skillWithAddress ties the skill to the local address: it is installed only once the address is really open, written
// for the address that was opened, and when the address cannot be opened our copy is taken away, since it would send
// the agent to a port this process does not hold. With the address turned off (empty) nothing is installed or removed.
func skillWithAddress(cfg hermesbridge.Config) hermesbridge.Config {
	if cfg.UIAddr == "" {
		return cfg
	}
	home := cfg.HermesHome
	cfg.OnUIReady = func(addr string) {
		at := cfg
		at.UIAddr, at.OnUIReady, at.OnUIFailed = addr, nil, nil
		installSkill(at)
	}
	cfg.OnUIFailed = func(error) {
		if res, err := deckui.RemoveOurs(home); err != nil {
			log.Printf("could not remove the deck-ui skill: %v", err)
		} else if res == deckui.Removed {
			log.Printf("deck-ui skill removed: the local address could not be opened, and the skill would call it: %s", deckui.Path(home))
		}
	}
	return cfg
}

// skillHomes lists the Hermes folders (default and profiles) the skill may sit in. Under `go test` it is empty unless a
// test sets it: no test may reach the real Hermes folder.
var skillHomes = func() []string {
	if testing.Testing() {
		return nil
	}
	var homes []string
	for _, p := range hermesbridge.Profiles() {
		homes = append(homes, p.Config.HermesHome)
	}
	return homes
}

// takeBackSkill removes the skill this binary installed, on the way back to the previous binary. That binary keeps any
// installed skill with a version at or above its own, and ours may send the agent to routes it does not serve
// (/guide/<page>); with the file gone it installs its own. A copy that is not ours stays.
func takeBackSkill() {
	for _, home := range skillHomes() {
		if res, err := deckui.RemoveOurs(home); err != nil {
			log.Printf("update: could not remove the deck-ui skill: %v", err)
		} else if res == deckui.Removed {
			log.Printf("update: deck-ui skill removed so the previous version installs its own: %s", deckui.Path(home))
		}
	}
}

func installSkill(cfg hermesbridge.Config) {
	if cfg.UIAddr == "" {
		return
	}
	path := deckui.Path(cfg.HermesHome)
	switch res, err := deckui.InstallAt(cfg.HermesHome, cfg.UIAddr, cfg.UIKey); {
	case err != nil:
		log.Printf("could not install the deck-ui skill: %v", err)
	case res == deckui.Installed:
		log.Printf("deck-ui skill installed, version %s: %s", deckui.Version(deckui.Skill), path)
	case res == deckui.Updated:
		log.Printf("deck-ui skill replaced with version %s: the installed copy differed (an older version, or edited by hand or by the agent); what differed is kept beside it as .bak-<time>: %s", deckui.Version(deckui.Skill), path)
	case res == deckui.Irregular:
		log.Printf("deck-ui skill not installed: %s is not a regular file", path)
	case res == deckui.LinkedDir:
		log.Printf("deck-ui skill not installed: a folder on the way to %s is a link, and kyeot does not write through links", path)
	}
}

func isOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "false", "no":
		return true
	}
	return false
}

// latestURL is where the server reads the newest release number once a day. KYEOT_UPDATE_CHECK=off turns it off.
func latestURL() string {
	if isOff(getenv("UPDATE_CHECK")) {
		return ""
	}
	if u := testLatestURL(); u != "" {
		return u
	}
	return server.DefaultLatestURL
}

// notesURL is where release notes come from; only with the public release check.
func notesURL() string {
	if u := testNotesURL(); u != "" {
		return u
	}
	if latestURL() == server.DefaultLatestURL {
		return server.DefaultNotesURL
	}
	return ""
}

// sensorDir is the sensor (network and disk) record folder. With KYEOT_SENSORS=off (0, false, no) it is empty, so sensors stay off.
func sensorDir(dataDir string) string {
	if dataDir == "" || isOff(getenv("SENSORS")) {
		return ""
	}
	return filepath.Join(dataDir, "sensors")
}

// localURL turns the address the server listens on into one to call from the same computer. If listening everywhere, loopback.
func localURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// redact hides account info in an address.
func redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(주소 형식 오류)"
	}
	return u.Redacted()
}

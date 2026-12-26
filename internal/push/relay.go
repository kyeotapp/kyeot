package push

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var grantPattern = regexp.MustCompile(`^g_([A-Za-z0-9_-]{22})\.[A-Za-z0-9_-]{43}$`)
var grantIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

func GrantID(grant string) string {
	m := grantPattern.FindStringSubmatch(grant)
	if m == nil {
		return ""
	}
	return m[1]
}

func ValidGrantID(id string) bool { return grantIDPattern.MatchString(id) }

type Relay struct {
	address string
	Client  *http.Client
}

func NewRelay(address string) (*Relay, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1" || u.Hostname() == "localhost"))) {
		return nil, fmt.Errorf("push: invalid relay address")
	}
	return &Relay{address: strings.TrimSuffix(address, "/"), Client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (r *Relay) Address() string { return r.address }

func (r *Relay) Send(ctx context.Context, d Device, n Notice) error {
	if GrantID(d.Grant) == "" {
		return fmt.Errorf("push: invalid relay grant")
	}
	type data struct {
		Task   string `json:"task,omitempty"`
		Agent  string `json:"agent,omitempty"`
		Room   string `json:"room,omitempty"`
		Screen string `json:"screen,omitempty"`
		Note   string `json:"note,omitempty"`
	}
	type request struct {
		Kind string `json:"kind"`
		Data data   `json:"data"`
		Enc  string `json:"enc,omitempty"`
	}
	req := request{Kind: n.Kind, Data: data{Task: n.TaskID, Agent: n.AgentID, Room: n.RoomID, Screen: n.ScreenID, Note: n.NoteRef}, Enc: sealNotice(d, GrantID(d.Grant), n, time.Now())}
	body, _ := json.Marshal(req)
	status, err := r.request(ctx, http.MethodPost, "/v1/send", d.Grant, body)
	// A relay from before plan D refuses enc (400), or the body with it (413 at its 2 KiB cap): send the fixed text alone
	if err == nil && (status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge) && req.Enc != "" {
		req.Enc = ""
		body, _ = json.Marshal(req)
		status, err = r.request(ctx, http.MethodPost, "/v1/send", d.Grant, body)
	}
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusGone:
		return ErrBadToken
	default:
		return fmt.Errorf("push: relay status %d", status)
	}
}

func (r *Relay) Revoke(ctx context.Context, grant string) error {
	id := GrantID(grant)
	if id == "" {
		return fmt.Errorf("push: invalid relay grant")
	}
	status, err := r.request(ctx, http.MethodDelete, "/v1/grants/"+id, grant, nil)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusNoContent, http.StatusNotFound, http.StatusUnauthorized, http.StatusGone:
		return nil
	default:
		return fmt.Errorf("push: relay revoke status %d", status)
	}
}

func (r *Relay) request(ctx context.Context, method, path, grant string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, r.address+path, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("push: relay request failed")
	}
	req.Header.Set("Authorization", "Bearer "+grant)
	req.Header.Set("Content-Type", "application/json")
	res, err := r.Client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("push: relay connection failed")
	}
	defer res.Body.Close()
	return res.StatusCode, nil
}

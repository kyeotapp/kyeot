package server_test

import (
	"io"
	"os"
	"path/filepath"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/store"
)

type meName struct {
	ServerName    string `json:"serverName"`
	SuggestedName string `json:"suggestedName"`
	OwnerID       string `json:"ownerId"`
}

// Only the owner names the server; everyone connected reads the same name, and the public /version never carries it.
func TestServerNameOwnerOnlyAndShared(t *testing.T) {
	h := decktest.NewWith(t, func(o *server.Options) { o.Version = "0.1.17" })
	memberTok := invite(t, h, "Bob")
	adminTok := invite(t, h, "Carol")
	var admin meName
	h.APIAs(adminTok, "GET", "/api/me", nil, &admin)
	if s := h.API("PATCH", "/api/owners/"+admin.OwnerID, map[string]bool{"admin": true}, nil); s != http.StatusNoContent {
		t.Fatalf("admin: %d", s)
	}

	var me meName
	h.API("GET", "/api/me", nil, &me)
	if me.ServerName != "" || me.SuggestedName == "" {
		t.Fatalf("no name yet: the owner gets only a suggestion: %+v", me)
	}
	var other meName
	other = meName{}
	h.APIAs(memberTok, "GET", "/api/me", nil, &other)
	if other.SuggestedName != "" {
		t.Fatalf("a member must not see the computer name: %+v", other)
	}
	admin = meName{}
	h.APIAs(adminTok, "GET", "/api/me", nil, &admin)
	if admin.SuggestedName != "" {
		t.Fatalf("an admin must not see the computer name: %+v", admin)
	}

	for _, tok := range []string{memberTok, adminTok} {
		if s := h.APIAs(tok, "PUT", "/api/server/name", map[string]string{"name": "x"}, nil); s != http.StatusForbidden {
			t.Fatalf("non-owner rename: %d", s)
		}
	}

	watcher := h.ConnectClientAs(memberTok)
	if s := h.API("PUT", "/api/server/name", map[string]string{"name": "  집 맥미니  "}, nil); s != http.StatusNoContent && s != http.StatusOK {
		t.Fatalf("owner rename: %d", s)
	}
	h.WaitFor(watcher, "server name notice", func(m protocol.ClientMessage) bool { return m.Type == "server" })
	other = meName{}
	h.APIAs(memberTok, "GET", "/api/me", nil, &other)
	if other.ServerName != "집 맥미니" {
		t.Fatalf("member reads the trimmed name: %+v", other)
	}
	me = meName{}
	h.API("GET", "/api/me", nil, &me)
	if me.SuggestedName != "" {
		t.Fatalf("no suggestion once named: %+v", me)
	}
	if s := h.API("PUT", "/api/server/name", map[string]string{"name": "집 맥미니"}, nil); s != http.StatusOK {
		t.Fatalf("same name: %d", s)
	}
	h.Quiet(watcher, "no notice for the same name", 300*time.Millisecond, func(m protocol.ClientMessage) bool { return m.Type == "server" })

	res, err := http.Get(h.URL + "/version")
	if err == nil {
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if strings.Contains(string(b), "집 맥미니") || !strings.Contains(string(b), `"server.name"`) {
			t.Fatalf("/version: name must stay out, feature in: %s", b)
		}
	}

	if s := h.API("PUT", "/api/server/name", map[string]string{"name": strings.Repeat("가", 41)}, nil); s != http.StatusBadRequest {
		t.Fatalf("41 chars: %d", s)
	}
	if s := h.API("PUT", "/api/server/name", map[string]string{"name": "a\x07b"}, nil); s != http.StatusBadRequest {
		t.Fatalf("control char: %d", s)
	}
	if s := h.API("PUT", "/api/server/name", map[string]string{"name": ""}, nil); s != http.StatusNoContent && s != http.StatusOK {
		t.Fatalf("clear: %d", s)
	}
	other = meName{}
	h.APIAs(memberTok, "GET", "/api/me", nil, &other)
	if other.ServerName != "" {
		t.Fatalf("cleared: %+v", other)
	}
}

// After a handover the heir is the owner and names the server; the computer name is not suggested to them.
func TestServerNameAfterHandover(t *testing.T) {
	h, _, _ := handoverHarness(t)
	heirTok := invite(t, h, "Alice")
	var heir meName
	h.APIAs(heirTok, "GET", "/api/me", nil, &heir)
	if s := h.API("POST", "/api/owner/handover", map[string]string{"heirId": heir.OwnerID, "confirm": "지우기"}, nil); s != http.StatusNoContent {
		t.Fatalf("handover: %d", s)
	}
	heir = meName{}
	h.APIAs(heirTok, "GET", "/api/me", nil, &heir)
	if heir.SuggestedName != "" {
		t.Fatalf("not this owner's computer: no suggestion: %+v", heir)
	}
	if s := h.APIAs(heirTok, "PUT", "/api/server/name", map[string]string{"name": "Alice server"}, nil); s != http.StatusNoContent && s != http.StatusOK {
		t.Fatalf("heir rename: %d", s)
	}
	var me struct{ HandoverFrom, Host string }
	h.APIAs(heirTok, "GET", "/api/me", nil, &me)
	if me.HandoverFrom == "" || me.Host != "Alice server" {
		t.Fatalf("heir sees the server name, not the computer name: %+v", me)
	}
	var plan struct{ Host string }
	h.APIAs(heirTok, "GET", "/api/owner/leave", nil, &plan)
	if plan.Host != "Alice server" {
		t.Fatalf("leave plan host: %+v", plan)
	}
}

// An older default stored this computer's name as the owner's name; it becomes "소유자" on start. A name the owner chose stays.
func TestOwnerNameNotComputerName(t *testing.T) {
	host, _ := os.Hostname()
	if host == "" {
		t.Skip("no hostname")
	}
	for _, c := range []struct{ stored, want string }{{host, "소유자"}, {"준모", "준모"}} {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "kyeot.db")
		st, err := store.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.RenameOwner(st.HostOwner(), c.stored); err != nil {
			t.Fatal(err)
		}
		st.Close()
		h := decktest.NewWith(t, func(o *server.Options) { o.DBPath = dbPath })
		var me struct{ Name string }
		h.API("GET", "/api/me", nil, &me)
		if me.Name != c.want {
			t.Errorf("stored %q: name %q, want %q", c.stored, me.Name, c.want)
		}
		h.Close()
	}
}

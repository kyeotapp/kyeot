package server

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/kyeotapp/kyeot/internal/testlimit"
)

// switchSpy runs onSwitch just before the 101 response goes out.
type switchSpy struct {
	http.ResponseWriter
	onSwitch func()
}

func (w switchSpy) WriteHeader(code int) {
	if code == http.StatusSwitchingProtocols {
		w.onSwitch()
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w switchSpy) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.ResponseWriter.(http.Hijacker).Hijack()
}

// A screen that sees its socket open must already be on the hub, or it misses what is sent in between.
func TestScreenIsOnHubBeforeSocketOpens(t *testing.T) {
	srv := newLocal(t)
	registered := make(chan int, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.Handler().ServeHTTP(switchSpy{w, func() {
			srv.hub.mu.Lock()
			registered <- len(srv.hub.clients)
			srv.hub.mu.Unlock()
		}}, r)
	}))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/client?token=test-owner-token-0123456789", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if n := <-registered; n != 1 {
		t.Fatalf("screens on the hub at the 101 response: %d", n)
	}
}

// openLater serves one websocket and opens p on it; the returned conn is the other end.
func openLater(t *testing.T, p *peer) *websocket.Conn {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		p.open(c)
		<-p.ctx.Done()
	}))
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func TestPeerDeliversWhatWasQueuedBeforeOpen(t *testing.T) {
	p := newPeer(context.Background())
	t.Cleanup(p.cancel)
	p.sendRaw([]byte(`"first"`))
	p.sendRaw([]byte(`"second"`))
	conn := openLater(t, p)
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()
	for _, want := range []string{`"first"`, `"second"`} {
		_, got, err := conn.Read(ctx)
		if err != nil || string(got) != want {
			t.Fatalf("got %q %v, want %q", got, err, want)
		}
	}
}

func TestPeerClosedBeforeOpenClosesWithItsCode(t *testing.T) {
	p := newPeer(context.Background())
	t.Cleanup(p.cancel)
	p.close(4003, "owner revoked")
	closedWith(t, openLater(t, p), 4003)
}

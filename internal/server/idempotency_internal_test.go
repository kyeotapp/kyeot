package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func idemServer(t *testing.T) *Server {
	t.Helper()
	srv, err := New(Options{DBPath: ":memory:", OwnerToken: "test-owner-token-0123456789", UploadDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	return srv
}

func idemCall(s *Server, owner, key string, run func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/x", strings.NewReader(`{"a":1}`))
	req.Header.Set(idemHeader, key)
	w := httptest.NewRecorder()
	s.once(w, req, owner, run)
	return w
}

func TestIdempotencyWhileRunning(t *testing.T) {
	s := idemServer(t)
	release, started := make(chan struct{}), make(chan struct{})
	var runs atomic.Int32
	run := func(w http.ResponseWriter, r *http.Request) {
		if runs.Add(1) == 1 {
			close(started)
			<-release
		}
		writeJSON(w, http.StatusCreated, map[string]string{"id": "t1"})
	}
	done := make(chan *httptest.ResponseRecorder)
	go func() { done <- idemCall(s, "me", "k", run) }()
	<-started
	if w := idemCall(s, "me", "k", run); w.Code != http.StatusConflict || w.Header().Get("Retry-After") == "" {
		t.Fatalf("while running: %d, want 409 with Retry-After", w.Code)
	}
	close(release)
	first := <-done
	after := idemCall(s, "me", "k", run)
	if first.Code != http.StatusCreated || after.Code != http.StatusCreated || after.Header().Get(idemReplayed) != "true" || !bytes.Equal(first.Body.Bytes(), after.Body.Bytes()) {
		t.Fatalf("after: %d %q", after.Code, after.Body)
	}
	if n := runs.Load(); n != 1 {
		t.Fatalf("runs: %d, want 1", n)
	}
}

func TestIdempotencyServerErrorRunsAgain(t *testing.T) {
	s := idemServer(t)
	var runs atomic.Int32
	run := func(w http.ResponseWriter, r *http.Request) {
		if runs.Add(1) == 1 {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "1"})
	}
	idemCall(s, "me", "k", run)
	if w := idemCall(s, "me", "k", run); w.Code != http.StatusOK || runs.Load() != 2 {
		t.Fatalf("after a 5xx the key must run again: %d runs=%d", w.Code, runs.Load())
	}
}

func TestIdempotencyPanicRunsAgain(t *testing.T) {
	s := idemServer(t)
	func() {
		defer func() { recover() }()
		idemCall(s, "me", "k", func(http.ResponseWriter, *http.Request) { panic("boom") })
	}()
	if w := idemCall(s, "me", "k", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }); w.Code != http.StatusNoContent {
		t.Fatalf("after a panic: %d", w.Code)
	}
}

func TestIdempotencyLargeReplyNotRepeated(t *testing.T) {
	s := idemServer(t)
	var runs atomic.Int32
	run := func(w http.ResponseWriter, r *http.Request) {
		runs.Add(1)
		w.Write(bytes.Repeat([]byte("x"), idemMaxReply+1))
	}
	idemCall(s, "me", "k", run)
	if w := idemCall(s, "me", "k", run); w.Code != http.StatusConflict || runs.Load() != 1 {
		t.Fatalf("large reply: %d runs=%d", w.Code, runs.Load())
	}
}

func TestIdempotencyRunSeesBody(t *testing.T) {
	s := idemServer(t)
	var got string
	idemCall(s, "me", "k", func(w http.ResponseWriter, r *http.Request) {
		b := new(bytes.Buffer)
		b.ReadFrom(r.Body)
		got = b.String()
	})
	if got != `{"a":1}` {
		t.Fatalf("handler body: %q", got)
	}
}

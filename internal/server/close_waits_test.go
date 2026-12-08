package server_test

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/server"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

// While closing, the DB is not closed until in-flight requests (uploads) finish. New requests after that get 503.
func TestCloseWaitsForRunningRequests(t *testing.T) {
	uploads := t.TempDir()
	h := decktest.NewWith(t, func(o *server.Options) { o.DBPath, o.UploadDir = filepath.Join(t.TempDir(), "k.db"), uploads })
	pr, pw := io.Pipe()
	got := make(chan int, 1)
	go func() {
		req, _ := http.NewRequest("POST", h.URL+"/api/uploads?name=a", pr)
		req.Header.Set("Authorization", "Bearer "+decktest.OwnerToken)
		req.Header.Set("Content-Type", "text/plain")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			got <- 0
			return
		}
		res.Body.Close()
		got <- res.StatusCode
	}()
	pw.Write([]byte("first part"))
	for deadline := time.Now().Add(testlimit.Wait); !partWritten(uploads); time.Sleep(10 * time.Millisecond) { // the handler is copying the body
		if time.Now().After(deadline) {
			t.Fatal("the upload never reached the handler")
		}
	}
	closed := make(chan struct{})
	go func() { h.Close(); close(closed) }()
	time.Sleep(300 * time.Millisecond)
	select {
	case <-closed:
		t.Fatal("closed without waiting for the in-flight request")
	default:
	}
	pw.Write([]byte(strings.Repeat("b", 10)))
	pw.Close()
	if code := <-got; code != http.StatusCreated {
		t.Fatalf("upload finished while closing: %d", code)
	}
	select {
	case <-closed:
	case <-time.After(testlimit.Wait):
		t.Fatal("the request finished but the server did not close")
	}
}

func partWritten(dir string) bool {
	parts, _ := filepath.Glob(filepath.Join(dir, ".part-*"))
	for _, p := range parts {
		if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
			return true
		}
	}
	return false
}

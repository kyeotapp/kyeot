package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/kyeotapp/kyeot/internal/store"
)

const (
	idemHeader   = "Idempotency-Key"
	idemReplayed = "Idempotent-Replayed"
	idemKeep     = 24 * time.Hour
	idemMaxKey   = 255
	idemMaxBody  = maxUpload + 1<<20 // request bodies hashed in memory
	idemMaxReply = 1 << 20           // larger responses are not kept
	idemPerOwner = 1000              // newest finished keys kept per person
	idemOwnerMax = 32 << 20          // and at most this many response bytes per person
)

// idemOK is a key of 1–255 visible ASCII characters.
func idemOK(key string) bool {
	if key == "" || len(key) > idemMaxKey {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 0x21 || key[i] > 0x7e {
			return false
		}
	}
	return true
}

type idemKey struct{}

// idemClaimOf is the Idempotency-Key claim r runs under, or nil. A write passes it to the store to settle the key in its own transaction.
func idemClaimOf(r *http.Request) *store.IdemClaim {
	c, _ := r.Context().Value(idemKey{}).(*store.IdemClaim)
	return c
}

// recorder passes the response through and keeps a copy up to idemMaxReply.
type recorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
	over   bool
	secret bool
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// noKeep marks a response that carries a token or code: only its status is kept, a repeat gets 409 request already done.
func noKeep(w http.ResponseWriter) {
	if r, ok := w.(*recorder); ok {
		r.secret = true
	}
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if !r.over && r.body.Len()+len(b) <= idemMaxReply {
		r.body.Write(b)
	} else {
		r.over = true
	}
	return r.ResponseWriter.Write(b)
}

// once runs a write request at most once per owner and Idempotency-Key.
// No key: runs as before. Same key again: the kept response. Still running: 409. Other method, path or body: 422.
// 5xx is not kept, so the same key can try again.
func (s *Server) once(w http.ResponseWriter, r *http.Request, owner string, run func(http.ResponseWriter, *http.Request)) {
	key := r.Header.Get(idemHeader)
	if key == "" || r.Method == http.MethodGet || r.Method == http.MethodHead {
		run(w, r)
		return
	}
	if !idemOK(key) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid " + idemHeader})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, idemMaxBody))
	if tooBig := (*http.MaxBytesError)(nil); errors.As(err, &tooBig) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "body too large"})
		return
	} else if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unreadable body"})
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	h := sha256.New()
	io.WriteString(h, r.Method+" "+r.URL.RequestURI()+"\n")
	h.Write(body)
	hash := hex.EncodeToString(h.Sum(nil))

	now := time.Now()
	prev, err := s.store.ClaimIdem(owner, key, hash, now.Unix(), now.Add(-idemKeep).Unix())
	if err != nil {
		log.Printf("%s %s: idempotency: %v", r.Method, r.URL.Path, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	switch {
	case prev == nil:
	case prev.Hash != hash:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": idemHeader + " reused for a different request"})
		return
	case !prev.Done:
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusConflict, map[string]string{"error": "request in progress"})
		return
	case prev.Status == 0: // done, but the response was too large or secret to keep
		w.Header().Set(idemReplayed, "true")
		writeJSON(w, http.StatusConflict, map[string]string{"error": "request already done"})
		return
	default:
		w.Header().Set(idemReplayed, "true")
		if prev.ContentType != "" {
			w.Header().Set("Content-Type", prev.ContentType)
		}
		w.WriteHeader(prev.Status)
		w.Write(prev.Body)
		return
	}

	rec := &recorder{ResponseWriter: w}
	kept := false
	defer func() {
		if !kept { // 5xx or a panic: let the same key run again
			if err := s.store.ReleaseIdem(owner, key, now.Unix()); err != nil {
				log.Printf("idempotency release: %v", err)
			}
		}
	}()
	run(rec, r.WithContext(context.WithValue(r.Context(), idemKey{}, &store.IdemClaim{Owner: owner, Key: key, At: now.Unix()})))
	status := cmpStatus(rec.status)
	if status >= 500 {
		return
	}
	var reply []byte
	if rec.over || rec.secret || signedIn(rec.body.Bytes()) {
		status = 0
	} else {
		reply = rec.body.Bytes()
	}
	kept = true // if keeping fails, the claim stays unfinished (409) rather than run twice
	if err := s.store.FinishIdem(owner, key, now.Unix(), status, w.Header().Get("Content-Type"), reply); err != nil {
		log.Printf("idempotency finish: %v", err)
	}
}

// signedIn reports a signed attachment address in a reply, as written or JSON-escaped.
func signedIn(b []byte) bool {
	return bytes.Contains(b, []byte(signedMark)) || bytes.Contains(b, []byte(`\u0026`+signedMark[1:]))
}

func cmpStatus(s int) int {
	if s == 0 {
		return http.StatusOK
	}
	return s
}

func (s *Server) pruneIdem(now time.Time) {
	if err := s.store.PruneIdem(now.Add(-idemKeep).Unix(), false); err != nil {
		log.Printf("idempotency prune: %v", err)
	}
	if err := s.store.TrimIdem(idemPerOwner, idemOwnerMax); err != nil {
		log.Printf("idempotency trim: %v", err)
	}
}

package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// DefaultNotesURL is one release's public page in the GitHub API; %s is the version.
const DefaultNotesURL = "https://api.github.com/repos/kyeotapp/kyeot/releases/tags/v%s"

// DefaultLatestURL is the public release file holding the newest version number.
const DefaultLatestURL = "https://github.com/kyeotapp/kyeot/releases/latest/download/VERSION"

const (
	latestEvery   = 24 * time.Hour
	latestTimeout = 15 * time.Second
	latestMax     = 64 // bytes; a version number is far shorter
)

// latestClient sends no cookies and refuses redirects that leave https.
func latestClient(base *http.Client) *http.Client {
	c := &http.Client{Timeout: latestTimeout}
	if base != nil {
		c.Transport = base.Transport
	}
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" {
			return errors.New("redirect to non-https")
		}
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return nil
	}
	return c
}

// latestLoop checks once right after start and then every LatestEvery. Failures only log one line.
func (s *Server) latestLoop() {
	defer s.bg.Done()
	every := s.opts.LatestEvery
	if every <= 0 {
		every = latestEvery
	}
	client := latestClient(s.opts.LatestClient)
	for {
		if !s.closed.Load() { // a server closed while running stays quiet
			s.checkLatestWith(s.ctx, client)
			if s.ctx.Err() != nil {
				return
			}
		}
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// checkLatest reads the newest release now (the owner's "check now").
func (s *Server) checkLatest(ctx context.Context) {
	s.checkLatestWith(ctx, latestClient(s.opts.LatestClient))
}

// checkLatestWith stores the newest version and, when it changed, that version's release notes.
func (s *Server) checkLatestWith(ctx context.Context, client *http.Client) {
	v, err := fetchLatest(ctx, client, s.opts.LatestURL, s.opts.Version)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("update check failed: %v", err)
		}
		return
	}
	s.latestAt.Store(time.Now().UnixMilli())
	if old := s.latest.Load(); old != nil && *old == v && (s.notes.Load() != nil || s.opts.NotesURL == "") {
		return
	}
	if old := s.latest.Load(); old == nil || *old != v {
		s.latest.Store(&v)
		s.notes.Store(nil)
		s.notesLang.Store(nil)
	}
	if s.opts.NotesURL == "" {
		return
	}
	notes, byLang, err := fetchNotes(ctx, client, s.opts.NotesURL, v, s.opts.Version)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("release notes: %v", err)
		}
		return
	}
	if p := s.latest.Load(); p != nil && *p == v { // a newer check may have won meanwhile
		s.notes.Store(&notes)
		if byLang != nil {
			s.notesLang.Store(&byLang)
		}
	}
}

// fetchLatest GETs the VERSION file. Only a User-Agent with our version is sent.
func fetchLatest(ctx context.Context, client *http.Client, url, current string) (string, error) {
	if !strings.HasPrefix(url, "https://") {
		return "", errors.New("not https")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "kyeot/"+current)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, latestMax+1))
	if err != nil {
		return "", err
	}
	if len(b) > latestMax {
		return "", errors.New("response too large")
	}
	v := strings.TrimSpace(string(b))
	if !releaseVersion.MatchString(v) {
		return "", errors.New("not a version number")
	}
	return v, nil
}

// latestVersion is the newest released version seen, or "" if unknown.
func (s *Server) latestVersion() string {
	if p := s.latest.Load(); p != nil {
		return *p
	}
	return ""
}

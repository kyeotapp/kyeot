package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/kyeotapp/kyeot/internal/releasenotes"
)

const releaseListMax = 4 << 20 // bytes; about 13 KB a release, 100 releases a page

// releaseNote is what one release says it changed. Both note fields are empty for a release without notes.
// The key is release, not version: scripts may look for the first "version" in the /version body.
type releaseNote struct {
	Release string              `json:"release"`
	Notes   []string            `json:"notes,omitempty"`
	ByLang  map[string][]string `json:"notesByLang,omitempty"`
}

// fetchReleaseNotes GETs the release list once and returns latest and every release between current and latest, newest first.
// Fails when latest is not in the list, so the next check tries again.
func fetchReleaseNotes(ctx context.Context, client *http.Client, url, latest, current string) ([]releaseNote, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, errors.New("not https")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "kyeot/"+current)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var list []struct {
		Tag        string `json:"tag_name"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, releaseListMax)).Decode(&list); err != nil {
		return nil, err
	}
	var out []releaseNote
	for _, r := range list {
		v, ok := strings.CutPrefix(r.Tag, "v")
		if !ok || !releaseVersion.MatchString(v) || r.Draft || r.Prerelease {
			continue
		}
		if v == latest || (versionLess(current, v) && versionLess(v, latest)) {
			out = append(out, releaseNote{Release: v, Notes: releasenotes.List(r.Body), ByLang: releasenotes.ByLang(r.Body)})
		}
	}
	slices.SortFunc(out, func(a, b releaseNote) int { // the list is in creation order
		if versionLess(a.Release, b.Release) {
			return 1
		}
		return -1
	})
	if len(out) == 0 || out[0].Release != latest {
		return nil, fmt.Errorf("v%s is not in the release list", latest)
	}
	return out, nil
}

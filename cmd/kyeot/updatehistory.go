package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/kyeotapp/kyeot/internal/server"
)

const (
	updateHistoryFile = "update-history.json"
	historyKeep       = 10
)

// updateHistory is shared by every future version: keep field meanings while V stays 1.
type updateHistory struct {
	V       int                   `json:"v"`
	Seen    string                `json:"seen"`    // release version that last started on this data
	Entries []server.UpdateRecord `json:"entries"` // finished updates, newest first
}

func readHistory(dir string) updateHistory {
	b, err := os.ReadFile(filepath.Join(dir, updateHistoryFile))
	var h updateHistory
	if err != nil || json.Unmarshal(b, &h) != nil || h.V != 1 {
		return updateHistory{V: 1}
	}
	return h
}

func writeHistory(dir string, h updateHistory) error {
	h.V = 1
	if len(h.Entries) > historyKeep {
		h.Entries = h.Entries[:historyKeep]
	}
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return writeDurable(filepath.Join(dir, updateHistoryFile), b, 0o600)
}

// addHistory puts a finished update first; the same update written again replaces its entry.
func addHistory(dir string, r server.UpdateRecord) error {
	if r.EndAt == 0 {
		r.EndAt = time.Now().UnixMilli()
	}
	h := readHistory(dir)
	if len(h.Entries) > 0 && r.At != 0 && h.Entries[0].At == r.At && h.Entries[0].To == r.To {
		h.Entries[0] = r
	} else {
		h.Entries = append([]server.UpdateRecord{r}, h.Entries...)
	}
	return writeHistory(dir, h)
}

// noteServing records an upgrade made outside the app (kyeot update, the install script) on the first start of the new version.
func noteServing(dir, current string) error {
	if !semver.MatchString(current) {
		return nil
	}
	h := readHistory(dir)
	if h.Seen == current {
		return nil
	}
	if semver.MatchString(h.Seen) && versionLess(h.Seen, current) && (len(h.Entries) == 0 || h.Entries[0].State != "done" || h.Entries[0].To != current) {
		h.Entries = append([]server.UpdateRecord{{State: "done", From: h.Seen, To: current, EndAt: time.Now().UnixMilli()}}, h.Entries...)
	}
	h.Seen = current
	return writeHistory(dir, h)
}

func recordOf(st *updateState) server.UpdateRecord {
	return server.UpdateRecord{State: st.State, From: st.From, To: st.To, Error: st.Error, At: st.At, EndAt: st.EndAt}
}

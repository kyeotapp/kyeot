package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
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
	Seen    string                `json:"seen"`           // release version that last started on this data
	Entries []server.UpdateRecord `json:"entries"`        // finished updates, newest first
	Done    *server.UpdateRecord  `json:"done,omitempty"` // the last done update, kept when failures push it out of entries
}

// histMu: one read-modify-write of the history file at a time in this process.
var histMu sync.Mutex

// readHistory gives an empty history for a missing or broken file. ok is false for a file a newer version wrote: read it, never overwrite it.
func readHistory(dir string) (h updateHistory, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, updateHistoryFile))
	if err != nil || json.Unmarshal(b, &h) != nil || h.V < 1 {
		return updateHistory{V: 1}, true
	}
	return h, h.V == 1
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
	histMu.Lock()
	defer histMu.Unlock()
	h, ok := readHistory(dir)
	if !ok {
		return nil
	}
	if r.State == "done" {
		h.Done = &r
	}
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
	histMu.Lock()
	defer histMu.Unlock()
	h, ok := readHistory(dir)
	if !ok || h.Seen == current {
		return nil
	}
	if semver.MatchString(h.Seen) && versionLess(h.Seen, current) && (len(h.Entries) == 0 || h.Entries[0].State != "done" || h.Entries[0].To != current) {
		r := server.UpdateRecord{State: "done", From: h.Seen, To: current, EndAt: time.Now().UnixMilli()}
		h.Entries = append([]server.UpdateRecord{r}, h.Entries...)
		h.Done = &r
	}
	h.Seen = current
	return writeHistory(dir, h)
}

func recordOf(st *updateState) server.UpdateRecord {
	return server.UpdateRecord{State: st.State, From: st.From, To: st.To, Error: st.Error, At: st.At, EndAt: st.EndAt}
}

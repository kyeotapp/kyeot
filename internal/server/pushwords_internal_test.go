package server

import (
	"testing"

	"github.com/kyeotapp/kyeot/internal/store"
)

func TestEveryReportReasonHasWords(t *testing.T) {
	for _, r := range store.ReportReasons {
		if w := reportReason[r]; w.ko == "" || w.en == "" {
			t.Errorf("%s: %+v", r, w)
		}
	}
}

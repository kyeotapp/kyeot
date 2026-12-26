package server

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// Every value an ack can carry in guide must be a page or a card an agent can read.
func TestAckGuidesExist(t *testing.T) {
	for _, page := range ackGuidePages {
		if _, ok := guide.Source(page); !ok {
			t.Errorf("ui.ack can say guide %q, but internal/guide/pages/%s.md does not exist. Write the page or change the constant in ackguide.go", page, page)
		}
	}
	for typ, page := range rejectedGuide {
		if !slices.Contains(ackGuidePages, page) {
			t.Errorf("rejectedGuide[%q] = %q is not in ackGuidePages", typ, page)
		}
	}
	for _, topic := range []string{uicatalog.TopicLinks, uicatalog.TopicNotes, uicatalog.TopicRefresh} {
		if !slices.Contains(ackGuidePages, topic) {
			t.Errorf("uicatalog marks errors with topic %q, which is not in ackGuidePages", topic)
		}
	}
	for _, name := range guide.Components(servedCatalog) {
		if _, err := guide.ComponentCard(servedCatalog, name, guide.WS); err != nil {
			t.Errorf("ui.ack can say guide %q, but that card does not render: %v", uicatalog.ComponentTopic(name), err)
		}
	}
}

// A new ui.*, data.* or note.* message gets its own page for rejections, or falls back to replies knowingly.
func TestEveryAckedMessageHasARejectionGuide(t *testing.T) {
	for _, typ := range protocol.AgentTypes() {
		acked := (strings.HasPrefix(typ, "ui.") || strings.HasPrefix(typ, "data.") || strings.HasPrefix(typ, "note.")) && typ != "ui.list"
		if _, ok := rejectedGuide[typ]; acked && !ok {
			t.Errorf("%s has no line in rejectedGuide (ackguide.go)", typ)
		}
	}
	if got := guideForRejection("ui.put", errors.New("x")); got != guideReplies {
		t.Errorf("an unmarked rejection goes to %q, want replies", got)
	}
	if got := guideForRejection("ui.remove", rejectTo(guidePlace, 400, "x")); got != guidePlace {
		t.Errorf("a marked rejection keeps its page, got %q", got)
	}
}

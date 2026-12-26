package server

import (
	"cmp"
	"errors"
	"strings"

	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// The guide field of ui.ack names the page an agent should read after a rejection or a note (GET /guide/<value>).
// Values come only from these constants, the topics uicatalog marks its errors with, and component names of the catalog;
// TestAckGuidesExist checks that each one is a real page or card.
const (
	guideCheckScreen = "check-screen"
	guideData        = "data"
	guideFindNote    = "find-note"
	guideLinks       = uicatalog.TopicLinks
	guideNotes       = uicatalog.TopicNotes
	guideParts       = "parts"
	guidePlace       = "place"
	guideRefresh     = uicatalog.TopicRefresh
	guideRemove      = "remove"
	guideReplies     = "replies"
	guideTemplates   = "templates"
	guideVersions    = "versions"
)

// ackGuidePages is every page name an ack can carry.
var ackGuidePages = []string{guideCheckScreen, guideData, guideFindNote, guideLinks, guideNotes, guideParts, guidePlace, guideRefresh, guideRemove, guideReplies, guideTemplates, guideVersions}

// rejectedGuide is the page for a rejected message of each type when the rejection itself names none.
var rejectedGuide = map[string]string{
	"ui.put":         guideReplies,
	"ui.template":    guideTemplates,
	"ui.remove":      guideRemove,
	"ui.layout":      guidePlace,
	"ui.versions":    guideVersions,
	"ui.view":        guideCheckScreen,
	"ui.revert":      guideVersions,
	"ui.part.put":    guideParts,
	"ui.part.remove": guideRemove,
	"data.put":       guideData,
	"data.remove":    guideRemove,
	"note.add":       guideNotes,
	"note.find":      guideFindNote,
}

// rejectTo is reject with the guide page that explains the refusal. An empty page leaves the choice to the message type.
func rejectTo(page string, status int, msg string) error {
	return &ActionError{Status: status, Msg: msg, Guide: page}
}

// rejectSpec refuses a spec or part with the validator's reason and the page its error is marked with.
func rejectSpec(status int, err error) error {
	return rejectTo(uicatalog.Topic(err), status, err.Error())
}

// guideForRejection picks the page for a rejected ui.*, data.* or note.* message.
func guideForRejection(typ string, err error) string {
	var ae *ActionError
	if errors.As(err, &ae) && ae.Guide != "" {
		return ae.Guide
	}
	return cmp.Or(rejectedGuide[typ], guideReplies)
}

// hintRank orders the pages a note can point to: one ack names one page, so the note that leaves something broken wins
// over the one that only reports where a screen went.
func hintRank(page string) int {
	switch {
	case strings.HasPrefix(page, "component/"):
		return 5
	case page == guideData:
		return 4
	case page == guideCheckScreen: // a preview: looking at it also tells what the refresh note would
		return 3
	case page == guideRefresh:
		return 2
	case page == "":
		return 0
	}
	return 1
}

// hint records the page for a note of the message being handled. The caller holds h.mu; agentUI clears it per message.
func (h *hub) hint(page string) {
	if hintRank(page) > hintRank(h.ackHint) {
		h.ackHint = page
	}
}

// hintIf is hint when notes holds one.
func (h *hub) hintIf(page string, notes ...string) {
	for _, n := range notes {
		if n != "" {
			h.hint(page)
			return
		}
	}
}

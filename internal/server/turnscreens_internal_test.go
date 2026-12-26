package server

import (
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// A new ui.* or data.* type has to say whether it makes or changes a screen, or its result would have no link in the conversation.
func TestEveryUIMessageIsSorted(t *testing.T) {
	n := 0
	for _, typ := range protocol.AgentTypes() {
		if !strings.HasPrefix(typ, "ui.") && !strings.HasPrefix(typ, "data.") {
			continue
		}
		n++
		if _, _, sorted := touchedScreens(protocol.AgentMessage{Type: typ}, "x", nil); !sorted {
			t.Errorf("%s is not sorted in touchedScreens", typ)
		}
	}
	if n < 11 {
		t.Fatalf("only %d ui and data types", n)
	}
}

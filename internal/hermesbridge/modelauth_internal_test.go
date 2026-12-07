package hermesbridge

import (
	"testing"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

// With no connection the latest model status waits for reconnect, once; a check answer is not kept.
func TestModelAuthQueuesLatestUntilReconnect(t *testing.T) {
	b := New(Config{})
	b.send(protocol.AgentMessage{Type: "model.auth", Result: "failed"})
	b.send(protocol.AgentMessage{Type: "model.auth", Result: "ok"})
	b.send(protocol.AgentMessage{Type: "model.auth", Req: "r1", Result: "failed"})
	var queued []protocol.AgentMessage
	for _, m := range b.pending {
		if m.Type == "model.auth" {
			queued = append(queued, m)
		}
	}
	if len(queued) != 1 || queued[0].Result != "ok" || queued[0].Req != "" {
		t.Fatalf("queued model status: %+v", queued)
	}
}

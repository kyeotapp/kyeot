package hermesbridge

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

func modelAuthError(text string) bool {
	text = strings.ToLower(text)
	return strings.Contains(text, "invalid x-api-key") ||
		(strings.Contains(text, "401") && (strings.Contains(text, "api key") || strings.Contains(text, "authentication_error")))
}

func (b *Bridge) checkModel(ctx context.Context, req string) {
	result := b.hermes.modelCheck(ctx)
	b.send(protocol.AgentMessage{Type: "model.auth", Req: req, Result: result})
}

func (h *hermes) modelCheck(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	var reply struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	err := h.post(ctx, "/v1/chat/completions", map[string]any{
		"messages": []map[string]string{{"role": "user", "content": "Connectivity check. Reply with OK only. Do not use any tools."}},
	}, &reply)
	result := "unknown"
	var status *statusError
	if errors.As(err, &status) && modelAuthError(status.body) {
		result = "failed"
	} else if err == nil && len(reply.Choices) > 0 {
		content := strings.TrimSpace(reply.Choices[0].Message.Content)
		if modelAuthError(content) {
			result = "failed"
		} else if strings.EqualFold(content, "OK") {
			result = "ok"
		}
	}
	return result
}

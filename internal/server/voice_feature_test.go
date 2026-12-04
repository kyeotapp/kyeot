package server_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/server"
)

func TestVoiceOffListedOnlyWithoutModel(t *testing.T) {
	off := decktest.NewWith(t, func(o *server.Options) { o.Version = "0.0.1" })
	var v struct{ Features []string }
	off.API("GET", "/version", nil, &v)
	if !slices.Contains(v.Features, server.FeatureVoiceOff) {
		t.Fatalf("no whisper model: want %s in %v", server.FeatureVoiceOff, v.Features)
	}
	if code := off.API("POST", "/api/transcribe", nil, nil); code != http.StatusNotImplemented {
		t.Fatalf("transcribe without model: %d", code)
	}

	on := decktest.NewWith(t, func(o *server.Options) { o.Version = "0.0.1"; o.WhisperModel = "/nonexistent/model.bin" })
	v.Features = nil
	on.API("GET", "/version", nil, &v)
	if slices.Contains(v.Features, server.FeatureVoiceOff) {
		t.Fatalf("with a model: %s must not be listed: %v", server.FeatureVoiceOff, v.Features)
	}
}

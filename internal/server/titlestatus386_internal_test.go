package server

import (
	"slices"
	"testing"
)

// The app and agents tell a server that keeps list emptyTitleOnly and titleStatus by this name
func TestFeaturesNameTitleStatus(t *testing.T) {
	if !slices.Contains(Features, "ui.titleStatus") {
		t.Fatal("Features has no ui.titleStatus")
	}
}

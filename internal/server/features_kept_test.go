package server_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/server"
)

// Old apps look for these names, so Features may only grow. Append new names to testdata/features.txt.
func TestFeaturesKeepEveryName(t *testing.T) {
	raw, err := os.ReadFile("testdata/features.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range strings.Fields(string(raw)) {
		if !slices.Contains(server.Features, name) {
			t.Errorf("Features lost %q; names are never removed", name)
		}
	}
	for _, name := range server.Features {
		if !strings.Contains("\n"+string(raw), "\n"+name+"\n") {
			t.Errorf("Features has %q but testdata/features.txt does not; append it", name)
		}
	}
}

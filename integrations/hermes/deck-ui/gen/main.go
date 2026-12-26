// Command gen rewrites SKILL.md from the pages (deckui.Generated). Run it with `go generate ./integrations/hermes/deck-ui`
// after the start page, the preamble or the bridge dialect changes; then add the new hash to bodyHashes in deckui_test.go.
package main

import (
	"fmt"
	"os"

	deckui "github.com/kyeotapp/kyeot/integrations/hermes/deck-ui"
)

func main() {
	out := "SKILL.md"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	skill, err := deckui.Generated()
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not build SKILL.md:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(out, skill, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

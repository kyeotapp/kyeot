// Command installskill installs the deck-ui skill into a Hermes folder with the same rule the adapter uses (deckui.Install):
// a missing copy is installed, a copy whose content differs is replaced after a .bak-<time> backup, and a linked file or folder is left alone.
// It is run by scripts/install-hermes-skill.sh.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	deckui "github.com/kyeotapp/kyeot/integrations/hermes/deck-ui"
)

func main() {
	home := os.Getenv("HERMES_HOME")
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		home = filepath.Join(h, ".hermes")
	}
	res, err := deckui.InstallAt(home, os.Getenv("BRIDGE_UI_ADDR"), "") // the address the bridge will listen on; empty is the default
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not install the deck-ui skill:", err)
		os.Exit(1)
	}
	fmt.Printf("%s: %s (version %s)\n", res, deckui.Path(home), deckui.Version(deckui.Skill))
}

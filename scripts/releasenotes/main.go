// Command releasenotes checks the notes file of a release before scripts/release-build.sh builds it.
package main

import (
	"fmt"
	"os"

	"github.com/kyeotapp/kyeot/internal/releasenotes"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./scripts/releasenotes release-notes/<version>.md")
		os.Exit(2)
	}
	body, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "no release notes: %v\nWrite what people will notice under \"## Changes\" (English) and \"## 바뀐 점\" (Korean), 1 to 5 list lines each.\n", err)
		os.Exit(1)
	}
	problems := releasenotes.Check(string(body))
	for _, p := range problems {
		fmt.Fprintf(os.Stderr, "%s: %s\n", os.Args[1], p)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
}

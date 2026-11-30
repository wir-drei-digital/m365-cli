// Command m365 is the CLI entry point: it hands the arguments to the cli
// package and turns its result into the exit code.
package main

import (
	"os"
	// Timezone data for systems without it (Windows), so the configured
	// timezone always resolves.
	_ "time/tzdata"

	"github.com/wir-drei-digital/m365-cli/internal/cli"
)

func main() { os.Exit(cli.Execute(os.Args[1:])) }

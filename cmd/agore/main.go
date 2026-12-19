// Command agore is the unified CLI and plugin manager for the Agore toolchain.
package main

import (
	"os"

	"github.com/agore-dev/agore/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}

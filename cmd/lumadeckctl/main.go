// Command lumadeckctl controls lumadeckd from the command line.
package main

import (
	"os"

	"github.com/atamanahmet/lumadeck-hifi/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv))
}

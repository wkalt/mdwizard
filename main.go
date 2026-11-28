// mdwizard is a local markdown editor with comment threads, for working on
// documents with an agent.
package main

import (
	"os"

	"github.com/wkalt/mdwizard/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

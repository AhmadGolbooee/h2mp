package main

import (
	"os"

	"h2mp.local/h2mp/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}

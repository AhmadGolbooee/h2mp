package main

import (
	"os"

	"h2mp.local/h2mp/internal/server"
)

func main() {
	os.Exit(server.Main(os.Args[1:], os.Stdout, os.Stderr))
}

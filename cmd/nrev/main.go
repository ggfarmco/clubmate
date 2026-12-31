package main

import (
	"os"

	"clubmate/internal/nrev/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}

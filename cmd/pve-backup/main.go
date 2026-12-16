package main

import (
	"fmt"
	"io"
	"os"
)

var version = "dev"

const exitNotImplemented = 7

const usage = `Usage: pve-backup [--config <path>] [--force] [--weekly] [--init] [--validate-config]
       pve-backup --version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 {
		switch args[0] {
		case "--version":
			fmt.Fprintf(stdout, "pve-backup %s\n", version)
			return 0
		case "-h", "--help":
			fmt.Fprint(stdout, usage)
			return 0
		}
	}
	fmt.Fprint(stderr, "pve-backup: not implemented yet\n"+usage)
	return exitNotImplemented
}

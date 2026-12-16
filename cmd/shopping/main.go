// Command shopping is the shopping list service: the list in SQLite, an HTTP
// API and a phone-friendly web app on top of it, and MCP tools for Claude
// (ADR-0027).
//
//	shopping version
package main

import (
	"fmt"
	"os"
)

// version is set at build time.
var version = "dev"

func main() {
	cmd := "version"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprintf(os.Stderr, "error: unknown command %q (use version)\n", cmd)
		os.Exit(1)
	}
}

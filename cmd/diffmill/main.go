package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
)

var version = "dev"

const help = `Diffmill — local-first software factory for coding agents

Usage: diffmill [--help | --version | doctor]

  doctor    List optional tools on PATH without starting them
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(out, help)
		return 0
	}
	if len(args) != 1 {
		fmt.Fprint(errOut, help)
		return 2
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(out, help)
	case "version", "--version":
		fmt.Fprintln(out, "diffmill", version)
	case "doctor":
		for _, tool := range []string{"git", "pi", "codex", "claude", "opencode", "grok", "orca", "cdt"} {
			path, err := exec.LookPath(tool)
			if err != nil {
				path = "not found on PATH"
			}
			fmt.Fprintf(out, "%-10s %s\n", tool, path)
		}
	default:
		fmt.Fprintf(errOut, "unknown command %q; see diffmill --help\n", args[0])
		return 2
	}
	return 0
}

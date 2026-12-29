package main

import (
	"context"
	"github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/engine"
	"io"
	"os"
)

var version = "dev"

const help = cli.Help

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is kept as the production wrapper used by main and CLI tests.
func run(args []string, out, errOut io.Writer) int {
	cli.Version = version
	workdir, _ := os.Getwd()
	return cli.Run(context.Background(), args, workdir, out, errOut, engine.Dependencies{Workspace: git.Workspace{}})
}

package main

import (
	"context"
	"io"
	"os"
	"os/signal"

	"github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/engine"
)

var version = "dev"

const help = cli.Help

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(runContext(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run is kept as the production wrapper used by main and CLI tests.
func run(args []string, out, errOut io.Writer) int {
	return runContext(context.Background(), args, out, errOut)
}

func runContext(ctx context.Context, args []string, out, errOut io.Writer) int {
	cli.Version = version
	workdir, _ := os.Getwd()
	return cli.Run(ctx, args, workdir, out, errOut, engine.Dependencies{Workspace: git.Workspace{}})
}

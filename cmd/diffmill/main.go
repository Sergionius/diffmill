package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/Sergionius/diffmill/internal/cli"
)

var version = "dev"

const help = cli.Help

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runContext(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run is kept as the production wrapper used by main and CLI tests.
func run(args []string, out, errOut io.Writer) int {
	return runContext(context.Background(), args, out, errOut)
}

func runContext(ctx context.Context, args []string, out, errOut io.Writer) int {
	workdir, _ := os.Getwd()
	return cli.RunWithFactory(ctx, args, workdir, version, out, errOut, productionRuntimeDependencies)
}

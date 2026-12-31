package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/Sergionius/diffmill/internal/cli"
)

// GoReleaser sets version via -X. Tagged go install builds carry the module version.
var version string

func init() {
	if version != "" {
		return
	}
	version = "dev"
	if info, ok := debug.ReadBuildInfo(); ok && strings.HasPrefix(info.Main.Version, "v") && !strings.Contains(info.Main.Version, "+dirty") {
		version = strings.TrimPrefix(info.Main.Version, "v")
	}
}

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
	if len(args) == 1 && args[0] == "--diffmill-detached-worker" {
		return detachedWorker(ctx)
	}
	workdir, _ := os.Getwd()
	if options, err := cli.ParseOptions(args); err == nil {
		if options.Detach {
			return launchDetached(ctx, options, workdir, out, os.Stdin)
		}
		if options.Command == "stop" {
			err := requestStop(workdir, options.RunID)
			if err != nil {
				if options.JSON {
					_ = json.NewEncoder(out).Encode(cli.JSONResponse{SchemaVersion: 1, ErrorCode: "stop_failed", ExitCode: 1})
				} else {
					fmt.Fprintln(errOut, "state: failed")
					fmt.Fprintln(errOut, "reason: "+err.Error())
				}
				return 1
			}
			if options.JSON {
				fmt.Fprintln(out, `{"schema_version":1,"ok":true,"run_id":"`+string(options.RunID)+`","state":"cancellation_requested","exit_code":0}`)
			} else {
				fmt.Fprintln(out, "cancellation requested")
			}
			return 0
		}
	}
	return cli.RunWithFactoryInputAndSetup(ctx, args, workdir, version, out, errOut, os.Stdin, productionRuntimeDependencies, productionSetup)
}

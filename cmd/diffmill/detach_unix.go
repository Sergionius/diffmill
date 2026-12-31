//go:build unix

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/engine"
)

// The launcher owns the child until the child holds the workspace lock and
// has registered its control socket. Neither task nor check argv enter ps.
func launchDetached(ctx context.Context, options cli.Options, workdir string, out io.Writer, stdin io.Reader) int {
	path := ""
	fail := func(code string, exit int) int {
		r := cli.JSONResponse{SchemaVersion: 1, ErrorCode: code, ExitCode: exit, WorktreePath: path}
		if code == "trust_required" {
			r.NextAction = "review diffmill.yaml and run diffmill trust interactively in the target worktree; retry there without --isolated"
		}
		if options.JSON {
			_ = json.NewEncoder(out).Encode(r)
		} else {
			fmt.Fprintln(out, "state: failed\nerror_code:", code)
			if path != "" {
				fmt.Fprintln(out, "worktree:", path)
			}
			if r.NextAction != "" {
				fmt.Fprintln(out, r.NextAction)
			}
		}
		return exit
	}
	if options.Command == "run" {
		var err error
		options, workdir, err = cli.PrepareIsolatedRun(ctx, options, workdir, stdin)
		if err != nil {
			if cli.IsIsolationError(err) {
				path = cli.IsolationWorktreePath(err)
				return fail("isolation_failed", 1)
			}
			return fail("invalid_task", 2)
		}
		if options.Isolated {
			path = workdir
		}
	}
	executable, err := os.Executable()
	if err != nil {
		return fail("startup_failed", 1)
	}
	request, send, err := os.Pipe()
	if err != nil {
		return fail("startup_failed", 1)
	}
	defer request.Close()
	defer send.Close()
	recv, reply, err := os.Pipe()
	if err != nil {
		return fail("startup_failed", 1)
	}
	defer recv.Close()
	defer reply.Close()
	cmd := exec.Command(executable, "--diffmill-detached-worker")
	cmd.Dir = workdir
	cmd.ExtraFiles = []*os.File{request, reply}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fail("startup_failed", 1)
	}
	request.Close()
	reply.Close()
	ready := make(chan cli.JSONResponse, 1)
	go func() {
		var response cli.JSONResponse
		if json.NewEncoder(send).Encode(options) == nil {
			if err := json.NewDecoder(recv).Decode(&response); err != nil {
				response = cli.JSONResponse{}
			}
		}
		ready <- response
	}()
	abort := func(code string, exit int) int {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fail(code, exit)
	}
	select {
	case <-ctx.Done():
		return abort("canceled", 130)
	case <-time.After(15 * time.Second):
		return abort("startup_timeout", 1)
	case r := <-ready:
		if !r.OK || !engine.RunID(r.RunID).Valid() {
			if r.ErrorCode == "" {
				r.ErrorCode = "startup_failed"
			}
			return abort(r.ErrorCode, 1)
		}
		_ = cmd.Process.Release()
		r.WorktreePath = path
		if options.JSON {
			_ = json.NewEncoder(out).Encode(r)
		} else {
			fmt.Fprintln(out, "run:", r.RunID)
			if path != "" {
				fmt.Fprintln(out, "worktree:", path)
			}
		}
		return 0
	}
}

func detachedWorker(ctx context.Context) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	request := os.NewFile(3, "detach-request")
	reply := os.NewFile(4, "detach-reply")
	defer request.Close()
	defer reply.Close()
	syscall.CloseOnExec(3)
	syscall.CloseOnExec(4)
	var o cli.Options
	if json.NewDecoder(request).Decode(&o) != nil || (o.Command != "run" && o.Command != "resume") {
		return 2
	}
	request.Close()
	o.Detach, o.Isolated, o.JSON = false, false, true
	wd, err := os.Getwd()
	if err != nil {
		return 1
	}
	deps, cleanup, err := productionRuntimeDependencies(ctx, wd, o)
	if err != nil {
		code := "startup_failed"
		if errors.Is(err, cli.ErrProjectConfigNotTrusted) {
			code = "trust_required"
		}
		_ = json.NewEncoder(reply).Encode(cli.JSONResponse{ErrorCode: code})
		return 1
	}
	defer cleanup()
	if o.Command == "resume" && !cli.ResumeChecksMatch(o, deps) {
		_ = json.NewEncoder(reply).Encode(cli.JSONResponse{ErrorCode: "resume_validation_failed"})
		return 1
	}
	register := deps.Ready
	var closeControl func()
	defer func() {
		if closeControl != nil {
			closeControl()
		}
	}()
	deps.Ready = func(ctx context.Context, id engine.RunID) error {
		if err := register(ctx, id); err != nil {
			return err
		}
		closeControl, err = listenControl(wd, id, cancel)
		if err != nil {
			return err
		}
		if err := json.NewEncoder(reply).Encode(cli.JSONResponse{SchemaVersion: 1, OK: true, RunID: string(id), State: "active"}); err != nil {
			return err
		}
		return reply.Close()
	}
	if o.Command == "resume" {
		return cli.ResultExitCode(cli.ForegroundResume(ctx, o, wd, deps, io.Discard))
	}
	return cli.ResultExitCode(cli.Foreground(ctx, o, wd, deps, io.Discard, nil))
}

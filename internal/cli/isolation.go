package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	gitadapter "github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/config"
)

type isolationFailure struct {
	Path, Reason string
	Err          error
}

func (e *isolationFailure) Error() string { return e.Reason }
func (e *isolationFailure) Unwrap() error { return e.Err }

// IsIsolationError identifies failures while preparing an isolated root. Task
// loading errors deliberately remain ordinary invalid-task errors.
func IsIsolationError(err error) bool {
	var failure *isolationFailure
	return errors.As(err, &failure)
}

func IsolationWorktreePath(err error) string {
	var e *isolationFailure
	if errors.As(err, &e) {
		return e.Path
	}
	return ""
}

// PrepareIsolatedRun reads the task before creating a worktree and returns the
// root to use. It copies only an eligible ignored local diffmill.yaml.
func PrepareIsolatedRun(ctx context.Context, options Options, workdir string, stdin io.Reader) (Options, string, error) {
	if options.TaskFile != "" {
		task, err := ReadTask(workdir, options.TaskFile, stdin)
		if err != nil {
			return options, workdir, err
		}
		options.Task = task
	}
	if !options.Isolated {
		return options, workdir, nil
	}
	root, err := (gitadapter.Workspace{}).Root(ctx, workdir)
	if err != nil {
		return options, workdir, &isolationFailure{Reason: err.Error(), Err: err}
	}
	wt, err := (gitadapter.Workspace{}).CreateIsolated(ctx, root)
	if err != nil {
		return options, workdir, &isolationFailure{Reason: err.Error(), Err: err}
	}
	fail := func(e error) (Options, string, error) {
		return options, wt.Path, &isolationFailure{Path: wt.Path, Reason: e.Error(), Err: e}
	}
	const name = "diffmill.yaml"
	ws := gitadapter.Workspace{}
	tracked, err := ws.TrackedAtHead(ctx, root, name)
	if err != nil {
		return fail(err)
	}
	localTracked, err := ws.TrackedLocally(ctx, root, name)
	if err != nil {
		return fail(err)
	}
	ignoredSource, err := ws.IsIgnored(ctx, root, name)
	if err != nil {
		return fail(err)
	}
	ignoredWorktree, err := ws.IsIgnored(ctx, wt.Path, name)
	if err != nil {
		return fail(err)
	}
	if !tracked && !localTracked && ignoredSource && ignoredWorktree {
		snapshot, readErr := config.ReadSnapshot(filepath.Join(root, name))
		if readErr != nil {
			if !errors.Is(readErr, config.ErrConfigNotFound) {
				return fail(readErr)
			}
		} else if _, decodeErr := config.DecodeProject(snapshot.Bytes); decodeErr != nil {
			return fail(fmt.Errorf("validate isolated configuration: %w", decodeErr))
		} else {
			dst := filepath.Join(wt.Path, name)
			f, createErr := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if createErr != nil {
				return fail(fmt.Errorf("copy isolated configuration: %w", createErr))
			}
			_, writeErr := f.Write(snapshot.Bytes)
			closeErr := f.Close()
			if writeErr != nil {
				return fail(fmt.Errorf("copy isolated configuration: %w", writeErr))
			}
			if closeErr != nil {
				return fail(fmt.Errorf("copy isolated configuration: %w", closeErr))
			}
		}
	}
	return options, wt.Path, nil
}

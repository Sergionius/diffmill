package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/config"
	"github.com/mattn/go-isatty"
)

type projectConfiguration struct {
	Paths    config.Paths
	Snapshot config.Snapshot
	Document config.ProjectConfig
}

// loadProjectConfiguration reads and decodes the same immutable bytes used for
// the trust hash. A missing project file is a supported state; other file
// errors are returned to the caller.
func loadProjectConfiguration(userConfigDir, root string) (*projectConfiguration, error) {
	paths, err := config.NewPaths(userConfigDir, root)
	if err != nil {
		return nil, err
	}
	snapshot, err := config.ReadSnapshot(paths.ProjectFile())
	if err != nil {
		if errors.Is(err, config.ErrConfigNotFound) {
			return nil, nil
		}
		return nil, err
	}
	document, err := config.DecodeProject(snapshot.Bytes)
	if err != nil {
		return nil, err
	}
	return &projectConfiguration{Paths: paths, Snapshot: snapshot, Document: document}, nil
}

func trustInput(in *os.File, out io.Writer) cli.TrustIO {
	output, _ := out.(*os.File)
	terminal := func(f *os.File) bool {
		return f != nil && (isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd()))
	}
	interactive := terminal(in) && terminal(output)
	return cli.TrustIO{In: in, Out: out, Interactive: interactive}
}

func ensureProjectTrust(ctx context.Context, project *projectConfiguration, in *os.File, out io.Writer, details cli.TrustDetails) error {
	if project == nil {
		return nil
	}
	if err := cli.EnsureTrusted(ctx, config.NewTrustStore(project.Paths.TrustDir()), project.Snapshot, details, trustInput(in, out)); err != nil {
		return fmt.Errorf("%w: review diffmill.yaml and confirm it in an interactive terminal, then retry your command", err)
	}
	return nil
}

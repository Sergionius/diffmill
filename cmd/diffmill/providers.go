package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/Sergionius/diffmill/internal/adapters/claude"
	"github.com/Sergionius/diffmill/internal/adapters/codex"
	"github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/adapters/omp"
	"github.com/Sergionius/diffmill/internal/adapters/opencode"
	"github.com/Sergionius/diffmill/internal/adapters/pi"
	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

var (
	errProviderUnavailable   = errors.New("provider unavailable")
	errProviderNotConfigured = errors.New("feature adapters are not configured")
)

type providerSpec struct {
	executable string
	new        func(string, process.Runner) cli.Executor
}

// providerRegistry is deliberately a composition-root registry. Provider
// protocols stay in their adapters and the engine only receives role ports.
var providerRegistry = map[cli.Provider]providerSpec{
	cli.ProviderPi: {
		executable: "pi",
		new:        func(path string, runner process.Runner) cli.Executor { return pi.New(path, runner) },
	},
	cli.ProviderClaude: {
		executable: "claude",
		new:        func(path string, runner process.Runner) cli.Executor { return claude.New(path, runner) },
	},
	cli.ProviderCodex: {
		executable: "codex",
		new:        func(path string, runner process.Runner) cli.Executor { return codex.New(path, runner) },
	},
	cli.ProviderOMP: {
		executable: "omp",
		new:        func(path string, runner process.Runner) cli.Executor { return omp.New(path, runner) },
	},
	cli.ProviderOpenCode: {
		executable: "opencode",
		new:        func(path string, runner process.Runner) cli.Executor { return opencode.New(path, runner) },
	},
}

func productionDependencies(_ context.Context, options cli.Options) (cli.Dependencies, error) {
	paths, err := selectedProviderPaths(options)
	if err != nil {
		return cli.Dependencies{}, err
	}
	return assembleProviderDependencies(options, paths, nil), nil
}

func productionRuntimeDependencies(ctx context.Context, workdir string, options cli.Options) (cli.Dependencies, func() error, error) {
	if options.Command == "status" || options.Command == "logs" {
		resources, err := openHistoryStorage(ctx, workdir)
		if err != nil {
			// A missing database is an empty history, not a reason to create storage.
			if os.IsNotExist(err) {
				return cli.Dependencies{History: cli.EmptyHistory{}}, func() error { return nil }, nil
			}
			return cli.Dependencies{}, nil, err
		}
		return cli.Dependencies{History: resources.store}, resources.close, nil
	}
	providerOptions := options
	var resumeConfig engine.RunConfig
	var resources *productionStorage
	var err error
	if options.Command == "resume" {
		resources, err = openProductionStorage(ctx, workdir)
		if err != nil {
			return cli.Dependencies{}, nil, err
		}
		config, _, loadErr := resources.store.LoadRun(ctx, options.RunID)
		if loadErr != nil {
			_ = resources.close()
			return cli.Dependencies{}, nil, loadErr
		}
		resumeConfig = config
		providerOptions.Planner = cli.Provider(config.Planner)
		providerOptions.Developer = cli.Provider(config.Developer)
		providerOptions.Reviewer = cli.Provider(config.Reviewer)
		if _, ok := providerRegistry[providerOptions.Planner]; !ok {
			_ = resources.close()
			return cli.Dependencies{}, nil, fmt.Errorf("unknown planner provider %q", config.Planner)
		}
		if _, ok := providerRegistry[providerOptions.Developer]; !ok {
			_ = resources.close()
			return cli.Dependencies{}, nil, fmt.Errorf("unknown developer provider %q", config.Developer)
		}
		if _, ok := providerRegistry[providerOptions.Reviewer]; !ok {
			_ = resources.close()
			return cli.Dependencies{}, nil, fmt.Errorf("unknown reviewer provider %q", config.Reviewer)
		}
	}
	paths, err := selectedProviderPaths(providerOptions)
	if err != nil {
		if resources != nil {
			_ = resources.close()
		}
		return cli.Dependencies{}, nil, err
	}
	if resources == nil {
		resources, err = openProductionStorage(ctx, workdir)
		if err != nil {
			return cli.Dependencies{}, nil, err
		}
	}
	deps := assembleProviderDependencies(providerOptions, paths, resources.store)
	if options.Command == "resume" {
		deps.RunConfig = resumeConfig
	} else {
		config, err := engine.NewRunConfig(options.Task, string(options.Planner), string(options.Developer), string(options.Reviewer), domain.DefaultPolicy().Budget(), options.Checks)
		if err != nil {
			_ = resources.close()
			return cli.Dependencies{}, nil, err
		}
		deps.RunConfig = config
	}
	return deps, resources.close, nil
}

func assembleProviderDependencies(options cli.Options, paths map[cli.Provider]string, persistence engine.RunPersistence) cli.Dependencies {
	runner := process.NewRunner(process.DefaultTimeoutPolicy())
	executors := make(map[cli.Provider]cli.Executor)
	for provider, path := range paths {
		spec := providerRegistry[provider]
		if spec.new == nil {
			return cli.Dependencies{}
		}
		executors[provider] = spec.new(path, runner)
	}
	return cli.Dependencies{
		Planner: executors[options.Planner], Developer: executors[options.Developer],
		Reviewer: executors[options.Reviewer], Checker: process.NewChecker(runner),
		Workspace: git.Workspace{}, Persistence: persistence,
	}
}

func selectedProviderPaths(options cli.Options) (map[cli.Provider]string, error) {
	selected := map[cli.Provider]bool{
		options.Planner:   true,
		options.Developer: true,
		options.Reviewer:  true,
	}
	paths := make(map[cli.Provider]string, len(selected))
	for provider := range selected {
		spec, ok := providerRegistry[provider]
		if !ok {
			return nil, fmt.Errorf("unknown provider %q", provider)
		}
		path, err := exec.LookPath(spec.executable)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", errProviderUnavailable, spec.executable)
		}
		paths[provider] = path
	}
	return paths, nil
}

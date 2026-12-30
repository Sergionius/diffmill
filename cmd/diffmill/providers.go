package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/Sergionius/diffmill/internal/adapters/claude"
	"github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/adapters/pi"
	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/engine"
)

var errProviderUnavailable = errors.New("provider unavailable")

func productionDependencies(_ context.Context, options cli.Options) (cli.Dependencies, error) {
	piPath, claudePath, err := selectedProviderPaths(options)
	if err != nil {
		return cli.Dependencies{}, err
	}

	runner := process.NewRunner(process.DefaultTimeoutPolicy())
	piAdapter := pi.New(piPath, runner)
	claudeAdapter := claude.New(claudePath, runner)
	return cli.Dependencies{
		Planner:   choosePlanner(options.Planner, piAdapter, claudeAdapter),
		Developer: chooseDeveloper(options.Developer, piAdapter, claudeAdapter),
		Reviewer:  chooseReviewer(options.Reviewer, piAdapter, claudeAdapter),
		Checker:   process.NewChecker(runner),
		Workspace: git.Workspace{},
	}, nil
}

func selectedProviderPaths(options cli.Options) (string, string, error) {
	needPi := options.Planner == cli.ProviderPi || options.Developer == cli.ProviderPi || options.Reviewer == cli.ProviderPi
	needClaude := options.Planner == cli.ProviderClaude || options.Developer == cli.ProviderClaude || options.Reviewer == cli.ProviderClaude
	var piPath, claudePath string
	if needPi {
		var err error
		piPath, err = exec.LookPath("pi")
		if err != nil {
			return "", "", fmt.Errorf("%w: pi", errProviderUnavailable)
		}
	}
	if needClaude {
		var err error
		claudePath, err = exec.LookPath("claude")
		if err != nil {
			return "", "", fmt.Errorf("%w: claude", errProviderUnavailable)
		}
	}
	return piPath, claudePath, nil
}

func choosePlanner(provider cli.Provider, piAdapter pi.Adapter, claudeAdapter claude.Adapter) engine.Planner {
	if provider == cli.ProviderClaude {
		return claudeAdapter
	}
	return piAdapter
}

func chooseDeveloper(provider cli.Provider, piAdapter pi.Adapter, claudeAdapter claude.Adapter) engine.Developer {
	if provider == cli.ProviderClaude {
		return claudeAdapter
	}
	return piAdapter
}

func chooseReviewer(provider cli.Provider, piAdapter pi.Adapter, claudeAdapter claude.Adapter) engine.Reviewer {
	if provider == cli.ProviderClaude {
		return claudeAdapter
	}
	return piAdapter
}

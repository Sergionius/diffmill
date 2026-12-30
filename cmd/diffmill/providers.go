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
	"github.com/Sergionius/diffmill/internal/config"
	"github.com/Sergionius/diffmill/internal/engine"
)

var (
	errProviderUnavailable   = errors.New("provider unavailable")
	errProviderNotConfigured = errors.New("feature adapters are not configured")
)

type providerSpec struct {
	executable string
	new        func(string, string, process.Runner) cli.Executor
}

var providerRegistry = map[cli.Provider]providerSpec{
	cli.ProviderPi:       {executable: "pi", new: func(path, model string, r process.Runner) cli.Executor { return pi.NewWithModel(path, model, r) }},
	cli.ProviderClaude:   {executable: "claude", new: func(path, model string, r process.Runner) cli.Executor { return claude.NewWithModel(path, model, r) }},
	cli.ProviderCodex:    {executable: "codex", new: func(path, model string, r process.Runner) cli.Executor { return codex.NewWithModel(path, model, r) }},
	cli.ProviderOMP:      {executable: "omp", new: func(path, model string, r process.Runner) cli.Executor { return omp.NewWithModel(path, model, r) }},
	cli.ProviderOpenCode: {executable: "opencode", new: func(path, model string, r process.Runner) cli.Executor { return opencode.NewWithModel(path, model, r) }},
}

func productionDependencies(_ context.Context, options cli.Options) (cli.Dependencies, error) {
	paths, err := selectedProviderPaths(options)
	if err != nil {
		return cli.Dependencies{}, err
	}
	return assembleProviderDependencies(options, paths, nil, nil), nil
}

// loadRuntimeConfiguration resolves all user-controlled configuration before
// any provider lookup, storage creation, or workflow execution.
func loadRuntimeConfiguration(ctx context.Context, workdir string, options cli.Options, saved *engine.RunConfig) (config.EffectiveConfig, *projectConfiguration, error) {
	root, err := (git.Workspace{}).Root(ctx, workdir)
	if err != nil {
		return config.EffectiveConfig{}, nil, fmt.Errorf("determine repository root: %w", err)
	}
	userDir, err := os.UserConfigDir()
	if err != nil {
		return config.EffectiveConfig{}, nil, fmt.Errorf("determine user config directory: %w", err)
	}
	paths, err := config.NewPaths(userDir, root)
	if err != nil {
		return config.EffectiveConfig{}, nil, err
	}
	var global *config.GlobalConfig
	globalSnapshot, readErr := config.ReadSnapshot(paths.GlobalFile())
	if readErr == nil {
		doc, decodeErr := config.DecodeGlobal(globalSnapshot.Bytes)
		if decodeErr != nil {
			return config.EffectiveConfig{}, nil, decodeErr
		}
		global = &doc
	} else if !errors.Is(readErr, config.ErrConfigNotFound) {
		return config.EffectiveConfig{}, nil, readErr
	}
	project, err := loadProjectConfiguration(userDir, root)
	if err != nil {
		return config.EffectiveConfig{}, nil, err
	}
	if saved != nil {
		if saved.ProjectConfigPresent != (project != nil) || (project != nil && project.Snapshot.Hash() != saved.ProjectConfigSHA256) {
			return config.EffectiveConfig{}, nil, errors.New("project configuration changed since the original run")
		}
		if project != nil {
			details := trustDetails(saved, project)
			if err := ensureProjectTrust(ctx, project, os.Stdin, os.Stdout, details); err != nil {
				return config.EffectiveConfig{}, nil, err
			}
		}
		return config.EffectiveConfig{
			Planner:   config.RoleSettings{Provider: config.Provider(saved.Planner), Model: saved.PlannerModel},
			Developer: config.RoleSettings{Provider: config.Provider(saved.Developer), Model: saved.DeveloperModel},
			Reviewer:  config.RoleSettings{Provider: config.Provider(saved.Reviewer), Model: saved.ReviewerModel},
			MaxFixes:  saved.MaxFixes, StepTimeout: saved.StepTimeout,
		}, project, nil
	}
	resolved, err := config.Resolve(config.ResolveInput{Global: global, Project: projectDocument(project), CLI: options.ConfigOverrides()})
	if err != nil {
		return config.EffectiveConfig{}, nil, err
	}
	if project != nil {
		if err := ensureProjectTrust(ctx, project, os.Stdin, os.Stdout, trustDetailsForResolved(resolved, project)); err != nil {
			return config.EffectiveConfig{}, nil, err
		}
	}
	return resolved, project, nil
}

func projectDocument(p *projectConfiguration) *config.ProjectConfig {
	if p == nil {
		return nil
	}
	return &p.Document
}

func trustDetailsForResolved(e config.EffectiveConfig, p *projectConfiguration) cli.TrustDetails {
	return cli.TrustDetails{Project: p.Paths.ProjectRoot, Config: p.Snapshot.Path, Hash: p.Snapshot.Hash(), Agents: []cli.TrustAgent{
		{Role: "planner", Engine: string(e.Planner.Provider), Model: e.Planner.Model}, {Role: "developer", Engine: string(e.Developer.Provider), Model: e.Developer.Model}, {Role: "reviewer", Engine: string(e.Reviewer.Provider), Model: e.Reviewer.Model},
	}, Checks: checkArgvs(e.Checks)}
}
func trustDetails(saved *engine.RunConfig, p *projectConfiguration) cli.TrustDetails {
	return cli.TrustDetails{Project: p.Paths.ProjectRoot, Config: p.Snapshot.Path, Hash: p.Snapshot.Hash(), Agents: []cli.TrustAgent{
		{Role: "planner", Engine: saved.Planner, Model: saved.PlannerModel}, {Role: "developer", Engine: saved.Developer, Model: saved.DeveloperModel}, {Role: "reviewer", Engine: saved.Reviewer, Model: saved.ReviewerModel},
	}, Checks: checkArgvsFromProject(p.Document)}
}
func checkArgvs(checks []config.Check) [][]string {
	out := make([][]string, len(checks))
	for i := range checks {
		out[i] = append([]string(nil), checks[i].Argv...)
	}
	return out
}
func checkArgvsFromProject(p config.ProjectConfig) [][]string {
	var out [][]string
	for _, s := range p.Workflows.Feature.Steps {
		if len(s.Run) > 0 {
			out = append(out, append([]string(nil), s.Run...))
		}
	}
	return out
}

func productionRuntimeDependencies(ctx context.Context, workdir string, options cli.Options) (cli.Dependencies, func() error, error) {
	if options.Command == "status" || options.Command == "logs" {
		resources, err := openHistoryStorage(ctx, workdir)
		if err != nil {
			if os.IsNotExist(err) {
				return cli.Dependencies{History: cli.EmptyHistory{}}, func() error { return nil }, nil
			}
			return cli.Dependencies{}, nil, err
		}
		return cli.Dependencies{History: resources.store}, resources.close, nil
	}
	var resources *productionStorage
	var saved *engine.RunConfig
	var err error
	if options.Command == "resume" {
		resources, err = openProductionStorage(ctx, workdir)
		if err != nil {
			return cli.Dependencies{}, nil, err
		}
		cfg, _, loadErr := resources.store.LoadRun(ctx, options.RunID)
		if loadErr != nil {
			_ = resources.close()
			return cli.Dependencies{}, nil, loadErr
		}
		if err := engine.ValidateRunConfig(cfg); err != nil || cfg.ConfigVersion == 0 {
			_ = resources.close()
			return cli.Dependencies{}, nil, errors.New("resume requires an M4 run with saved models; start a new run")
		}
		saved = &cfg
	}
	effective, project, err := loadRuntimeConfiguration(ctx, workdir, options, saved)
	if err != nil {
		if resources != nil {
			_ = resources.close()
		}
		return cli.Dependencies{}, nil, err
	}
	providerOptions := options
	providerOptions.Planner, providerOptions.Developer, providerOptions.Reviewer = cli.Provider(effective.Planner.Provider), cli.Provider(effective.Developer.Provider), cli.Provider(effective.Reviewer.Provider)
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
	deps := assembleProviderDependencies(providerOptions, paths, resources.store, &effective)
	if options.Command == "resume" {
		checks := projectChecks(project)
		checks = append(checks, options.Checks...)
		deps.Checks = checks
		deps.RunConfig = *saved
	} else {
		checks := toEngineChecks(effective.Checks)
		cfg, cfgErr := engine.NewM4RunConfig(options.Task, string(effective.Planner.Provider), string(effective.Developer.Provider), string(effective.Reviewer.Provider), effective.Planner.Model, effective.Developer.Model, effective.Reviewer.Model, effective.MaxFixes, effective.StepTimeout, project != nil, projectHash(project), len(projectChecks(project)), len(options.Checks), checks)
		if cfgErr != nil {
			_ = resources.close()
			return cli.Dependencies{}, nil, cfgErr
		}
		deps.Checks, deps.RunConfig = checks, cfg
	}
	return deps, resources.close, nil
}

func projectChecks(p *projectConfiguration) []engine.CheckSpec {
	if p == nil {
		return nil
	}
	var out []engine.CheckSpec
	for _, argv := range checkArgvsFromProject(p.Document) {
		out = append(out, engine.CheckSpec{Name: argv[0], Argv: argv})
	}
	return out
}
func toEngineChecks(in []config.Check) []engine.CheckSpec {
	out := make([]engine.CheckSpec, len(in))
	for i := range in {
		out[i] = engine.CheckSpec{Name: in[i].Name, Argv: append([]string(nil), in[i].Argv...)}
	}
	return out
}
func projectHash(p *projectConfiguration) string {
	if p == nil {
		return ""
	}
	return p.Snapshot.Hash()
}

func assembleProviderDependencies(options cli.Options, paths map[cli.Provider]string, persistence engine.RunPersistence, effective *config.EffectiveConfig) cli.Dependencies {
	policy := process.DefaultTimeoutPolicy()
	if effective != nil {
		policy.CallTimeout = effective.StepTimeout
	}
	runner := process.NewRunner(policy)
	newExecutor := func(provider cli.Provider, model string) cli.Executor {
		spec := providerRegistry[provider]
		return spec.new(paths[provider], model, runner)
	}
	var plannerModel, developerModel, reviewerModel string
	if effective != nil {
		plannerModel, developerModel, reviewerModel = effective.Planner.Model, effective.Developer.Model, effective.Reviewer.Model
	}
	return cli.Dependencies{Planner: newExecutor(options.Planner, plannerModel), Developer: newExecutor(options.Developer, developerModel), Reviewer: newExecutor(options.Reviewer, reviewerModel), Checker: process.NewChecker(runner), Workspace: git.Workspace{}, Persistence: persistence}
}

func selectedProviderPaths(options cli.Options) (map[cli.Provider]string, error) {
	selected := map[cli.Provider]bool{}
	for _, provider := range []cli.Provider{options.Planner, options.Developer, options.Reviewer} {
		selected[provider] = true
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

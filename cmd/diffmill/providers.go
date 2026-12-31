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
	return assembleProviderDependencies(options, paths, nil, nil, ""), nil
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
	project, err := loadProjectConfiguration(userDir, root)
	if err != nil {
		return config.EffectiveConfig{}, nil, err
	}
	var resolved config.EffectiveConfig
	if saved != nil {
		if saved.ProjectConfigPresent != (project != nil) || (project != nil && project.Snapshot.Hash() != saved.ProjectConfigSHA256) {
			return config.EffectiveConfig{}, nil, errors.New("project configuration changed since the original run")
		}
		resolved = config.EffectiveConfig{
			Planner:             config.RoleSettings{Provider: config.Provider(saved.Planner), Model: saved.PlannerModel},
			Developer:           config.RoleSettings{Provider: config.Provider(saved.Developer), Model: saved.DeveloperModel},
			Reviewer:            config.RoleSettings{Provider: config.Provider(saved.Reviewer), Model: saved.ReviewerModel},
			MaxFixes:            saved.MaxFixes,
			StepTimeout:         saved.StepTimeout,
			ProcessorSourceTree: saved.ProcessorSourceTree,
		}
	} else {
		paths, err := config.NewPaths(userDir, root)
		if err != nil {
			return config.EffectiveConfig{}, nil, err
		}
		var global *config.GlobalConfig
		snapshot, err := config.ReadSnapshot(paths.GlobalFile())
		if err == nil {
			doc, err := config.DecodeGlobal(snapshot.Bytes)
			if err != nil {
				return config.EffectiveConfig{}, nil, err
			}
			global = &doc
		} else if !errors.Is(err, config.ErrConfigNotFound) {
			return config.EffectiveConfig{}, nil, err
		}
		resolved, err = config.Resolve(config.ResolveInput{Global: global, Project: projectDocument(project), CLI: options.ConfigOverrides()})
		if err != nil {
			return config.EffectiveConfig{}, nil, err
		}
	}
	if saved == nil && project != nil && projectHasProcessor(project.Document) {
		baseline, err := (git.Workspace{}).Baseline(ctx, root)
		if err != nil {
			return config.EffectiveConfig{}, nil, fmt.Errorf("capture processor source tree: %w", err)
		}
		resolved.ProcessorSourceTree = baseline.Index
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
	details := cli.TrustDetails{Project: p.Paths.ProjectRoot, Config: p.Snapshot.Path, Hash: p.Snapshot.Hash(), SourceTree: e.ProcessorSourceTree, Agents: []cli.TrustAgent{
		{Role: "planner", Engine: string(e.Planner.Provider), Model: e.Planner.Model}, {Role: "developer", Engine: string(e.Developer.Provider), Model: e.Developer.Model}, {Role: "reviewer", Engine: string(e.Reviewer.Provider), Model: e.Reviewer.Model},
	}, MaxFixes: e.MaxFixes, StepLimit: e.StepTimeout.String(), Checks: checkArgvsFromProject(p.Document)}
	for _, step := range p.Document.Workflows.Feature.Steps {
		if len(step.Run) > 0 {
			details.CheckDetails = append(details.CheckDetails, cli.TrustCheck{Command: append([]string(nil), step.Run...), Processor: append([]string(nil), step.Processor...)})
		}
	}
	return details
}

func projectHasProcessor(p config.ProjectConfig) bool {
	for _, step := range p.Workflows.Feature.Steps {
		if len(step.Processor) > 0 {
			return true
		}
	}
	return false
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
		cfg, baseline, loadErr := resources.store.LoadRun(ctx, options.RunID)
		if loadErr != nil {
			_ = resources.close()
			return cli.Dependencies{}, nil, loadErr
		}
		if err := engine.ValidateRunConfig(cfg); err != nil || cfg.ConfigVersion == 0 {
			_ = resources.close()
			return cli.Dependencies{}, nil, errors.New("resume requires an M4 run with saved models; start a new run")
		}
		// Implementation changes belong in the worktree. Verify the saved Git
		// identity before using its processor source tree for project trust.
		if cfg.EvidenceEnabled {
			if cfg.ProcessorSourceTree != baseline.Index {
				_ = resources.close()
				return cli.Dependencies{}, nil, errors.New("processor source tree changed since the original run")
			}
			if err := (git.Workspace{}).Verify(ctx, workdir, baseline); err != nil {
				_ = resources.close()
				return cli.Dependencies{}, nil, fmt.Errorf("verify processor baseline: %w", err)
			}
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
	deps := assembleProviderDependencies(providerOptions, paths, resources.store, &effective, resources.layout.ProcessorSources)
	if options.Command == "resume" {
		checks := projectChecks(project)
		// CLI checks are always strict and are appended after project checks.
		checks = append(checks, cloneEngineChecks(options.Checks)...)
		deps.Checks = checks
		deps.RunConfig = *saved
	} else {
		checks := toEngineChecks(effective.Checks)
		var cfg engine.RunConfig
		var cfgErr error
		if projectHasProcessorDocument(project) {
			cfg, cfgErr = engine.NewM5RunConfig(options.Task, string(effective.Planner.Provider), string(effective.Developer.Provider), string(effective.Reviewer.Provider), effective.Planner.Model, effective.Developer.Model, effective.Reviewer.Model, effective.MaxFixes, effective.StepTimeout, project != nil, projectHash(project), effective.ProcessorSourceTree, len(projectChecks(project)), len(options.Checks), checks)
		} else {
			cfg, cfgErr = engine.NewM4RunConfig(options.Task, string(effective.Planner.Provider), string(effective.Developer.Provider), string(effective.Reviewer.Provider), effective.Planner.Model, effective.Developer.Model, effective.Reviewer.Model, effective.MaxFixes, effective.StepTimeout, project != nil, projectHash(project), len(projectChecks(project)), len(options.Checks), checks)
		}
		if cfgErr != nil {
			_ = resources.close()
			return cli.Dependencies{}, nil, cfgErr
		}
		deps.Checks, deps.RunConfig = checks, cfg
	}
	return deps, resources.close, nil
}

func projectHasProcessorDocument(p *projectConfiguration) bool {
	return p != nil && projectHasProcessor(p.Document)
}

func hasProcessor(checks []config.Check) bool {
	for _, check := range checks {
		if len(check.Processor) > 0 {
			return true
		}
	}
	return false
}

func projectChecks(p *projectConfiguration) []engine.CheckSpec {
	if p == nil {
		return nil
	}
	var out []engine.CheckSpec
	for _, step := range p.Document.Workflows.Feature.Steps {
		if len(step.Run) == 0 {
			continue
		}
		out = append(out, engine.CheckSpec{Name: step.Run[0], Argv: append([]string(nil), step.Run...), Processor: append([]string(nil), step.Processor...)})
	}
	return out
}
func cloneEngineChecks(in []engine.CheckSpec) []engine.CheckSpec {
	out := make([]engine.CheckSpec, len(in))
	for i := range in {
		out[i] = engine.CheckSpec{Name: in[i].Name, Argv: append([]string(nil), in[i].Argv...), Processor: append([]string(nil), in[i].Processor...)}
	}
	return out
}
func toEngineChecks(in []config.Check) []engine.CheckSpec {
	out := make([]engine.CheckSpec, len(in))
	for i := range in {
		out[i] = engine.CheckSpec{Name: in[i].Name, Argv: append([]string(nil), in[i].Argv...), Processor: append([]string(nil), in[i].Processor...)}
	}
	return out
}
func projectHash(p *projectConfiguration) string {
	if p == nil {
		return ""
	}
	return p.Snapshot.Hash()
}

func assembleProviderDependencies(options cli.Options, paths map[cli.Provider]string, persistence engine.RunPersistence, effective *config.EffectiveConfig, processorRuntimeRoot string) cli.Dependencies {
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
	deps := cli.Dependencies{Planner: newExecutor(options.Planner, plannerModel), Developer: newExecutor(options.Developer, developerModel), Reviewer: newExecutor(options.Reviewer, reviewerModel), Checker: process.NewChecker(runner), Workspace: git.Workspace{}, Persistence: persistence}
	if effective != nil && (effective.ProcessorSourceTree != "" || hasProcessor(effective.Checks)) {
		deps.Processor = process.NewProcessor(runner)
		deps.ProcessorSource = git.NewProcessorSource(processorRuntimeRoot)
	}
	return deps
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

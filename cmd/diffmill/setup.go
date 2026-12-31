package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/config"
)

type setupSummary struct {
	AutoCommit    bool        `json:"auto_commit,omitempty"`
	AutoPush      bool        `json:"auto_push,omitempty"`
	AutoSavePlan  bool        `json:"auto_save_plan,omitempty"`
	Roles         []setupRole `json:"roles"`
	StepTimeout   string      `json:"step_timeout"`
	MaxFixes      int         `json:"max_fixes"`
	CheckCount    int         `json:"check_count"`
	ProviderCount int         `json:"provider_count,omitempty"`
	Trusted       bool        `json:"trusted,omitempty"`
}
type setupRole struct {
	Role   string `json:"role"`
	Engine string `json:"engine"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}
type initSummary struct {
	Created     bool     `json:"created"`
	Suggestions []string `json:"suggestions,omitempty"`
}

func productionSetup(ctx context.Context, workdir string, o cli.Options, in io.Reader, out, errOut io.Writer) cli.SetupResult {
	if o.Command == "schema" {
		return cli.SetupResult{OK: true, Data: json.RawMessage(config.ProjectSchema())}
	}
	root, err := (git.Workspace{}).Root(ctx, workdir)
	if err != nil {
		return setupFailure("repository_unavailable", "run this command inside a Git repository")
	}
	if o.Command == "init" {
		var path string
		var suggestions []string
		if o.Detect {
			path, suggestions, err = config.CreateProjectConfigDetected(root)
		} else {
			path, err = config.CreateProjectConfig(root)
		}
		if err != nil {
			return setupFailure("configuration_failed", "review the existing project file or choose another repository")
		}
		if o.Detect {
			if o.JSON {
				return cli.SetupResult{OK: true, Data: initSummary{Created: true, Suggestions: suggestions}}
			}
			text := fmt.Sprintf("Created %s.\n", path)
			if len(suggestions) > 0 {
				text += fmt.Sprintf("Added check: %s\n", strings.Join(suggestions, " "))
			}
			return cli.SetupResult{OK: true, Data: cli.SetupText{Text: text}}
		}
		if o.JSON {
			return cli.SetupResult{OK: true}
		}
		return cli.SetupResult{OK: true, Data: cli.SetupText{Text: fmt.Sprintf(config.InitInstructions, path)}}
	}
	userDir, err := os.UserConfigDir()
	if err != nil {
		return setupFailure("configuration_unavailable", "make the user configuration directory available")
	}
	effective, project, err := loadInspectionConfiguration(userDir, root, o)
	if err != nil {
		return setupFailure(configErrorCode(err), "review diffmill.yaml and correct the reported configuration")
	}
	s := summaryFor(effective)
	if o.Command == "config show" || (o.Command == "config validate" && project != nil) {
		if o.JSON {
			return cli.SetupResult{OK: true, Data: s}
		}
		return cli.SetupResult{OK: true, Data: cli.SetupText{Text: summaryText(s)}}
	}
	if project == nil {
		return setupFailure("configuration_missing", "run diffmill init and configure the project")
	}
	base, err := (git.Workspace{}).ReadOnlyBaseline(ctx, root)
	if err != nil {
		return setupFailure("repository_not_ready", "review local changes and prepare a clean working tree or use --isolated")
	}
	if projectHasProcessor(project.Document) {
		effective.ProcessorSourceTree = base.Index
	}
	if o.Command == "trust" {
		if o.JSON {
			return setupFailure("trust_requires_interactive", "confirm trust from an interactive terminal")
		}
		f, ok := in.(*os.File)
		if !ok {
			return setupFailure("trust_requires_interactive", "confirm trust from an interactive terminal")
		}
		if err := ensureProjectTrust(ctx, project, f, out, trustDetailsForResolved(effective, project)); err != nil {
			return setupFailure("trust_required", "review diffmill.yaml and confirm it from an interactive terminal")
		}
		s.Trusted = true
		return cli.SetupResult{OK: true, Data: cli.SetupText{Text: summaryText(s)}}
	}
	paths, err := selectedProviderPaths(cli.Options{Planner: cli.Provider(effective.Planner.Provider), Developer: cli.Provider(effective.Developer.Provider), Reviewer: cli.Provider(effective.Reviewer.Provider)})
	if err != nil {
		return setupFailure("provider_missing", "install the selected provider executable")
	}
	trusted, err := config.NewTrustStore(project.Paths.TrustDir()).TrustedWithSourceTree(project.Paths.ProjectRoot, project.Snapshot.Hash(), effective.ProcessorSourceTree)
	if err != nil || !trusted {
		return cli.SetupResult{OK: false, ErrorCode: "trust_required", NextAction: "review diffmill.yaml and confirm it from an interactive terminal", ExitCode: 1}
	}
	if effective.AutoPush {
		if _, err := git.NewPublisher(ctx, root, true); err != nil {
			return setupFailure("upstream_required", "configure one upstream branch and push URL, or disable auto_push")
		}
	}
	s.ProviderCount = len(paths)
	s.Trusted = true
	if o.JSON {
		return cli.SetupResult{OK: true, Data: s}
	}
	return cli.SetupResult{OK: true, Data: cli.SetupText{Text: summaryText(s)}}
}

func summaryText(s setupSummary) string {
	var b strings.Builder
	for _, r := range s.Roles {
		fmt.Fprintf(&b, "%s: engine=%s", r.Role, r.Engine)
		if r.Model != "" {
			fmt.Fprintf(&b, " model=%s", r.Model)
		}
		if r.Effort != "" {
			fmt.Fprintf(&b, " effort=%s", r.Effort)
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "checks: %d\nmax_fixes: %d\n", s.CheckCount, s.MaxFixes)
	if s.AutoCommit {
		fmt.Fprintf(&b, "auto_commit: true\nauto_push: %t\n", s.AutoPush)
	}
	if s.AutoSavePlan {
		b.WriteString("auto_save_plan: true (docs/plans/)\n")
	}
	if s.ProviderCount > 0 {
		fmt.Fprintf(&b, "providers: %d\n", s.ProviderCount)
	}
	if s.Trusted {
		b.WriteString("trust: yes\n")
	}
	return b.String()
}

func setupFailure(code, next string) cli.SetupResult {
	return cli.SetupResult{OK: false, ErrorCode: code, NextAction: next, ExitCode: 1}
}
func configErrorCode(err error) string {
	if errors.Is(err, config.ErrConfigNotFound) {
		return "configuration_missing"
	}
	if strings.Contains(err.Error(), "model is required") {
		return "models_missing"
	}
	return "configuration_invalid"
}

func summaryFor(e config.EffectiveConfig) setupSummary {
	role := func(name string, r config.RoleSettings) setupRole {
		s := setupRole{Role: name, Engine: string(r.Provider), Model: r.Model}
		if r.Effort != nil {
			s.Effort = *r.Effort
		}
		return s
	}
	s := setupSummary{Roles: []setupRole{role("planner", e.Planner), role("developer", e.Developer), role("reviewer", e.Reviewer)}, MaxFixes: e.MaxFixes, CheckCount: len(e.Checks)}
	s.AutoSavePlan = e.AutoSavePlan
	s.AutoCommit, s.AutoPush = e.AutoCommit, e.AutoPush
	s.StepTimeout = e.StepTimeout.String()
	return s
}

func loadInspectionConfiguration(userDir, root string, o cli.Options) (config.EffectiveConfig, *projectConfiguration, error) {
	project, err := loadProjectConfiguration(userDir, root)
	if err != nil {
		return config.EffectiveConfig{}, nil, err
	}
	paths, err := config.NewPaths(userDir, root)
	if err != nil {
		return config.EffectiveConfig{}, nil, err
	}
	var global *config.GlobalConfig
	snap, err := config.ReadSnapshot(paths.GlobalFile())
	if err == nil {
		doc, e := config.DecodeGlobal(snap.Bytes)
		if e != nil {
			return config.EffectiveConfig{}, nil, e
		}
		global = &doc
	} else if !errors.Is(err, config.ErrConfigNotFound) {
		return config.EffectiveConfig{}, nil, err
	}
	e, err := config.Resolve(config.ResolveInput{Global: global, Project: projectDocument(project), CLI: o.ConfigOverrides()})
	if err != nil {
		return config.EffectiveConfig{}, nil, err
	}
	return e, project, nil
}

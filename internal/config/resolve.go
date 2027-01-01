package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/Sergionius/diffmill/internal/domain"
)

// diagnostic is reserved for messages built only from schema fields and fixed reasons.
type diagnostic struct{ error }

func Diagnostic(err error) (string, bool) {
	var d diagnostic
	if errors.As(err, &d) {
		return d.Error(), true
	}
	return "", false
}

// Provider identifies one of the supported external CLIs. It is intentionally
// defined in config so every configuration source uses the same vocabulary.
type Provider string

const (
	ProviderPi       Provider = "pi"
	ProviderClaude   Provider = "claude"
	ProviderCodex    Provider = "codex"
	ProviderOMP      Provider = "omp"
	ProviderOpenCode Provider = "opencode"
)

// RoleSettings is the effective configuration for one workflow role.
type RoleSettings struct {
	Provider Provider
	Model    string
	Effort   *string
}

// Check is an argv-preserving check command.
type Check struct {
	Name      string
	Argv      []string
	Processor []string
}

// EffectiveConfig contains only resolved, executable settings.
type EffectiveConfig struct {
	Planner              RoleSettings
	Developer            RoleSettings
	Reviewer             RoleSettings
	AutoCommit, AutoPush bool
	AutoSavePlan         bool
	MaxFixes             int
	StepTimeout          time.Duration
	Checks               []Check
	ProcessorSourceTree  string
}

// CLIOverrides is the explicit portion of command-line configuration. Nil
// pointers mean that the corresponding flag was not supplied.
type CLIOverrides struct {
	Planner, Developer, Reviewer                   *Provider
	PlannerModel, DeveloperModel, ReviewerModel    *string
	PlannerEffort, DeveloperEffort, ReviewerEffort *string
	Checks                                         []Check
}

// ResolveInput contains already validated documents from the available lower
// priority sources. A nil document means that source was absent.
type ResolveInput struct {
	Global  *GlobalConfig
	Project *ProjectConfig
	CLI     CLIOverrides
}

func Resolve(in ResolveInput) (EffectiveConfig, error) {
	roles := []Role{Planner, Developer, Reviewer}
	defaults := map[Role]RoleSettings{
		Planner: {Provider: ProviderPi}, Developer: {Provider: ProviderPi}, Reviewer: {Provider: ProviderClaude},
	}
	out := EffectiveConfig{MaxFixes: domain.DefaultMaxFixes, StepTimeout: 15 * time.Minute}
	for _, role := range roles {
		setting := defaults[role]
		if in.Global != nil {
			applyAgent(&setting, in.Global.Agents.Get(role))
		}
		if in.Project != nil {
			applyAgent(&setting, in.Project.Agents.Get(role))
		}
		provider, model, effort := cliRole(in.CLI, role)
		if provider != nil {
			if *provider != setting.Provider {
				setting.Provider, setting.Model, setting.Effort = *provider, "", nil
			}
		}
		if model != nil {
			setting.Model = *model
		}
		if effort != nil {
			setting.Effort = effort
		}
		if setting.Effort != nil && setting.Provider != ProviderPi {
			return EffectiveConfig{}, diagnostic{fmt.Errorf("%s effort: only supported with pi", role)}
		}
		if err := validateProvider(setting.Provider); err != nil {
			return EffectiveConfig{}, diagnostic{fmt.Errorf("%s: unsupported provider", role)}
		}
		if setting.Model == "" {
			return EffectiveConfig{}, fmt.Errorf("%s model is required; configure %s.model or use --%s-model", role, role, role)
		}
		if err := validateModel(setting.Provider, setting.Model); err != nil {
			return EffectiveConfig{}, diagnostic{fmt.Errorf("%s model: %w", role, err)}
		}
		switch role {
		case Planner:
			out.Planner = setting
		case Developer:
			out.Developer = setting
		case Reviewer:
			out.Reviewer = setting
		}
	}
	if in.Project != nil {
		f := in.Project.Workflows.Feature
		out.AutoSavePlan = f.AutoSavePlan
		out.AutoCommit = f.AutoCommit
		out.AutoPush = f.AutoPush && in.Global != nil && in.Global.AllowAutoPush
		if f.MaxFixes != nil {
			out.MaxFixes = *f.MaxFixes
		}
		if f.StepTimeout != nil {
			d, err := time.ParseDuration(*f.StepTimeout)
			if err != nil || d <= 0 {
				return EffectiveConfig{}, fmt.Errorf("feature step_timeout: invalid duration")
			}
			out.StepTimeout = d
		}
		for _, step := range f.Steps {
			if len(step.Run) > 0 {
				out.Checks = append(out.Checks, Check{Name: step.Run[0], Argv: append([]string(nil), step.Run...), Processor: append([]string(nil), step.Processor...)})
			}
		}
	}
	out.Checks = append(out.Checks, cloneChecks(in.CLI.Checks)...)
	return out, nil
}

func applyAgent(dst *RoleSettings, source AgentConfig) {
	if source.Engine != "" {
		p := Provider(source.Engine)
		if p != dst.Provider {
			dst.Provider, dst.Model, dst.Effort = p, "", nil
		} else {
			dst.Provider = p
		}
	}
	if source.Model != nil {
		dst.Model = *source.Model
	}
	if source.Effort != nil {
		dst.Effort = source.Effort
	}
}

func cliRole(c CLIOverrides, role Role) (*Provider, *string, *string) {
	switch role {
	case Planner:
		return c.Planner, c.PlannerModel, c.PlannerEffort
	case Developer:
		return c.Developer, c.DeveloperModel, c.DeveloperEffort
	case Reviewer:
		return c.Reviewer, c.ReviewerModel, c.ReviewerEffort
	}
	return nil, nil, nil
}

func cloneChecks(in []Check) []Check {
	out := make([]Check, len(in))
	for i, c := range in {
		out[i] = Check{Name: c.Name, Argv: append([]string(nil), c.Argv...), Processor: append([]string(nil), c.Processor...)}
	}
	return out
}

func validateProvider(p Provider) error {
	switch p {
	case ProviderPi, ProviderClaude, ProviderCodex, ProviderOMP, ProviderOpenCode:
		return nil
	default:
		return fmt.Errorf("unsupported provider %q", p)
	}
}

// ValidateModel checks the provider-specific model identifier before a run.
func ValidateModel(provider Provider, model string) error { return validateModel(provider, model) }

// ValidateModelSyntax checks properties independent of the selected provider.
func ValidateModelSyntax(model string) error {
	if strings.TrimSpace(model) == "" || strings.HasPrefix(model, "-") {
		return fmt.Errorf("must be a non-empty model identifier")
	}
	for _, r := range model {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return fmt.Errorf("contains whitespace or control characters")
		}
	}
	return nil
}

func validateModel(provider Provider, model string) error {
	if err := ValidateModelSyntax(model); err != nil {
		return err
	}
	if provider == ProviderPi || provider == ProviderOMP || provider == ProviderOpenCode {
		name, id, ok := strings.Cut(model, "/")
		if !ok || name == "" || id == "" || strings.Contains(model, "//") || strings.HasSuffix(id, "/") || strings.ContainsAny(model, "*?[]") {
			return fmt.Errorf("must use provider/model format with an explicit model ID")
		}
	}
	return nil
}

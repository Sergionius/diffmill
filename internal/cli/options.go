package cli

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Sergionius/diffmill/internal/config"
	"github.com/Sergionius/diffmill/internal/engine"
)

// Provider identifies the CLI used for one workflow role. The canonical
// identifiers live in config; this alias preserves the CLI API and registry.
type Provider = config.Provider

// Executor is the common provider contract used by the composition root. The
// engine keeps its role-specific ports; this interface only groups them at the
// dependency assembly boundary.
type Executor interface {
	engine.Planner
	engine.Developer
	engine.Reviewer
}

const (
	ProviderPi       = config.ProviderPi
	ProviderClaude   = config.ProviderClaude
	ProviderCodex    = config.ProviderCodex
	ProviderOMP      = config.ProviderOMP
	ProviderOpenCode = config.ProviderOpenCode
)

// Options contains the validated, provider-independent configuration of a run.
type Options struct {
	Command         string
	RunID           engine.RunID
	Attempt         int
	ContinuePartial bool
	Task            string
	Planner         Provider
	Developer       Provider
	Reviewer        Provider
	PlannerSet      bool
	DeveloperSet    bool
	ReviewerSet     bool
	PlannerModel    *string
	DeveloperModel  *string
	ReviewerModel   *string
	Checks          []engine.CheckSpec
}

// ParseOptions validates CLI arguments without starting an executor or running
// any command. The task is one already-tokenized CLI argument; --check values
// are parsed as command lines without shell interpretation.
func ParseOptions(args []string) (Options, error) {
	opts := Options{Planner: ProviderPi, Developer: ProviderPi, Reviewer: ProviderClaude}
	if len(args) >= 1 && args[0] == "init" {
		if len(args) != 1 {
			return Options{}, fmt.Errorf("init accepts no arguments")
		}
		return Options{Command: "init"}, nil
	}
	if len(args) >= 1 && (args[0] == "resume") {
		opts.Command = "resume"
		if len(args) < 2 {
			return Options{}, fmt.Errorf("resume requires a run ID")
		}
		opts.RunID = engine.RunID(args[1])
		if !opts.RunID.Valid() {
			return Options{}, fmt.Errorf("invalid run ID")
		}
		for i := 2; i < len(args); i++ {
			if args[i] == "--continue-partial" {
				if opts.ContinuePartial {
					return Options{}, fmt.Errorf("duplicate --continue-partial")
				}
				opts.ContinuePartial = true
				continue
			}
			if args[i] != "--check" || i+1 >= len(args) {
				return Options{}, fmt.Errorf("expected --check <command>")
			}
			argv, err := parseCommandLine(args[i+1])
			if err != nil {
				return Options{}, fmt.Errorf("--check: %w", err)
			}
			opts.Checks = append(opts.Checks, engine.CheckSpec{Name: argv[0], Argv: argv})
			i++
		}
		return opts, nil
	}
	if len(args) >= 1 && (args[0] == "status" || args[0] == "logs") {
		opts.Command = args[0]
		if args[0] == "status" {
			if len(args) > 2 {
				return Options{}, fmt.Errorf("status accepts at most one run ID")
			}
		} else {
			if len(args) < 2 {
				return Options{}, fmt.Errorf("logs requires a run ID")
			}
			opts.RunID = engine.RunID(args[1])
			if !opts.RunID.Valid() {
				return Options{}, fmt.Errorf("invalid run ID")
			}
			for i := 2; i < len(args); i++ {
				if args[i] != "--attempt" || i+1 >= len(args) {
					return Options{}, fmt.Errorf("expected --attempt N")
				}
				n, err := strconv.Atoi(args[i+1])
				if err != nil || n < 1 {
					return Options{}, fmt.Errorf("attempt must be a positive number")
				}
				if opts.Attempt != 0 {
					return Options{}, fmt.Errorf("duplicate --attempt")
				}
				opts.Attempt = n
				i++
			}
		}
		if len(args) == 2 {
			opts.RunID = engine.RunID(args[1])
			if !opts.RunID.Valid() {
				return Options{}, fmt.Errorf("invalid run ID")
			}
		}
		return opts, nil
	}
	opts.Command = "run"
	if len(args) < 3 || args[0] != "run" || args[1] != "feature" || strings.TrimSpace(args[2]) == "" {
		return Options{}, fmt.Errorf("expected run feature <task>")
	}
	opts.Task = args[2]
	seen := map[string]bool{}
	for i := 3; i < len(args); i++ {
		flag := args[i]
		switch flag {
		case "--planner", "--developer", "--reviewer":
			if seen[flag] {
				return Options{}, fmt.Errorf("duplicate %s", flag)
			}
			seen[flag] = true
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return Options{}, fmt.Errorf("missing value for %s", flag)
			}
			provider, err := parseProvider(args[i+1])
			if err != nil {
				return Options{}, fmt.Errorf("%s: %w", flag, err)
			}
			switch flag {
			case "--planner":
				opts.Planner, opts.PlannerSet = provider, true
			case "--developer":
				opts.Developer, opts.DeveloperSet = provider, true
			case "--reviewer":
				opts.Reviewer, opts.ReviewerSet = provider, true
			}
			i++
		case "--planner-model", "--developer-model", "--reviewer-model":
			if seen[flag] {
				return Options{}, fmt.Errorf("duplicate %s", flag)
			}
			seen[flag] = true
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return Options{}, fmt.Errorf("missing value for %s", flag)
			}
			model := args[i+1]
			if err := config.ValidateModelSyntax(model); err != nil {
				return Options{}, fmt.Errorf("%s: %w", flag, err)
			}
			switch flag {
			case "--planner-model":
				opts.PlannerModel = &model
			case "--developer-model":
				opts.DeveloperModel = &model
			case "--reviewer-model":
				opts.ReviewerModel = &model
			}
			i++
		case "--check":
			if i+1 >= len(args) {
				return Options{}, fmt.Errorf("missing value for --check")
			}
			argv, err := parseCommandLine(args[i+1])
			if err != nil {
				return Options{}, fmt.Errorf("--check: %w", err)
			}
			opts.Checks = append(opts.Checks, engine.CheckSpec{Name: argv[0], Argv: argv})
			i++
		default:
			return Options{}, fmt.Errorf("unknown or unexpected argument %q", flag)
		}
	}
	return opts, nil
}

func parseProvider(value string) (Provider, error) {
	provider := Provider(value)
	switch provider {
	case ProviderPi, ProviderClaude, ProviderCodex, ProviderOMP, ProviderOpenCode:
		return provider, nil
	default:
		return "", fmt.Errorf("unknown provider %q (want pi, claude, codex, omp, or opencode)", value)
	}
}

// ConfigOverrides converts explicit CLI settings without importing cli into
// the independent configuration resolver.
func (o Options) ConfigOverrides() config.CLIOverrides {
	var out config.CLIOverrides
	if o.PlannerSet {
		p := config.Provider(o.Planner)
		out.Planner = &p
	}
	if o.DeveloperSet {
		p := config.Provider(o.Developer)
		out.Developer = &p
	}
	if o.ReviewerSet {
		p := config.Provider(o.Reviewer)
		out.Reviewer = &p
	}
	out.PlannerModel, out.DeveloperModel, out.ReviewerModel = o.PlannerModel, o.DeveloperModel, o.ReviewerModel
	for _, c := range o.Checks {
		out.Checks = append(out.Checks, config.Check{Name: c.Name, Argv: append([]string(nil), c.Argv...)})
	}
	return out
}

func parseCommandLine(input string) ([]string, error) {
	if input == "" {
		return nil, fmt.Errorf("empty command")
	}
	var argv []string
	var word []byte
	inSingle, inDouble, escaped, started := false, false, false, false
	flush := func() error {
		if !started || len(word) == 0 {
			return fmt.Errorf("empty argument")
		}
		if !utf8.Valid(word) {
			return fmt.Errorf("invalid UTF-8")
		}
		argv = append(argv, string(word))
		word = word[:0]
		started = false
		return nil
	}
	for _, r := range input {
		if escaped {
			word = append(word, string(r)...)
			started = true
			escaped = false
			continue
		}
		if inSingle {
			if r == '\'' {
				inSingle = false
			} else {
				word = append(word, string(r)...)
				started = true
			}
			continue
		}
		if inDouble {
			switch r {
			case '"':
				inDouble = false
			case '\\':
				escaped = true
			default:
				word = append(word, string(r)...)
				started = true
			}
			continue
		}
		switch r {
		case '\\':
			escaped = true
		case '\'':
			inSingle, started = true, true
		case '"':
			inDouble, started = true, true
		case ' ', '\t', '\n', '\r':
			if started {
				if err := flush(); err != nil {
					return nil, err
				}
			}
		case '|', '&', ';', '<', '>':
			return nil, fmt.Errorf("unsupported shell operator %q", r)
		default:
			word = append(word, string(r)...)
			started = true
		}
	}
	if escaped {
		return nil, fmt.Errorf("trailing escape")
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unclosed quote")
	}
	if started {
		if err := flush(); err != nil {
			return nil, err
		}
	}
	if len(argv) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	return argv, nil
}

package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sergionius/diffmill/internal/config"
	"github.com/Sergionius/diffmill/internal/domain"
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
	JSON            bool
	RunID           engine.RunID
	Attempt         int
	Tail            int
	Follow          bool
	After           int64
	Quiet, Verbose  bool
	ContinuePartial bool
	Detect          bool
	Task            string
	TaskFile        string
	Planner         Provider
	Developer       Provider
	Reviewer        Provider
	PlannerSet      bool
	DeveloperSet    bool
	ReviewerSet     bool
	PlannerModel    *string
	DeveloperModel  *string
	ReviewerModel   *string
	PlannerEffort   *string
	DeveloperEffort *string
	ReviewerEffort  *string
	Checks          []engine.CheckSpec
	Detach          bool
	Isolated        bool
	Wait            bool
	Timeout         time.Duration
}

// ParseOptions validates CLI arguments without starting an executor or running
// any command. The task is one already-tokenized CLI argument; --check values
// are parsed as command lines without shell interpretation.
func ParseOptions(args []string) (Options, error) {
	jsonMode, filtered := extractJSONFlag(args)
	args = filtered
	for _, arg := range args {
		if arg == "--isolated" && !(len(args) >= 2 && args[0] == "run" && args[1] == "feature") {
			return Options{}, fmt.Errorf("--isolated is only valid for run feature")
		}
	}
	opts := Options{Planner: ProviderPi, Developer: ProviderPi, Reviewer: ProviderClaude, JSON: jsonMode}
	if len(args) > 0 && (args[0] == "watch" || args[0] == "findings") {
		return parseObservation(args, jsonMode)
	}
	if len(args) > 0 && args[0] == "plan" {
		if jsonMode || len(args) != 3 || args[1] != "export" {
			return Options{}, fmt.Errorf("expected plan export RUN_ID (text only)")
		}
		id := engine.RunID(args[2])
		if !id.Valid() || id == "." || id == ".." || strings.HasPrefix(args[2], "--") {
			return Options{}, fmt.Errorf("invalid run ID")
		}
		return Options{Command: "plan export", RunID: id}, nil
	}
	if len(args) >= 1 && args[0] == "init" {
		opts := Options{Command: "init", JSON: jsonMode}
		if len(args) == 2 && args[1] == "--detect" {
			opts.Detect = true
			return opts, nil
		}
		if len(args) != 1 {
			return Options{}, fmt.Errorf("init accepts only --detect")
		}
		return opts, nil
	}
	if len(args) > 0 && args[0] == "schema" {
		if len(args) != 1 {
			return Options{}, fmt.Errorf("schema accepts no arguments")
		}
		return Options{Command: "schema", JSON: jsonMode}, nil
	}
	if len(args) > 0 && (args[0] == "preflight" || args[0] == "config") {
		opts := Options{Command: args[0], JSON: jsonMode}
		start := 1
		if args[0] == "config" {
			if len(args) < 2 || (args[1] != "show" && args[1] != "validate") {
				return Options{}, fmt.Errorf("config requires show or validate")
			}
			opts.Command = "config " + args[1]
			start = 2
		}
		if len(args) > start {
			return Options{}, fmt.Errorf("unknown or unexpected argument %q", args[start])
		}
		return opts, nil
	}
	if len(args) >= 1 && args[0] == "stop" {
		opts.Command = "stop"
		if len(args) < 2 {
			return Options{}, fmt.Errorf("stop requires a run ID")
		}
		opts.RunID = engine.RunID(args[1])
		if !opts.RunID.Valid() {
			return Options{}, fmt.Errorf("invalid run ID")
		}
		if len(args) > 2 {
			return Options{}, fmt.Errorf("stop accepts only a run ID")
		}
		return opts, nil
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
			if args[i] == "--quiet" || args[i] == "--verbose" {
				if err := opts.setDisplay(args[i]); err != nil {
					return Options{}, err
				}
				continue
			}
			if args[i] == "--detach" {
				if opts.Detach {
					return Options{}, fmt.Errorf("duplicate --detach")
				}
				opts.Detach = true
				continue
			}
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
	if len(args) >= 1 && (args[0] == "status" || args[0] == "logs" || args[0] == "history" || args[0] == "recover") {
		opts.Command = args[0]
		if args[0] == "history" {
			if len(args) != 1 {
				return Options{}, fmt.Errorf("history accepts no arguments")
			}
		} else if args[0] == "status" {
			if len(args) > 2 && args[2] != "--wait" {
				return Options{}, fmt.Errorf("status accepts at most one run ID")
			}
			for i := 2; i < len(args); i++ {
				switch args[i] {
				case "--wait":
					if opts.Wait {
						return Options{}, fmt.Errorf("duplicate --wait")
					}
					opts.Wait = true
				case "--timeout":
					if i+1 >= len(args) || opts.Timeout != 0 {
						return Options{}, fmt.Errorf("invalid --timeout")
					}
					d, err := time.ParseDuration(args[i+1])
					if err != nil || d <= 0 {
						return Options{}, fmt.Errorf("timeout must be positive")
					}
					opts.Timeout = d
					i++
				default:
					return Options{}, fmt.Errorf("unknown or unexpected argument %q", args[i])
				}
			}
		} else if args[0] == "recover" {
			if len(args) != 2 {
				return Options{}, fmt.Errorf("recover requires a run ID")
			}
			opts.RunID = engine.RunID(args[1])
			if !opts.RunID.Valid() {
				return Options{}, fmt.Errorf("invalid run ID")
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
				if args[i] == "--follow" {
					if opts.Follow || opts.JSON {
						return Options{}, fmt.Errorf("--follow is a text-only flag and may appear once")
					}
					opts.Follow = true
					continue
				}
				if (args[i] != "--attempt" && args[i] != "--tail") || i+1 >= len(args) {
					return Options{}, fmt.Errorf("expected --attempt N or --tail N")
				}
				n, err := strconv.Atoi(args[i+1])
				if err != nil || n < 1 {
					return Options{}, fmt.Errorf("limit must be a positive number")
				}
				if args[i] == "--attempt" {
					if opts.Attempt != 0 {
						return Options{}, fmt.Errorf("duplicate --attempt")
					}
					opts.Attempt = n
				} else {
					if opts.Tail != 0 {
						return Options{}, fmt.Errorf("duplicate --tail")
					}
					opts.Tail = n
				}
				i++
			}
		}
		if opts.Command == "status" && len(args) >= 2 {
			opts.RunID = engine.RunID(args[1])
			if !opts.RunID.Valid() {
				return Options{}, fmt.Errorf("invalid run ID")
			}
		}
		if opts.Command == "status" && opts.Wait && !opts.RunID.Valid() {
			return Options{}, fmt.Errorf("status --wait requires a run ID")
		}
		if opts.Command == "status" && opts.Timeout != 0 && !opts.Wait {
			return Options{}, fmt.Errorf("--timeout requires --wait")
		}
		return opts, nil
	}
	opts.Command = "run"
	if len(args) < 2 || args[0] != "run" || args[1] != "feature" {
		return Options{}, fmt.Errorf("expected run feature <task>")
	}
	start := 2
	if len(args) > start && !strings.HasPrefix(args[start], "--") {
		opts.Task = args[start]
		start++
	}
	seen := map[string]bool{}
	for i := start; i < len(args); i++ {
		flag := args[i]
		switch flag {
		case "--quiet", "--verbose":
			if err := opts.setDisplay(flag); err != nil {
				return Options{}, err
			}
		case "--detach":
			if seen[flag] {
				return Options{}, fmt.Errorf("duplicate --detach")
			}
			seen[flag] = true
			opts.Detach = true
		case "--isolated":
			if seen[flag] {
				return Options{}, fmt.Errorf("duplicate --isolated")
			}
			seen[flag] = true
			opts.Isolated = true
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
		case "--planner-effort", "--developer-effort", "--reviewer-effort":
			if seen[flag] {
				return Options{}, fmt.Errorf("duplicate %s", flag)
			}
			seen[flag] = true
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return Options{}, fmt.Errorf("missing value for %s", flag)
			}
			value := args[i+1]
			if err := domain.ValidateEffort(value); err != nil {
				return Options{}, fmt.Errorf("%s: %w", flag, err)
			}
			switch flag {
			case "--planner-effort":
				opts.PlannerEffort = &value
			case "--developer-effort":
				opts.DeveloperEffort = &value
			case "--reviewer-effort":
				opts.ReviewerEffort = &value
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
		case "--task-file":
			if seen[flag] {
				return Options{}, fmt.Errorf("duplicate %s", flag)
			}
			seen[flag] = true
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return Options{}, fmt.Errorf("missing value for %s", flag)
			}
			opts.TaskFile = args[i+1]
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
	if (strings.TrimSpace(opts.Task) == "") == (opts.TaskFile == "") {
		return Options{}, fmt.Errorf("provide exactly one task source: positional task or --task-file PATH|-")
	}
	return opts, nil
}

func (o *Options) setDisplay(flag string) error {
	if o.Quiet || o.Verbose || o.JSON {
		return fmt.Errorf("choose only one of --quiet, --verbose or --json")
	}
	o.Quiet, o.Verbose = flag == "--quiet", flag == "--verbose"
	return nil
}

func extractJSONFlag(args []string) (bool, []string) {
	var out []string
	jsonMode := false
	valueFlag := map[string]bool{"--planner": true, "--developer": true, "--reviewer": true, "--planner-model": true, "--developer-model": true, "--reviewer-model": true, "--planner-effort": true, "--developer-effort": true, "--reviewer-effort": true, "--check": true, "--task-file": true, "--attempt": true, "--tail": true, "--timeout": true}
	for i := 0; i < len(args); i++ {
		if args[i] == "--json" {
			jsonMode = true
			continue
		}
		out = append(out, args[i])
		if valueFlag[args[i]] && i+1 < len(args) {
			i++
			out = append(out, args[i])
		}
	}
	return jsonMode, out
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
	out.PlannerEffort, out.DeveloperEffort, out.ReviewerEffort = o.PlannerEffort, o.DeveloperEffort, o.ReviewerEffort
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

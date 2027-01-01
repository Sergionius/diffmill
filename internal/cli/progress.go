package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/mattn/go-isatty"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

// The terminal is a transient view. Neither provider commentary nor tool
// parameters belong in the persisted event stream or the JSON contract.
type liveProgress struct {
	out                 io.Writer
	cfg                 engine.RunConfig
	checks              []engine.CheckSpec
	tty, color, verbose bool
	mu                  sync.Mutex
	stage               engine.StageKind
	label               string
	since               time.Time
	frame               int
	tools               int
	done                chan struct{}
	stopped             chan struct{}
}

func terminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && isatty.IsTerminal(f.Fd()) && os.Getenv("TERM") != "dumb"
}

func startProgress(ctx context.Context, w io.Writer, o Options, deps Dependencies) (context.Context, *liveProgress) {
	if o.JSON || o.Quiet || o.Detach || deps.Persistence == nil || w == nil {
		return ctx, nil
	}
	p := &liveProgress{out: w, cfg: deps.RunConfig, checks: deps.Checks, verbose: o.Verbose}
	p.tty = terminal(w)
	_, noColor := os.LookupEnv("NO_COLOR")
	p.color = p.tty && !noColor
	if p.tty {
		p.done, p.stopped = make(chan struct{}), make(chan struct{})
		go p.animate()
	}
	return engine.WithProgress(ctx, p.event), p
}

func (p *liveProgress) stop() {
	if p == nil || !p.tty {
		return
	}
	close(p.done)
	<-p.stopped
	p.clear()
}

func (p *liveProgress) animate() {
	defer close(p.stopped)
	t := time.NewTicker(150 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-t.C:
			p.mu.Lock()
			if p.stage != "" {
				frames := [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
				fmt.Fprintf(p.out, "\r\033[2K          %s %s  %s", frames[p.frame%len(frames)], p.label, elapsed(time.Since(p.since)))
				p.frame++
			}
			p.mu.Unlock()
		}
	}
}

func elapsed(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	if d < time.Minute {
		return d.Truncate(time.Second).String()
	}
	return durationText(d)
}

func (p *liveProgress) clear() {
	if p.tty {
		fmt.Fprint(p.out, "\r\033[2K")
	}
}

func (p *liveProgress) line(mark, color, text string) {
	p.clear()
	if p.color {
		mark = "\033[" + color + "m" + mark + "\033[0m"
	}
	fmt.Fprintf(p.out, "%s  %s %s\n", time.Now().Format("15:04:05"), mark, text)
}

func stageName(k engine.StageKind) string {
	switch k {
	case "commit":
		return "Git commit"
	case "push":
		return "Git push"
	case engine.StagePlan:
		return "Planner"
	case engine.StageImplement:
		return "Developer"
	case engine.StageFix:
		return "Fix"
	case engine.StageReview:
		return "Reviewer"
	case engine.StageCheck:
		return "Check"
	case engine.StageBaseline:
		return "Baseline"
	default:
		return "Stage"
	}
}

// Never echo arbitrary argv: even the executable can contain credentials.
func checkLabel(argv []string) string {
	for _, known := range [][]string{{"make", "check"}, {"git", "diff", "--check"}, {"go", "test", "./..."}, {"go", "vet", "./..."}} {
		if slices.Equal(argv, known) {
			return strings.Join(known, " ")
		}
	}
	return ""
}

func (p *liveProgress) begin(e engine.Progress) {
	p.since, p.stage, p.label = time.Now(), e.Stage, stageName(e.Stage)
	p.tools = 0
	var model, effort string
	switch e.Stage {
	case engine.StagePlan:
		model, effort = p.cfg.PlannerModel, p.cfg.PlannerEffort
	case engine.StageReview:
		model, effort = p.cfg.ReviewerModel, p.cfg.ReviewerEffort
	case engine.StageImplement, engine.StageFix:
		model, effort = p.cfg.DeveloperModel, p.cfg.DeveloperEffort
		if e.Stage == engine.StageFix {
			fix := e.FixNumber
			if fix == 0 {
				fix = e.Attempt - 1
			}
			p.label += fmt.Sprintf(" %d/%d", fix, p.cfg.MaxFixes)
		}
	case engine.StageBaseline, engine.StageCheck:
		if n := e.CheckNumber; n > 0 && n <= len(p.checks) {
			p.label += fmt.Sprintf(" %d/%d", n, len(p.checks))
			model = checkLabel(p.checks[n-1].Argv)
		}
	}
	if e.TaskCount > 0 && e.Stage != engine.StageBaseline {
		if e.TaskIndex == e.TaskCount {
			p.label += " · integration"
		} else {
			p.label += fmt.Sprintf(" · task %d/%d", e.TaskIndex+1, e.TaskCount)
		}
	}
	title := p.label
	if model != "" {
		title += " · " + preview(model)
	}
	if effort != "" {
		title += " · " + preview(effort)
	}
	if e.Attempt > 1 {
		title += fmt.Sprintf(" · attempt %d", e.Attempt)
	}
	p.line("▶", "1;36", title)
}

func (p *liveProgress) event(e engine.Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.Status == engine.InvocationStarted {
		p.begin(e)
		return
	}
	if p.stage == "" {
		return
	}
	if e.Status == "" {
		if e.Tool != "" {
			p.tool(e)
		} else if p.tty && e.Message != "" {
			p.line("│", "2", preview(e.Message))
		}
		return
	}
	mark, color, result := "✓", "32", "completed"
	switch {
	case e.Status == engine.InvocationInterrupted:
		mark, color, result = "!", "33", "interrupted"
	case e.Status != engine.InvocationConfirmed:
		mark, color, result = "✗", "31", "failed"
	case e.MissingOutputs > 0:
		mark, color, result = "↻", "33", fmt.Sprintf("incomplete · missing tracked outputs: %d", e.MissingOutputs)
	case e.Skipped:
		mark, color, result = "–", "33", "skipped"
	case e.Verdict == domain.RequestChanges:
		mark, color, result = "↻", "33", fmt.Sprintf("requested changes · findings: %d", len(e.Findings))
	case e.Verdict == domain.Approve:
		result = "approved"
	case e.Comparison != "":
		result = fmt.Sprintf("%s · exit %d", e.Comparison, e.ExitCode)
		if e.Comparison == "coverage_loss" || e.Comparison == "regression" {
			mark, color = "✗", "31"
		} else if e.Comparison == "baseline_only" {
			mark, color = "!", "33"
		}
	case p.stage == engine.StageBaseline:
		result = fmt.Sprintf("recorded · exit %d", e.ExitCode)
	case p.stage == engine.StageCheck:
		result = "passed"
		if e.ExitCode != 0 {
			mark, color, result = "✗", "31", fmt.Sprintf("failed · exit %d", e.ExitCode)
		}
	}
	if p.verbose && p.tools > 0 {
		result += fmt.Sprintf(" · tools: %d", p.tools)
	}
	p.line(mark, color, p.label+" · "+result+" · "+elapsed(time.Since(p.since)))
	if p.tty {
		for i, finding := range e.Findings {
			if i >= 3 && !p.verbose {
				p.line("│", "2", fmt.Sprintf("%d more findings", len(e.Findings)-i))
				break
			}
			p.line("│", "33", preview(finding))
		}
	}
	p.stage = ""
}

// Keep redirected reports compatible; only collapse stages the terminal has
// already shown (or when explicitly asked for a compact report).
func (p *liveProgress) compact(out io.Writer, quiet bool, result engine.Result) engine.Result {
	if !quiet && (p == nil || !p.tty || !terminal(out)) {
		return result
	}
	fmt.Fprint(out, reportEvidenceSummary(result.History))
	result.History = nil
	return result
}

func (p *liveProgress) tool(e engine.Progress) {
	p.tools++
	var action string
	switch e.Tool {
	case "read":
		action = "Reading"
	case "write":
		action = "Writing"
	case "edit":
		action = "Editing"
	case "grep", "rg", "find", "glob", "ls":
		action = e.Tool
		if p.tty && e.Pattern != "" {
			action += fmt.Sprintf(" %q", preview(e.Pattern))
		}
	case "bash", "shell", "command_execution":
		action = "Running shell"
		if p.tty && e.Command != "" {
			action = "Running " + commandPreview(e.Command)
		}
	case "file_change":
		action = "Editing files"
	case "web_search_call":
		action = "Searching the web"
	default:
		action = "Using tool"
		if p.tty {
			action = "Using " + preview(e.Tool)
		}
	}
	if p.tty && e.Path != "" {
		path := filepath.Clean(e.Path)
		if !filepath.IsLocal(path) {
			path = filepath.Base(path)
		}
		action += " " + preview(path)
	}
	if p.verbose {
		action = fmt.Sprintf("tool %d · %s", p.tools, action)
	}
	if p.tty || p.verbose {
		p.line("│", "2", action)
	}
}

// Show simple development commands, not arbitrary shell payloads, environment
// assignments or inline scripts. Never parse by executing the supplied command.
var simpleCommand = regexp.MustCompile(`^(go|gofmt|git|make|rg|grep|ls|find|pwd|head|tail|wc|cat|diffmill|\./bin/diffmill)( [a-zA-Z0-9_./:*@+-]+| -count=[0-9]+)*$`)
var executableName = regexp.MustCompile(`^[a-zA-Z0-9_./+-]+$`)

func commandPreview(command string) string {
	command = strings.TrimSpace(command)
	if sensitivePreview.MatchString(command) {
		return "[redacted]"
	}
	parts := strings.Split(command, "&&")
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if !simpleCommand.MatchString(part) {
			words := strings.Fields(part)
			if len(words) == 0 || !executableName.MatchString(words[0]) {
				return "[redacted]"
			}
			part = filepath.Base(words[0]) + " …"
		}
		parts[i] = part
	}
	return preview(strings.Join(parts, " && "))
}

var sensitivePreview = regexp.MustCompile(`(?i)(secret|password|passwd|authorization|cookie|bearer|token|api[_-]?key|private key|sk-[a-z0-9]|gh[pousr]_|://|\.env\b)`)

func preview(text string) string {
	if sensitivePreview.MatchString(text) {
		return "[redacted]"
	}
	text = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 180 {
		return string(r[:179]) + "…"
	}
	return text
}

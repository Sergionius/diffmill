package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Sergionius/diffmill/internal/config"
)

var (
	ErrProjectConfigNotTrusted = errors.New("project configuration is not trusted")
	ErrProjectConfigChanged    = errors.New("project configuration changed while trust was requested")
)

type TrustDetails struct {
	Project              string
	Config               string
	Hash                 string
	SourceTree           string
	MaxFixes             int
	AutoCommit, AutoPush bool
	AutoSavePlan         bool
	StepLimit            string
	Agents               []TrustAgent
	Checks               [][]string
	CheckDetails         []TrustCheck
}

type TrustCheck struct {
	Command   []string
	Processor []string
}

type TrustAgent struct {
	Role, Engine, Model string
	Effort              *string
}

type TrustIO struct {
	In          io.Reader
	Out         io.Writer
	Interactive bool
}

// EnsureTrusted returns without prompting for an already-approved exact
// snapshot. It never trusts a project merely because its contents match a
// record for another canonical root.
func EnsureTrusted(ctx context.Context, store config.TrustStore, snapshot config.Snapshot, details TrustDetails, ioSet TrustIO) error {
	var trusted bool
	var trustErr error
	if details.SourceTree != "" {
		trusted, trustErr = store.TrustedWithSourceTree(details.Project, snapshot.Hash(), details.SourceTree)
	} else {
		trusted, trustErr = store.Trusted(details.Project, snapshot.Hash())
	}
	if trusted && trustErr == nil {
		return nil
	}
	if !ioSet.Interactive || ioSet.In == nil || ioSet.Out == nil {
		return ErrProjectConfigNotTrusted
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	prompt := bufio.NewWriter(ioSet.Out)
	printTrustPrompt(prompt, details)
	if err := prompt.Flush(); err != nil {
		return ErrProjectConfigNotTrusted
	}
	answer, err := readAnswer(ctx, ioSet.In)
	if err != nil {
		return err
	}
	if !isYes(answer) {
		return ErrProjectConfigNotTrusted
	}
	current, err := config.ReadSnapshot(snapshot.Path)
	if err != nil {
		return ErrProjectConfigChanged
	}
	if current.Hash() != snapshot.Hash() {
		return ErrProjectConfigChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var saveErr error
	if details.SourceTree != "" {
		saveErr = store.SaveWithSourceTree(details.Project, snapshot.Hash(), details.SourceTree)
	} else {
		saveErr = store.Save(details.Project, snapshot.Hash())
	}
	if err := saveErr; err != nil {
		return fmt.Errorf("save project trust: %w", err)
	}
	return nil
}

func printTrustPrompt(w io.Writer, d TrustDetails) {
	fmt.Fprintln(w, "Project configuration is not trusted.")
	fmt.Fprintf(w, "\nProject: %s\nConfig:  %s\nSHA-256: %s\n", quote(d.Project), quote(d.Config), d.Hash)
	if d.SourceTree != "" {
		fmt.Fprintf(w, "Source tree: %s\n", quote(d.SourceTree))
	}
	fmt.Fprintln(w, "\nProject agents:")
	for _, a := range d.Agents {
		fmt.Fprintf(w, "  %s: engine=%s model=%s", quote(a.Role), quote(a.Engine), quote(a.Model))
		if a.Effort != nil {
			fmt.Fprintf(w, " effort=%s", quote(*a.Effort))
		}
		fmt.Fprintln(w)
	}
	if d.AutoCommit {
		fmt.Fprintln(w, "\nAuto-commit accepted changes (runs Git hooks): yes")
	}
	if d.AutoPush {
		fmt.Fprintln(w, "Auto-push to current branch upstream (publishes local commits): yes")
	}
	if d.AutoSavePlan {
		fmt.Fprintln(w, "\nSave plan: docs/plans/ (local Markdown)")
	}
	fmt.Fprintf(w, "\nLimits: max_fixes=%d step_timeout=%s\n", d.MaxFixes, quote(d.StepLimit))
	fmt.Fprintln(w, "\nProject checks:")
	if len(d.CheckDetails) > 0 {
		for _, check := range d.CheckDetails {
			mode := "strict"
			if len(check.Processor) > 0 {
				mode = "baseline"
			}
			fmt.Fprintf(w, "  %s\n     mode: %s\n", quoteArgv(check.Command), mode)
			if len(check.Processor) > 0 {
				fmt.Fprintf(w, "     processor: %s\n", quoteArgv(check.Processor))
			}
		}
	} else if len(d.Checks) == 0 {
		fmt.Fprintln(w, "  (none)")
	} else {
		for _, argv := range d.Checks {
			fmt.Fprintf(w, "  %s\n", quoteArgv(argv))
		}
	}
	if len(d.CheckDetails) > 0 {
		for _, check := range d.CheckDetails {
			if len(check.Processor) > 0 {
				fmt.Fprintln(w, "\nBaseline-enabled checks run before implementation.")
				fmt.Fprintln(w, "Processors receive the complete check stdout/stderr.")
				fmt.Fprintln(w, "A successful run may finish as accepted_with_baseline when only baseline errors remain.")
				break
			}
		}
	}
	fmt.Fprintln(w, "\nThese commands will run with your user permissions.")
	fmt.Fprint(w, "\nTrust this configuration? [y/N] ")
}

func quote(value string) string { return strconv.Quote(value) }
func quoteArgv(argv []string) string {
	parts := make([]string, len(argv))
	for i, arg := range argv {
		parts[i] = strconv.Quote(arg)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func readAnswer(ctx context.Context, r io.Reader) (string, error) {
	ch := make(chan struct {
		value string
		err   error
	}, 1)
	go func() {
		s := bufio.NewScanner(r)
		if !s.Scan() {
			ch <- struct {
				value string
				err   error
			}{"", s.Err()}
			return
		}
		ch <- struct {
			value string
			err   error
		}{s.Text(), nil}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case result := <-ch:
		if result.err != nil {
			return "", result.err
		}
		return strings.TrimSpace(result.value), nil
	}
}

func isYes(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return value == "y" || value == "yes"
}

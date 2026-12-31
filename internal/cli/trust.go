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
	Project   string
	Config    string
	Hash      string
	MaxFixes  int
	StepLimit string
	Agents    []TrustAgent
	Checks    [][]string
}

type TrustAgent struct{ Role, Engine, Model string }

type TrustIO struct {
	In          io.Reader
	Out         io.Writer
	Interactive bool
}

// EnsureTrusted returns without prompting for an already-approved exact
// snapshot. It never trusts a project merely because its contents match a
// record for another canonical root.
func EnsureTrusted(ctx context.Context, store config.TrustStore, snapshot config.Snapshot, details TrustDetails, ioSet TrustIO) error {
	if ok, err := store.Trusted(details.Project, snapshot.Hash()); err == nil && ok {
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
	if err := store.Save(details.Project, snapshot.Hash()); err != nil {
		return fmt.Errorf("save project trust: %w", err)
	}
	return nil
}

func printTrustPrompt(w io.Writer, d TrustDetails) {
	fmt.Fprintln(w, "Project configuration is not trusted.")
	fmt.Fprintf(w, "\nProject: %s\nConfig:  %s\nSHA-256: %s\n", quote(d.Project), quote(d.Config), d.Hash)
	fmt.Fprintln(w, "\nProject agents:")
	for _, a := range d.Agents {
		fmt.Fprintf(w, "  %s: engine=%s model=%s\n", quote(a.Role), quote(a.Engine), quote(a.Model))
	}
	fmt.Fprintf(w, "\nLimits: max_fixes=%d step_timeout=%s\n", d.MaxFixes, quote(d.StepLimit))
	fmt.Fprintln(w, "\nProject checks:")
	if len(d.Checks) == 0 {
		fmt.Fprintln(w, "  (none)")
	} else {
		for _, argv := range d.Checks {
			fmt.Fprintf(w, "  %s\n", quoteArgv(argv))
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

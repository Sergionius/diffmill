package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestExitCode(t *testing.T) {
	for _, tc := range []struct {
		state domain.State
		code  int
	}{
		{domain.Accepted, 0}, {domain.Rejected, 1}, {domain.Failed, 1},
		{domain.Unverified, 3}, {domain.Interrupted, 130},
	} {
		if got := ExitCode(tc.state); got != tc.code {
			t.Errorf("state=%s: got %d, want %d", tc.state, got, tc.code)
		}
	}
}

func TestRunRejectsInvalidSyntaxBeforeDependencies(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"run", "unknown", "task"}, t.TempDir(), &out, &errOut, engine.Dependencies{})
	if code != 2 || !strings.Contains(errOut.String(), "run feature <task>") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

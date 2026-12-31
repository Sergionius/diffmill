package main

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/config"
)

func TestTrustPromptUsesResolvedLimitsAndProjectChecksOnly(t *testing.T) {
	doc, err := config.DecodeProject([]byte(integrationProjectYAML))
	if err != nil {
		t.Fatal(err)
	}
	e := config.EffectiveConfig{MaxFixes: 4, StepTimeout: 45 * time.Second, Checks: []config.Check{{Argv: []string{"private-cli-argument"}}}}
	d := trustDetailsForResolved(e, &projectConfiguration{Document: doc})
	if d.MaxFixes != 4 || d.StepLimit != "45s" || len(d.Checks) != 1 || d.Checks[0][0] != "fake-check" {
		t.Fatalf("incorrect trust details: %+v", d)
	}
	if trustInput(os.Stdin, io.Discard).Interactive {
		t.Fatal("redirected output allowed")
	}
}

func TestM4TrustIsRootAndByteSpecific(t *testing.T) {
	contents := []byte("version: 1\n")
	roots := []string{t.TempDir(), t.TempDir()}
	stores := make([]config.TrustStore, 2)
	for i, root := range roots {
		path := root + "/diffmill.yaml"
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
		snapshot, err := config.ReadSnapshot(path)
		if err != nil {
			t.Fatal(err)
		}
		stores[i] = config.NewTrustStore(t.TempDir())
		if err := stores[i].Save(root, snapshot.Hash()); err != nil {
			t.Fatal(err)
		}
	}
	second, err := config.ReadSnapshot(roots[1] + "/diffmill.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := stores[0].Trusted(roots[1], second.Hash()); err == nil || ok {
		t.Fatalf("trust crossed repository roots: ok=%v err=%v", ok, err)
	}
	if err := os.WriteFile(roots[0]+"/diffmill.yaml", []byte("version: 1\n# changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	changed, _ := config.ReadSnapshot(roots[0] + "/diffmill.yaml")
	if ok, err := stores[0].Trusted(roots[0], changed.Hash()); err == nil || ok {
		t.Fatalf("comment change retained trust: ok=%v err=%v", ok, err)
	}
}

func TestM4TrustRejectsRedirectedInputAndCancellation(t *testing.T) {
	root := t.TempDir()
	path := root + "/diffmill.yaml"
	if err := os.WriteFile(path, []byte("version: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := config.ReadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	store := config.NewTrustStore(t.TempDir())
	details := cli.TrustDetails{Project: root, Config: path, Hash: snapshot.Hash()}
	if err := cli.EnsureTrusted(context.Background(), store, snapshot, details, cli.TrustIO{In: strings.NewReader("y\n"), Out: io.Discard}); err == nil {
		t.Fatal("redirected input established trust")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := cli.EnsureTrusted(ctx, store, snapshot, details, cli.TrustIO{In: strings.NewReader("y\n"), Out: io.Discard, Interactive: true}); err == nil {
		t.Fatal("cancelled trust prompt succeeded")
	}
}

func TestM4NonInteractiveProjectFailureExplainsRecovery(t *testing.T) {
	dir := newProductionRepository(t)
	installProjectConfig(t, dir, integrationProjectYAML)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	code, out, _ := runInDirectory(t, dir, "run", "feature", "noninteractive")
	if code != 1 || !strings.Contains(out, "confirm it in an interactive terminal") || !strings.Contains(out, "retry your command") {
		t.Fatalf("code=%d output=%q", code, out)
	}
}

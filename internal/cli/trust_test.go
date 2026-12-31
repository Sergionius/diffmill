package cli

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/config"
)

func TestEnsureTrustedPromptsAndPersistsExactSnapshot(t *testing.T) {
	root := t.TempDir()
	path := root + "/diffmill.yaml"
	if err := writeFile(path, []byte("version: 1\n")); err != nil {
		t.Fatal(err)
	}
	snapshot, err := config.ReadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	store := config.NewTrustStore(t.TempDir())
	var out strings.Builder
	err = EnsureTrusted(context.Background(), store, snapshot, TrustDetails{Project: root, Config: path, Hash: snapshot.Hash(), SourceTree: "tree-exact", Agents: []TrustAgent{{Role: "planner", Engine: "pi", Model: "pi/model"}}, Checks: [][]string{{"go", "test", "./..."}, {"x\n", "a\t"}}}, TrustIO{In: strings.NewReader("y\n"), Out: &out, Interactive: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "SHA-256:") || !strings.Contains(out.String(), `Source tree: "tree-exact"`) || !strings.Contains(out.String(), `x\n`) || !strings.Contains(out.String(), `a\t`) {
		t.Fatalf("prompt=%q", out.String())
	}
	out.Reset()
	if err := EnsureTrusted(context.Background(), config.NewTrustStore(t.TempDir()), snapshot, TrustDetails{Project: root, Config: path, Hash: snapshot.Hash(), CheckDetails: []TrustCheck{{Command: []string{"make", "test"}, Processor: []string{"parse"}}}}, TrustIO{In: strings.NewReader("n\n"), Out: &out, Interactive: true}); err == nil || !strings.Contains(out.String(), "mode: baseline") || !strings.Contains(out.String(), "Processors receive") {
		t.Fatalf("baseline prompt=%q err=%v", out.String(), err)
	}
	if ok, err := store.TrustedWithSourceTree(root, snapshot.Hash(), "tree-exact"); err != nil || !ok {
		t.Fatalf("trusted=%v err=%v", ok, err)
	}
	if err := EnsureTrusted(context.Background(), store, snapshot, TrustDetails{Project: root, SourceTree: "tree-exact"}, TrustIO{In: strings.NewReader("n\n"), Out: io.Discard, Interactive: true}); err != nil {
		t.Fatalf("repeat trust prompted or failed: %v", err)
	}
}

func TestEnsureTrustedRejectsNonInteractiveAndChangedFile(t *testing.T) {
	root := t.TempDir()
	path := root + "/diffmill.yaml"
	if err := writeFile(path, []byte("one")); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := config.ReadSnapshot(path)
	store := config.NewTrustStore(t.TempDir())
	details := TrustDetails{Project: root, Config: path, Hash: snapshot.Hash()}
	if err := EnsureTrusted(context.Background(), store, snapshot, details, TrustIO{In: strings.NewReader("y\n"), Out: io.Discard}); err == nil {
		t.Fatal("noninteractive prompt succeeded")
	}
	if err := writeFile(path, []byte("two")); err != nil {
		t.Fatal(err)
	}
	if err := EnsureTrusted(context.Background(), store, snapshot, details, TrustIO{In: strings.NewReader("y\n"), Out: io.Discard, Interactive: true}); err == nil {
		t.Fatal("changed file trusted")
	}
}

func TestEnsureTrustedRejectsNoAndEOF(t *testing.T) {
	root := t.TempDir()
	path := root + "/diffmill.yaml"
	_ = writeFile(path, []byte("x"))
	snapshot, _ := config.ReadSnapshot(path)
	for _, input := range []string{"n\n", ""} {
		if err := EnsureTrusted(context.Background(), config.NewTrustStore(t.TempDir()), snapshot, TrustDetails{Project: root}, TrustIO{In: strings.NewReader(input), Out: io.Discard, Interactive: true}); err == nil {
			t.Fatal("rejection succeeded")
		}
	}
}

func writeFile(path string, data []byte) error { return os.WriteFile(path, data, 0o600) }

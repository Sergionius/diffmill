package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureDiffmillExcludedIsIdempotentAndPreservesGitignore(t *testing.T) {
	dir := gitTestRepo(t)
	gitignore := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(gitignore, []byte("*.local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := "*.local\n"
	root, err := (Workspace{}).EnsureDiffmillExcluded(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	wantRoot, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if root != wantRoot {
		t.Fatalf("root=%q, want %q", root, wantRoot)
	}
	root, err = (Workspace{}).EnsureDiffmillExcluded(context.Background(), filepath.Dir(filepath.Join(dir, "greeting.txt")))
	if err != nil {
		t.Fatal(err)
	}
	if root != wantRoot {
		t.Fatalf("nested root=%q, want %q", root, wantRoot)
	}
	if got, err := os.ReadFile(gitignore); err != nil || string(got) != before {
		t.Fatalf(".gitignore changed: %q, %v", got, err)
	}
	path, _, err := command(context.Background(), dir, nil, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, strings.TrimSpace(path)))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "/.diffmill/") != 1 {
		t.Fatalf("rule not idempotent: %q", data)
	}
}

func TestEnsureDiffmillExcludedRejectsTrackedAndSymlinkConflicts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T, string)
	}{
		{"tracked", func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, ".diffmill"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, ".diffmill", "x"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitTest(t, dir, "add", ".diffmill")
		}},
		{"symlink", func(t *testing.T, dir string) {
			if err := os.Symlink(t.TempDir(), filepath.Join(dir, ".diffmill")); err != nil {
				t.Fatal(err)
			}
		}},
		{"file", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, ".diffmill"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := gitTestRepo(t)
			tc.setup(t, dir)
			if _, err := (Workspace{}).EnsureDiffmillExcluded(context.Background(), dir); err == nil {
				t.Fatal("accepted unsafe .diffmill conflict")
			}
		})
	}
}

func TestEnsureDiffmillExcludedDoesNotLoseConcurrentRule(t *testing.T) {
	dir := gitTestRepo(t)
	path, _, err := command(context.Background(), dir, nil, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		t.Fatal(err)
	}
	exclude := filepath.Join(dir, strings.TrimSpace(path))
	if err := os.WriteFile(exclude, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Workspace{}).EnsureDiffmillExcluded(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exclude)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "one\n") || !strings.Contains(string(data), "/.diffmill/\n") {
		t.Fatalf("lost exclusion rule: %q", data)
	}
}

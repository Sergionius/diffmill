package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitReviewedTree(t *testing.T) {
	for _, mode := range []string{"commit", "index", "workspace", "veto", "hook-edit"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			dir := gitTestRepo(t)
			w := Workspace{}
			b, err := w.Baseline(ctx, dir)
			if err != nil {
				t.Fatal(err)
			}
			p, err := NewPublisher(ctx, b.Root, false)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "greeting.txt")
			if err := os.WriteFile(path, []byte("reviewed\n"), 0644); err != nil {
				t.Fatal(err)
			}
			s, err := w.Snapshot(ctx, dir, b)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "index":
				gitTest(t, dir, "add", "greeting.txt")
			case "workspace":
				if err := os.WriteFile(path, []byte("late\n"), 0644); err != nil {
					t.Fatal(err)
				}
			case "veto", "hook-edit":
				hook := "exit 1"
				if mode == "hook-edit" {
					hook = "echo modified > greeting.txt; git add greeting.txt"
				}
				if err := os.WriteFile(filepath.Join(dir, ".git", "hooks", "pre-commit"), []byte("#!/bin/sh\n"+hook+"\n"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			read := func(args ...string) string {
				out, _, err := command(ctx, dir, nil, args...)
				if err != nil {
					t.Fatal(err)
				}
				return strings.TrimSpace(out)
			}
			index := read("write-tree")
			sha, err := p.Commit(ctx, b, s, []string{"greeting.txt"}, "test-run")
			if mode == "commit" {
				if err != nil || sha != read("rev-parse", "HEAD") || read("write-tree") != s.ID || read("status", "--porcelain") != "" {
					t.Fatal(sha, err, read("status", "--porcelain"))
				}
			} else if err == nil || sha != "" || read("write-tree") != index || (mode != "hook-edit" && read("rev-parse", "HEAD") != b.Head) {
				t.Fatal(mode, sha, err)
			}
		})
	}
}

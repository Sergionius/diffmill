package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/config"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestInitFromNestedDirectory(t *testing.T) {
	root := t.TempDir()
	if out, err := exec.Command("git", "init", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	nested := filepath.Join(root, "nested", "child")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := cliRunAt(t, nested, &out, &errOut)
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	path := filepath.Join(root, "diffmill.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.DecodeProject(data); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".diffmill")); !os.IsNotExist(err) {
		t.Fatalf("runtime storage exists: %v", err)
	}
	if !strings.Contains(out.String(), path) {
		t.Fatalf("instruction=%q", out.String())
	}
	before := string(data)
	out.Reset()
	errOut.Reset()
	if code = cliRunAt(t, nested, &out, &errOut); code == 0 {
		t.Fatal("repeat init succeeded")
	}
	after, _ := os.ReadFile(path)
	if string(after) != before {
		t.Fatal("repeat init changed file")
	}
}

func TestInitWithoutGit(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if code := cliRunAt(t, dir, &out, &errOut); code == 0 || !strings.Contains(out.String(), "state: failed") {
		t.Fatalf("code=%d out=%q", code, out.String())
	}
}

func cliRunAt(t *testing.T, dir string, out, errOut *bytes.Buffer) int {
	t.Helper()
	return cli.Run(context.Background(), []string{"init"}, dir, version, out, errOut, engine.Dependencies{})
}

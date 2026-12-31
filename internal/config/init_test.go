package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCreateProjectConfigAndRepeat(t *testing.T) {
	root := t.TempDir()
	path, err := CreateProjectConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeProject(data); err != nil {
		t.Fatalf("template: %v", err)
	}
	if !strings.Contains(string(data), "processor: [./scripts/diffmill-process]") {
		t.Fatal("template missing commented processor example")
	}
	if _, err := CreateProjectConfig(root); err == nil {
		t.Fatal("repeat init succeeded")
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(data) {
		t.Fatal("existing file changed")
	}
}

func TestCreateProjectConfigDoesNotFollowExistingSymlink(t *testing.T) {
	root, target := t.TempDir(), filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "diffmill.yaml")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateProjectConfig(root); err == nil {
		t.Fatal("symlink accepted")
	}
	got, _ := os.ReadFile(target)
	if string(got) != "keep" {
		t.Fatal("symlink target changed")
	}
}

func TestCreateProjectConfigConcurrent(t *testing.T) {
	root := t.TempDir()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := CreateProjectConfig(root); results <- err }()
	}
	wg.Wait()
	close(results)
	var successes int
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("successful creators=%d", successes)
	}
}

func TestCreateProjectConfigRequiresExistingRoot(t *testing.T) {
	_, err := CreateProjectConfig(filepath.Join(t.TempDir(), "missing"))
	if err == nil || errors.Is(err, os.ErrExist) {
		t.Fatalf("err=%v", err)
	}
}

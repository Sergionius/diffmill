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

func TestCreateProjectConfigDetectedPrefersMakeCheck(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Makefile"), []byte("check:\n\techo ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path, suggestions, err := CreateProjectConfigDetected(root)
	if err != nil || strings.Join(suggestions, " ") != "make check" {
		t.Fatalf("path=%q suggestions=%v err=%v", path, suggestions, err)
	}
	project, err := DecodeProject(mustReadInit(t, path))
	if err != nil || strings.Join(project.Workflows.Feature.Steps[2].Run, " ") != "make check" {
		t.Fatalf("project=%+v err=%v", project, err)
	}
}

func TestCreateProjectConfigDetectedNoMatchAndRepeatPreserveFile(t *testing.T) {
	root := t.TempDir()
	path, suggestions, err := CreateProjectConfigDetected(root)
	if err != nil || len(suggestions) != 0 {
		t.Fatalf("suggestions=%v err=%v", suggestions, err)
	}
	before := mustReadInit(t, path)
	project, err := DecodeProject(before)
	if err != nil {
		t.Fatal(err)
	}
	if len(project.Workflows.Feature.Steps) != 3 {
		t.Fatalf("unreliable detection added a check: %+v", project.Workflows.Feature.Steps)
	}
	if _, _, err := CreateProjectConfigDetected(root); err == nil {
		t.Fatal("repeat init succeeded")
	}
	after := mustReadInit(t, path)
	if string(after) != string(before) {
		t.Fatal("repeat init modified existing file")
	}
}

func mustReadInit(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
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

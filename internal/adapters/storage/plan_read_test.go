package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
	"golang.org/x/sys/unix"
)

const savedPlan = `{"plan":"private-sentinel","outputs":[{"path":"one","kind":"tracked"},{"path":"two","kind":"tracked"}],"tasks":[{"goal":"first","acceptance":["a"],"outputs":["one"]},{"goal":"second","acceptance":["b"],"outputs":["two"]}]}`

func planFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, ".diffmill/runs/synthetic/plan.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(savedPlan), 0600); err != nil {
		t.Fatal(err)
	}
	return root, path
}

func TestReadPlanValidation(t *testing.T) {
	root, path := planFixture(t)
	plan, err := ReadPlan(root, "synthetic")
	if err != nil || len(plan.Tasks) != 2 || plan.Tasks[1].Goal != "second" {
		t.Fatal(plan, err)
	}
	for _, id := range []engine.RunID{"", ".", "..", "../synthetic", "missing"} {
		if _, err := ReadPlan(root, id); err == nil {
			t.Fatalf("accepted ID %q", id)
		}
	}
	for name, data := range map[string]string{
		"truncated":       savedPlan[:len(savedPlan)-1],
		"trailing":        savedPlan + `{}`,
		"reserved":        strings.ReplaceAll(savedPlan, "one", ".diffmill/file"),
		"escape":          strings.ReplaceAll(savedPlan, "one", "../file"),
		"duplicate":       `{"plan":"private-sentinel","outputs":[{"path":"one","kind":"tracked"},{"path":"one","kind":"tracked"}]}`,
		"task overlap":    strings.Replace(savedPlan, `["two"]`, `["one"]`, 1),
		"local required":  strings.Replace(savedPlan, "tracked", "local", 1),
		"empty criterion": strings.Replace(savedPlan, `["a"]`, `[" "]`, 1),
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadPlan(root, "synthetic"); err == nil || got.Plan != "" || strings.Contains(err.Error(), "private-sentinel") {
			t.Errorf("%s: invalid data accepted or disclosed", name)
		}
	}
}

func TestReadPlanRejectsUnsafeComponents(t *testing.T) {
	for _, component := range []string{".diffmill", ".diffmill/runs", ".diffmill/runs/synthetic", ".diffmill/runs/synthetic/plan.json"} {
		t.Run(component, func(t *testing.T) {
			root, file := planFixture(t)
			path := filepath.Join(root, component)
			mode := os.FileMode(0700)
			if path == file {
				mode = 0600
			}
			if err := os.Chmod(path, mode|0040); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadPlan(root, "synthetic"); err == nil {
				t.Fatal("accepted group-readable component")
			}
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(path, path+"-real"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Base(path)+"-real", path); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadPlan(root, "synthetic"); err == nil {
				t.Fatal("followed symlink inside repository")
			}
		})
	}
	root, file := planFixture(t)
	if err := os.Link(file, file+"-alias"); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPlan(root, "synthetic"); err == nil {
		t.Fatal("accepted hard-linked artifact")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(file, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPlan(root, "synthetic"); err == nil {
		t.Fatal("accepted FIFO")
	}
}

package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillLifecycle(t *testing.T) {
	home := t.TempDir()
	link := filepath.Join(home, ".agents", "skills", "diffmill")
	source := skillSource(filepath.Join(home, "release", "diffmill"))
	var out bytes.Buffer
	run := func(action string) string {
		t.Helper()
		out.Reset()
		if err := manageSkill(action, home, source, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if !strings.Contains(run("status"), "not installed") {
		t.Fatal(out.String())
	}
	if manageSkill("install", home, source, io.Discard) == nil {
		t.Fatal("installed without SKILL.md")
	}
	if _, err := os.Stat(filepath.Dir(link)); !os.IsNotExist(err) {
		t.Fatal("unexpected skills directory", err)
	}
	if err := os.MkdirAll(source, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(source, "SKILL.md")
	if err := os.WriteFile(file, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	run("install")
	run("install")
	if target, err := os.Readlink(link); err != nil || target != source || !strings.Contains(run("status"), source) {
		t.Fatal(target, err, out.String())
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	run("uninstall")
	run("uninstall")
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatal("link remains", err)
	}
}

func TestSkillProtectsExistingEntries(t *testing.T) {
	for _, kind := range []string{"directory", "file", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			link := filepath.Join(home, ".agents", "skills", "diffmill")
			if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
				t.Fatal(err)
			}
			var err error
			switch kind {
			case "directory":
				err = os.Mkdir(link, 0755)
			case "file":
				err = os.WriteFile(link, []byte("mine"), 0644)
			case "symlink":
				err = os.Symlink("my-checkout", link)
			}
			if err != nil {
				t.Fatal(err)
			}
			for action, want := range map[string]int{"status": 0, "install": 1, "uninstall": 1, "unknown": 2} {
				var out bytes.Buffer
				code := Run(context.Background(), []string{"skill", action}, home, "dev", &out, &out, Dependencies{})
				if code != want || (want != 2 && !strings.Contains(out.String(), "unmanaged")) {
					t.Fatalf("%s: %d %s", action, code, out.String())
				}
			}
			if _, err := os.Lstat(link); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSkillHomebrewUpgrade(t *testing.T) {
	prefix := t.TempDir()
	for _, version := range []string{"0.1.0", "0.2.0"} {
		exe := filepath.Join(prefix, "Cellar", "diffmill", version, "bin", "diffmill")
		if got := skillSource(exe); got != filepath.Join(prefix, "opt/diffmill/share/diffmill/skills/diffmill") {
			t.Fatal(got)
		}
	}
}

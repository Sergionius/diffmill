package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func runSkill(args []string, out, errOut io.Writer) int {
	const usage = "Usage: diffmill skill install|status|uninstall"
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, usage)
		return 0
	}
	if len(args) != 1 || (args[0] != "install" && args[0] != "status" && args[0] != "uninstall") {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		fmt.Fprintln(errOut, "skill: an absolute home directory is required")
		return 1
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err == nil {
		err = manageSkill(args[0], home, skillSource(exe), out)
	}
	if err != nil {
		fmt.Fprintln(errOut, "skill:", err)
		return 1
	}
	return 0
}

func skillSource(exe string) string {
	dir := filepath.Dir(exe)
	// Homebrew resolves bin/diffmill into Cellar/diffmill/<version>/bin.
	// Link through opt so replacing the keg also updates the skill.
	rack := filepath.Dir(filepath.Dir(dir))
	cellar := filepath.Dir(rack)
	if filepath.Base(dir) == "bin" && filepath.Base(rack) == "diffmill" && filepath.Base(cellar) == "Cellar" {
		dir = filepath.Join(filepath.Dir(cellar), "opt", "diffmill", "share", "diffmill")
	}
	return filepath.Join(dir, "skills", "diffmill")
}

func manageSkill(action, home, source string, out io.Writer) error {
	link := filepath.Join(home, ".agents", "skills", "diffmill")
	info, err := os.Lstat(link)
	if os.IsNotExist(err) {
		if action != "install" {
			fmt.Fprintf(out, "not installed: %s\n", link)
			return nil
		}
	} else if err != nil {
		return err
	} else {
		target := "not a symlink"
		if info.Mode()&os.ModeSymlink != 0 {
			target, err = os.Readlink(link)
			if err != nil {
				return err
			}
		}
		if target != source {
			if action == "status" {
				fmt.Fprintf(out, "unmanaged: %s (%s)\n", link, target)
				return nil
			}
			return fmt.Errorf("refusing to change unmanaged %s (%s)", link, target)
		}
		if action == "uninstall" {
			if err := os.Remove(link); err != nil {
				return err
			}
			fmt.Fprintln(out, "removed:", link)
			return nil
		}
	}

	file := filepath.Join(source, "SKILL.md")
	skill, err := os.Stat(file)
	if err != nil {
		return fmt.Errorf("use Homebrew or keep the release archive's skills directory beside diffmill: %w", err)
	}
	if !skill.Mode().IsRegular() {
		return fmt.Errorf("not a regular file: %s", file)
	}
	if info == nil {
		if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
			return err
		}
		if err := os.Symlink(source, link); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "installed: %s -> %s\n", link, source)
	return nil
}

package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// MaxTaskBytes bounds task input accepted from files and stdin.
const MaxTaskBytes = 1 << 20

// ReadTask reads a bounded UTF-8 task from stdin or a path (including absolute paths).
func ReadTask(workdir, source string, stdin io.Reader) (string, error) {
	var r io.Reader
	if source == "-" {
		if stdin == nil {
			return "", fmt.Errorf("stdin unavailable")
		}
		r = stdin
	} else {
		path := source
		if !filepath.IsAbs(path) {
			path = filepath.Join(workdir, path)
		}
		f, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("read task file: %w", err)
		}
		defer f.Close()
		r = f
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxTaskBytes+1))
	if err != nil {
		return "", fmt.Errorf("read task: %w", err)
	}
	if len(data) > MaxTaskBytes {
		return "", fmt.Errorf("task exceeds %d bytes", MaxTaskBytes)
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("task is not valid UTF-8")
	}
	if strings.TrimSpace(string(data)) == "" {
		return "", fmt.Errorf("task is empty")
	}
	return string(data), nil
}

func readTask(workdir, source string, stdin io.Reader) (string, error) {
	return ReadTask(workdir, source, stdin)
}

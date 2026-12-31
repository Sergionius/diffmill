package cli

import (
	"strings"
	"testing"
)

func TestReadTaskFileBoundaries(t *testing.T) {
	if _, err := readTask(t.TempDir(), "-", strings.NewReader(" \n")); err == nil {
		t.Fatal("empty task accepted")
	}
	if _, err := readTask(t.TempDir(), "-", strings.NewReader(strings.Repeat("x", MaxTaskBytes+1))); err == nil {
		t.Fatal("oversized task accepted")
	}
	if _, err := readTask(t.TempDir(), "-", strings.NewReader(string([]byte{0xff}))); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
	got, err := readTask(t.TempDir(), "-", strings.NewReader(" task\n"))
	if err != nil || got != " task\n" {
		t.Fatalf("got %q err %v", got, err)
	}
}

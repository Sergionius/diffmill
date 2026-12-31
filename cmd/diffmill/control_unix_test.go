//go:build unix

package main

import (
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestControlRejectsMalformedAndMismatchedRequests(t *testing.T) {
	workdir := t.TempDir()
	id := engine.RunID("run-test")
	called := make(chan struct{}, 1)
	closeControl, err := listenControl(workdir, id, func() { called <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	defer closeControl()
	path, _ := controlPath(workdir, id)
	for _, request := range []string{"STOP other\n", strings.Repeat("x", controlLimit+20)} {
		conn, err := net.DialTimeout("unix", path, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write([]byte(request))
		_ = conn.Close()
	}
	select {
	case <-called:
		t.Fatal("invalid request cancelled run")
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("socket missing: %v", err)
	}
}

func TestControlSocketCleanup(t *testing.T) {
	workdir := t.TempDir()
	id := engine.RunID("run-test")
	closeControl, err := listenControl(workdir, id, func() {})
	if err != nil {
		t.Fatal(err)
	}
	path, _ := controlPath(workdir, id)
	closeControl()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("socket remains: %v", err)
	}
}

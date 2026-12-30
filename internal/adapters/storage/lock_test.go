package storage

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceLockIsExclusiveAndReleased(t *testing.T) {
	root := t.TempDir()
	layout, err := NewLayout(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := layout.Prepare(); err != nil {
		t.Fatal(err)
	}
	first, err := AcquireWorkspaceLock(layout.WorkspaceLock)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	if locked, err := IsWorkspaceLocked(layout.WorkspaceLock); err != nil || !locked {
		t.Fatalf("locked=%v err=%v", locked, err)
	}
	if _, err := AcquireWorkspaceLock(layout.WorkspaceLock); err != ErrWorkspaceLocked {
		t.Fatalf("err=%v, want ErrWorkspaceLocked", err)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	second, err := AcquireWorkspaceLock(layout.WorkspaceLock)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Release(); err != nil {
		t.Fatal(err)
	}
	if locked, err := IsWorkspaceLocked(layout.WorkspaceLock); err != nil || locked {
		t.Fatalf("lock remained: %v %v", locked, err)
	}
}

func TestWorkspaceLockSurvivesIndependentProcessFailure(t *testing.T) {
	if os.Getenv("DIFFMILL_LOCK_HELPER") == "1" {
		lock, err := AcquireWorkspaceLock(os.Getenv("DIFFMILL_LOCK_PATH"))
		if os.Getenv("DIFFMILL_LOCK_TRY") == "1" {
			if err == ErrWorkspaceLocked {
				os.Exit(0)
			}
			_, _ = os.Stderr.WriteString("probe error: " + err.Error() + "\n")
			os.Exit(2)
		}
		if err != nil {
			os.Exit(2)
		}
		_, _ = os.Stdout.WriteString("ready\n")
		time.Sleep(10 * time.Second)
		_ = lock.Release()
		os.Exit(0)
	}
	root := t.TempDir()
	layout, err := NewLayout(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := layout.Prepare(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestWorkspaceLockSurvivesIndependentProcessFailure")
	cmd.Env = append(os.Environ(), "DIFFMILL_LOCK_HELPER=1", "DIFFMILL_LOCK_PATH="+layout.WorkspaceLock)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 6)
	if _, err := out.Read(buf); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(buf)) != "ready" {
		t.Fatalf("helper output %q", buf)
	}
	probe := exec.Command(os.Args[0], "-test.run=TestWorkspaceLockSurvivesIndependentProcessFailure")
	probe.Env = append(os.Environ(), "DIFFMILL_LOCK_HELPER=1", "DIFFMILL_LOCK_TRY=1", "DIFFMILL_LOCK_PATH="+layout.WorkspaceLock)
	if err := probe.Run(); err != nil {
		t.Fatalf("independent process acquired held lock: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	lock, err := AcquireWorkspaceLock(layout.WorkspaceLock)
	if err != nil {
		t.Fatalf("lock not released after crash: %v", err)
	}
	_ = lock.Release()
}

func TestWorkspaceLocksAreIndependentByPath(t *testing.T) {
	one := t.TempDir()
	two := t.TempDir()
	l1, _ := NewLayout(one)
	l2, _ := NewLayout(two)
	if err := l1.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := l2.Prepare(); err != nil {
		t.Fatal(err)
	}
	a, err := AcquireWorkspaceLock(l1.WorkspaceLock)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Release()
	b, err := AcquireWorkspaceLock(l2.WorkspaceLock)
	if err != nil {
		t.Fatal(err)
	}
	_ = b.Release()
}

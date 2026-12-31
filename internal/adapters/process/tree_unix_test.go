//go:build darwin || linux

package process

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestCleanupTracksDetachedChildrenAfterLeaderExit(t *testing.T) {
	tree := processTree{leader: os.Getpid(), leaderExited: true, known: map[int]processIdentity{os.Getpid(): {}}}
	if tree.hasTargets(true) {
		t.Fatal("an exited leader alone should not trigger a grace wait")
	}
	tree.known[os.Getppid()] = processIdentity{}
	if !tree.hasTargets(true) {
		t.Fatal("a live process outside the leader group still needs cleanup")
	}
}

func TestRunUsesSeparateProcessGroupAndStopsDetachedDescendant(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Result, 1)
	go func() {
		done <- runHelper(ctx, Request{
			Executable: os.Args[0],
			Args:       []string{"spawn-detached", pidFile},
		})
	}()

	var childPID int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(pidFile)
		if err == nil {
			childPID, err = strconv.Atoi(string(data))
			if err == nil {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if childPID == 0 {
		t.Fatal("detached child did not start")
	}
	time.Sleep(150 * time.Millisecond)
	cancel()
	select {
	case result := <-done:
		if result.TechnicalError != context.Canceled {
			t.Fatalf("result: %+v", result)
		}
	case <-time.After(12 * time.Second):
		t.Fatal("runner did not stop")
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(childPID, 0); err != nil {
			if err == syscall.ESRCH {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("detached child %d is still alive", childPID)
}

func TestRunEarlyLeaderDoesNotLeaveInheritedPipeOpen(t *testing.T) {
	started := time.Now()
	result := runHelper(context.Background(), Request{Executable: os.Args[0], Args: []string{"early-leader"}})
	if result.TechnicalError != nil || result.ExitCode != 0 {
		t.Fatalf("result: %+v", result)
	}
	if time.Since(started) > 10*time.Second {
		t.Fatal("runner waited for an orphaned pipe")
	}
}

func TestRunCancellationKillsProcessIgnoringSIGTERM(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Result, 1)
	go func() {
		done <- runHelper(ctx, Request{Executable: os.Args[0], Args: []string{"ignore-term"}})
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case result := <-done:
		if result.TechnicalError != context.Canceled {
			t.Fatalf("result: %+v", result)
		}
	case <-time.After(12 * time.Second):
		t.Fatal("SIGKILL escalation did not stop process")
	}
}

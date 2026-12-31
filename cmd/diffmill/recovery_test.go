package main

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/storage"
	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

// The helper deliberately remains alive after committing a stage start. The
// parent kills it, then reopens the same files from a new process.
func TestRecoveryProcessHelper(t *testing.T) {
	if os.Getenv("DIFFMILL_RECOVERY_HELPER") != "1" {
		return
	}
	layout, err := storage.NewLayout(os.Getenv("DIFFMILL_RECOVERY_ROOT"))
	if err != nil {
		os.Exit(2)
	}
	if err := layout.Prepare(); err != nil {
		os.Exit(2)
	}
	lock, err := storage.AcquireWorkspaceLock(layout.WorkspaceLock)
	if err != nil {
		os.Exit(2)
	}
	defer lock.Release()
	store, err := storage.OpenSQLite(context.Background(), layout)
	if err != nil {
		os.Exit(2)
	}
	defer store.Close()
	config, err := engine.NewRunConfig("crash recovery", "pi", "pi", "claude", domain.DefaultPolicy().Budget(), nil)
	if err != nil {
		os.Exit(2)
	}
	run, err := store.CreateRun(context.Background(), config, engine.Baseline{Head: "head"})
	if err != nil {
		os.Exit(2)
	}
	if err := store.BeginStage(context.Background(), run, engine.StageStart{
		RunID: run, AttemptID: "attempt-1", StageID: "implement", InvocationID: "invoke-1",
		Kind: engine.StageImplement, Attempt: 1,
	}); err != nil {
		os.Exit(2)
	}
	phase := os.Getenv("DIFFMILL_RECOVERY_PHASE")
	if phase == "files" || phase == "artifact" || phase == "confirmed" {
		if err := os.WriteFile(filepath.Join(layout.Root, "user.txt"), []byte("partial\n"), 0o600); err != nil {
			os.Exit(2)
		}
	}
	if phase == "artifact" || phase == "confirmed" {
		if err := store.SaveAttempt(context.Background(), run, 1, engine.AttemptArtifact{
			Snapshot: engine.Snapshot{ID: "tree"}, Baseline: engine.Baseline{Head: "head"}, Patch: []byte("patch"),
		}); err != nil {
			os.Exit(2)
		}
	}
	if phase == "confirmed" {
		if err := store.CompleteStage(context.Background(), run, "invoke-1", engine.StageResult{
			Status: engine.InvocationConfirmed, Outcome: engine.OutcomeConfirmed,
			Checkpoint: engine.Checkpoint{ContractVersion: engine.ContractVersion, Baseline: engine.Baseline{Head: "head"}, CurrentSnapshot: engine.Snapshot{ID: "tree"}, Attempt: 1, NextAction: engine.ActionCheck, Outcome: engine.OutcomeConfirmed},
		}); err != nil {
			os.Exit(2)
		}
	}
	_, _ = os.Stdout.WriteString(string(run) + "\n")
	for {
		select {}
	}
}

func TestRecoveryReopensRunAfterIndependentProcessCrash(t *testing.T) {
	for _, phase := range []string{"start", "files", "artifact", "confirmed"} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			cmd := exec.Command(os.Args[0], "-test.run=TestRecoveryProcessHelper")
			cmd.Env = append(os.Environ(), "DIFFMILL_RECOVERY_HELPER=1", "DIFFMILL_RECOVERY_ROOT="+root, "DIFFMILL_RECOVERY_PHASE="+phase)
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			line, err := bufio.NewReader(stdout).ReadString('\n')
			if err != nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				t.Fatal(err)
			}
			runID := engine.RunID(strings.TrimSpace(line))
			if !runID.Valid() {
				t.Fatalf("helper returned invalid run ID %q", line)
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil {
				t.Fatal("crashed helper unexpectedly exited cleanly")
			}

			layout, err := storage.NewLayout(root)
			if err != nil {
				t.Fatal(err)
			}
			store, err := storage.OpenSQLiteReadOnly(context.Background(), layout)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			history, err := store.History(context.Background(), runID)
			wantStatus := engine.InvocationStarted
			if phase == "confirmed" {
				wantStatus = engine.InvocationConfirmed
			}
			if err != nil || len(history) != 1 || history[0].Status != wantStatus {
				t.Fatalf("history=%+v err=%v", history, err)
			}
			if phase == "artifact" || phase == "confirmed" {
				if _, err := store.LoadAttempt(context.Background(), runID, 1); err != nil {
					t.Fatalf("artifact was not durable: %v", err)
				}
			}
			if phase == "files" || phase == "artifact" || phase == "confirmed" {
				if data, err := os.ReadFile(filepath.Join(root, "user.txt")); err != nil || string(data) != "partial\n" {
					t.Fatalf("partial user file=%q err=%v", data, err)
				}
			}
			runs, err := store.ListRuns(context.Background())
			wantState := "interrupted"
			if phase == "confirmed" {
				wantState = "confirmed"
			}
			if err != nil || len(runs) != 1 || runs[0].State != wantState || runs[0].Active {
				t.Fatalf("runs=%+v err=%v", runs, err)
			}
			lock, err := storage.AcquireWorkspaceLock(layout.WorkspaceLock)
			if err != nil {
				t.Fatalf("stale lock was not released: %v", err)
			}
			_ = lock.Release()
		})
	}
}

func TestProductionResumeRejectsSubstitutedChecksAndKeepsWorkspace(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	t.Chdir(dir)
	var out, errOut bytes.Buffer
	if code := runContext(context.Background(), []string{"run", "feature", "checks", "--check", "fake-check first", "--check", "fake-check second"}, &out, &errOut); code != 0 {
		t.Fatalf("initial run: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	var runID string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "run: ") {
			runID = strings.TrimSpace(strings.TrimPrefix(line, "run: "))
		}
	}
	headBefore := strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD")))
	callsBefore := string(mustProductionRead(t, log))
	out.Reset()
	if code := runContext(context.Background(), []string{"resume", runID, "--check", "fake-check second", "--check", "fake-check first"}, &out, &errOut); code != 1 || !strings.Contains(out.String(), "checks") {
		t.Fatalf("substituted checks were accepted: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if after := string(mustProductionRead(t, log)); after != callsBefore {
		t.Fatal("external provider or checker ran after a check mismatch")
	}
	if head := strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD"))); head != headBefore {
		t.Fatal("HEAD changed after rejected resume")
	}
}

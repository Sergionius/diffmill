package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Sergionius/diffmill/internal/engine"
)

// SavePlan writes the validated plan as a private, immutable run artifact.
func (s *SQLiteStore) SavePlan(ctx context.Context, runID engine.RunID, plan engine.PlanArtifact) error {
	if !validRunID(runID) || plan.Plan == "" || len(plan.Outputs) == 0 {
		return fmt.Errorf("invalid plan artifact")
	}
	if err := s.requireRun(ctx, runID); err != nil {
		return err
	}
	data, err := json.Marshal(plan)
	if err != nil {
		return fmt.Errorf("encode plan artifact: %w", err)
	}
	dir := filepath.Join(s.layout.Runs, string(runID))
	if err := ensureArtifactDirectory(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, "plan.json")
	// A crash between publishing the file and confirming the plan can leave
	// an orphan. Never replace a plan referenced by a checkpoint.
	if _, err := os.Lstat(path); err == nil {
		if _, err := s.LoadCheckpoint(ctx, runID); err != engine.ErrCheckpointNotFound {
			return fmt.Errorf("plan already confirmed")
		}
		if _, err := readPrivate(path); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	if err := writeImmutable(path, data); err != nil || !s.exportPlans {
		return err
	}
	return s.exportPlan(ctx, runID, plan)
}

func (s *SQLiteStore) VerifyPlan(ctx context.Context, id engine.RunID, plan engine.PlanArtifact) error {
	if !validRunID(id) {
		return fmt.Errorf("invalid run ID")
	}
	expected, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	actual, err := readPrivate(filepath.Join(s.layout.Runs, string(id), "plan.json"))
	if err != nil || !bytes.Equal(expected, actual) {
		return fmt.Errorf("invalid plan artifact")
	}
	return ctx.Err()
}

// SaveAttempt writes snapshot metadata and its complete patch as separate
// immutable files. The metadata is written only after the patch has been
// durably published, so a reader never treats a partial patch as a snapshot.
func (s *SQLiteStore) SaveAttempt(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt, artifact engine.AttemptArtifact) error {
	return s.SaveAttemptVersion(ctx, runID, attempt, 0, artifact)
}

func (s *SQLiteStore) SaveAttemptVersion(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt, version int, artifact engine.AttemptArtifact) error {
	if !validRunID(runID) || attempt < 1 || version < 0 || artifact.Snapshot.ID == "" || artifact.Baseline.Head == "" {
		return fmt.Errorf("invalid attempt artifact")
	}
	if err := s.requireRun(ctx, runID); err != nil {
		return err
	}
	artifact.Version = version
	if artifact.PatchSHA256 == "" {
		sum := sha256.Sum256(artifact.Patch)
		artifact.PatchSHA256 = hex.EncodeToString(sum[:])
	}
	dir := s.artifactAttemptDir(runID, attempt, version)
	if err := ensureArtifactDirectory(dir); err != nil {
		return err
	}
	if err := writeImmutable(filepath.Join(dir, "changes.patch"), artifact.Patch); err != nil {
		return err
	}
	meta := artifact
	meta.Patch = nil
	data, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("encode snapshot artifact: %w", err)
	}
	if err := writeImmutable(filepath.Join(dir, "snapshot.json"), data); err != nil {
		return err
	}
	prefix := fmt.Sprintf("attempt/%04d", int(attempt))
	if version > 0 {
		prefix += fmt.Sprintf("/versions/%04d", version)
	}
	if err := s.SaveArtifact(ctx, runID, attempt, engine.RunArtifact{Name: prefix + "/changes.patch", Content: artifact.Patch, Private: true}); err != nil {
		return err
	}
	return s.SaveArtifact(ctx, runID, attempt, engine.RunArtifact{Name: prefix + "/snapshot.json", Content: data, Private: true})
}

func (s *SQLiteStore) LoadAttempt(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt) (engine.AttemptArtifact, error) {
	return s.LoadAttemptVersion(ctx, runID, attempt, 0)
}

func (s *SQLiteStore) LoadAttemptVersion(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt, version int) (engine.AttemptArtifact, error) {
	if !validRunID(runID) || attempt < 1 || version < 0 {
		return engine.AttemptArtifact{}, fmt.Errorf("invalid attempt artifact")
	}
	if err := s.requireRun(ctx, runID); err != nil {
		return engine.AttemptArtifact{}, err
	}
	dir := s.artifactAttemptDir(runID, attempt, version)
	metaData, err := readPrivate(filepath.Join(dir, "snapshot.json"))
	if err != nil {
		return engine.AttemptArtifact{}, fmt.Errorf("read snapshot artifact: %w", err)
	}
	var artifact engine.AttemptArtifact
	if err := json.Unmarshal(metaData, &artifact); err != nil || artifact.Snapshot.ID == "" || artifact.Baseline.Head == "" || artifact.Version != version {
		return engine.AttemptArtifact{}, fmt.Errorf("invalid snapshot artifact")
	}
	patch, err := readPrivate(filepath.Join(dir, "changes.patch"))
	if err != nil {
		return engine.AttemptArtifact{}, fmt.Errorf("read patch artifact: %w", err)
	}
	prefix := fmt.Sprintf("attempt/%04d", int(attempt))
	if version > 0 {
		prefix += fmt.Sprintf("/versions/%04d", version)
	}
	if err := s.confirmArtifact(ctx, runID, attempt, prefix+"/changes.patch", patch); err != nil {
		return engine.AttemptArtifact{}, err
	}
	if err := s.confirmArtifact(ctx, runID, attempt, prefix+"/snapshot.json", metaData); err != nil {
		return engine.AttemptArtifact{}, err
	}
	sum := sha256.Sum256(patch)
	if artifact.PatchSHA256 != hex.EncodeToString(sum[:]) {
		return engine.AttemptArtifact{}, fmt.Errorf("patch checksum mismatch")
	}
	artifact.Patch = patch
	return artifact, nil
}

func (s *SQLiteStore) artifactAttemptDir(runID engine.RunID, attempt engine.LogicalAttempt, version int) string {
	dir := filepath.Join(s.layout.Runs, string(runID), "attempts", fmt.Sprintf("%04d", int(attempt)))
	if version > 0 {
		dir = filepath.Join(dir, "versions", fmt.Sprintf("%04d", version))
	}
	return dir
}

func (s *SQLiteStore) confirmArtifact(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt, name string, content []byte) error {
	var stored []byte
	if err := s.db.QueryRowContext(ctx, "SELECT content FROM artifacts WHERE run_id = ? AND attempt = ? AND name = ? AND private = 1", string(runID), int(attempt), name).Scan(&stored); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("unconfirmed artifact")
		}
		return fmt.Errorf("read artifact confirmation: %w", err)
	}
	if string(stored) != string(content) {
		return fmt.Errorf("artifact confirmation mismatch")
	}
	return nil
}

func (s *SQLiteStore) requireRun(ctx context.Context, runID engine.RunID) error {
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT 1 FROM runs WHERE run_id = ?", string(runID)).Scan(&exists); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return fmt.Errorf("verify run: %w", err)
	}
	return nil
}

func ensureArtifactDirectory(path string) error {
	return checkArtifactDirectory(path, true)
}

func checkArtifactDirectory(path string, create bool) error {
	if filepath.Base(path) != RunsDirName {
		parent := filepath.Dir(path)
		if parent == path {
			return fmt.Errorf("missing runs directory")
		}
		if err := checkArtifactDirectory(parent, create); err != nil {
			return err
		}
	}
	if create {
		if err := os.Mkdir(path, 0o700); err != nil && !os.IsExist(err) {
			return err
		}
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || !ownedByCurrentUser(info) {
		return fmt.Errorf("unsafe artifact directory")
	}
	return nil
}

func writeImmutable(path string, data []byte) error {
	if err := checkArtifactDirectory(filepath.Dir(path), false); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			return fmt.Errorf("unsafe artifact %s", path)
		}
		return fmt.Errorf("artifact already exists: %s", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".artifact-*")
	if err != nil {
		return fmt.Errorf("create temporary artifact: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("publish artifact: %w", err)
	}
	return nil
}

func readPrivate(path string) ([]byte, error) {
	if err := checkArtifactDirectory(filepath.Dir(path), false); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !ownedByCurrentUser(info) {
		return nil, fmt.Errorf("unsafe artifact permissions")
	}
	return os.ReadFile(path)
}

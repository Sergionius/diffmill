package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

const maxEvidenceProcessorRef = 512

// SaveEvidence stores only the canonical structured report. It is private
// runtime data and cannot replace a previously confirmed operation.
func (s *SQLiteStore) SaveEvidence(ctx context.Context, record engine.EvidenceRecord) error {
	if err := validateEvidenceRecord(record); err != nil {
		return err
	}
	payload, err := canonicalReport(record.Report)
	if err != nil {
		return err
	}
	if len(payload) > maxEvidenceBytes {
		return fmt.Errorf("evidence report exceeds storage limit")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin evidence save: %w", err)
	}
	defer rollback(tx)
	if err := insertEvidenceTx(ctx, tx, record, payload); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit evidence: %w", err)
	}
	return nil
}

func insertEvidenceTx(ctx context.Context, tx *sql.Tx, record engine.EvidenceRecord, payload []byte) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO evidence_records
		(run_id, attempt, phase, check_index, snapshot_id, contract_version, exit_code, source_tree, processor_ref, report_json, digest)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, string(record.RunID), int(record.Attempt), record.Phase,
		record.CheckIndex, record.SnapshotID, record.ContractVersion, record.ExitCode, record.SourceTree,
		record.Processor, string(payload), record.Digest)
	if err != nil {
		if isConstraint(err) {
			return fmt.Errorf("evidence operation already confirmed")
		}
		return fmt.Errorf("save evidence: %w", err)
	}
	return nil
}

func (s *SQLiteStore) LoadEvidence(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt, phase string, checkIndex int) (engine.EvidenceRecord, error) {
	if !validRunID(runID) || attempt < 1 || checkIndex < 0 || (phase != "baseline" && phase != "current") {
		return engine.EvidenceRecord{}, fmt.Errorf("invalid evidence key")
	}
	var record engine.EvidenceRecord
	var payload string
	var source, processor string
	var version, exit int
	err := s.db.QueryRowContext(ctx, `SELECT snapshot_id, contract_version, exit_code, source_tree, processor_ref, report_json, digest
		FROM evidence_records WHERE run_id=? AND attempt=? AND phase=? AND check_index=?`, string(runID), int(attempt), phase, checkIndex).
		Scan(&record.SnapshotID, &version, &exit, &source, &processor, &payload, &record.Digest)
	if err == sql.ErrNoRows {
		return engine.EvidenceRecord{}, ErrNotFound
	}
	if err != nil {
		return engine.EvidenceRecord{}, fmt.Errorf("load evidence: %w", err)
	}
	if err := json.Unmarshal([]byte(payload), &record.Report); err != nil {
		return engine.EvidenceRecord{}, fmt.Errorf("invalid stored evidence")
	}
	record.ContractVersion, record.RunID, record.Attempt, record.CheckIndex = version, runID, attempt, checkIndex
	record.Phase, record.ExitCode, record.SourceTree, record.Processor = phase, exit, source, processor
	if err := validateEvidenceRecord(record); err != nil {
		return engine.EvidenceRecord{}, fmt.Errorf("invalid stored evidence: %w", err)
	}
	return record, nil
}

func (s *SQLiteStore) ListEvidence(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt, phase string) ([]engine.EvidenceRecord, error) {
	if !validRunID(runID) || attempt < 1 || (phase != "baseline" && phase != "current") {
		return nil, fmt.Errorf("invalid evidence key")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT check_index FROM evidence_records WHERE run_id=? AND attempt=? AND phase=? ORDER BY check_index`, string(runID), int(attempt), phase)
	if err != nil {
		return nil, fmt.Errorf("list evidence: %w", err)
	}
	defer rows.Close()
	var records []engine.EvidenceRecord
	for rows.Next() {
		var index int
		if err := rows.Scan(&index); err != nil {
			return nil, err
		}
		record, err := s.LoadEvidence(ctx, runID, attempt, phase, index)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func validateEvidenceRecord(record engine.EvidenceRecord) error {
	if record.ContractVersion != engine.EvidenceContractVersion || !validRunID(record.RunID) || record.Attempt < 1 || record.CheckIndex < 0 ||
		(record.Phase != "baseline" && record.Phase != "current") || record.SnapshotID == "" || !validEvidenceSHA256(record.Digest) ||
		!validEvidenceSHA256(record.SourceTree) || len(record.Processor) > maxEvidenceProcessorRef {
		return fmt.Errorf("invalid evidence record")
	}
	if err := domain.ValidateEvidenceReport(record.Report, record.ExitCode); err != nil {
		return fmt.Errorf("invalid evidence report: %w", err)
	}
	digest, err := domain.EvidenceDigest(record.Report)
	if err != nil || digest != record.Digest {
		return fmt.Errorf("evidence digest mismatch")
	}
	return nil
}

func validEvidenceSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func canonicalReport(report domain.EvidenceReport) ([]byte, error) {
	// Marshal after digest validation; EvidenceDigest uses the same canonical
	// ordering and therefore makes this representation deterministic.
	if _, err := domain.EvidenceDigest(report); err != nil {
		return nil, err
	}
	items := append([]domain.EvidenceItem(nil), report.Items...)
	// Domain's digest is the integrity authority. JSON ordering is normalized by
	// sorting through a small map-free copy using the public digest contract.
	for i := range items {
		items[i].Issues = append([]domain.EvidenceIssue(nil), items[i].Issues...)
		sort.Slice(items[i].Issues, func(a, b int) bool {
			if items[i].Issues[a].ID != items[i].Issues[b].ID {
				return items[i].Issues[a].ID < items[i].Issues[b].ID
			}
			return items[i].Issues[a].Fingerprint < items[i].Issues[b].Fingerprint
		})
	}
	sort.Slice(items, func(a, b int) bool { return items[a].ID < items[b].ID })
	return json.Marshal(domain.EvidenceReport{Version: report.Version, Complete: report.Complete, Items: items})
}

func isConstraint(err error) bool {
	return err != nil && (containsText(err.Error(), "UNIQUE constraint") || containsText(err.Error(), "constraint failed"))
}

func containsText(value, needle string) bool {
	for i := 0; i+len(needle) <= len(value); i++ {
		if value[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

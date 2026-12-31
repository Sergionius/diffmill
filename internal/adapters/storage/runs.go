package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

func (s *SQLiteStore) CreateRun(ctx context.Context, config engine.RunConfig, baseline engine.Baseline) (engine.RunID, error) {
	if err := engine.ValidateRunConfig(config); err != nil {
		return "", err
	}
	if baseline.Head == "" {
		return "", fmt.Errorf("baseline HEAD is required")
	}
	id, err := NewRunID()
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(baseline)
	if err != nil {
		return "", fmt.Errorf("encode baseline: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin create run: %w", err)
	}
	defer rollback(tx)
	var plannerModel, developerModel, reviewerModel, plannerEffort, developerEffort, reviewerEffort, stepTimeout, projectPresent, projectSHA, projectChecks, cliChecks, configVersion, evidenceVersion, evidenceEnabled, sourceTree any
	if config.ConfigVersion != 0 {
		plannerModel, developerModel, reviewerModel = config.PlannerModel, config.DeveloperModel, config.ReviewerModel
		plannerEffort, developerEffort, reviewerEffort = nullableString(config.PlannerEffort), nullableString(config.DeveloperEffort), nullableString(config.ReviewerEffort)
		stepTimeout, projectPresent, projectSHA = int64(config.StepTimeout), boolInt(config.ProjectConfigPresent), config.ProjectConfigSHA256
		projectChecks, cliChecks, configVersion = config.ProjectChecks, config.CLIChecks, config.ConfigVersion
		if config.EvidenceEnabled {
			evidenceVersion, evidenceEnabled, sourceTree = config.EvidenceContractVersion, boolInt(true), config.ProcessorSourceTree
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO runs
		(run_id, task, planner, developer, reviewer, max_fixes, contract_version, checks_fingerprint, check_count,
		 planner_model, developer_model, reviewer_model, planner_effort, developer_effort, reviewer_effort, step_timeout, project_config_present, project_config_sha256,
		 project_checks, cli_checks, config_version, evidence_contract_version, evidence_enabled, processor_source_tree, baseline_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) `, string(id), config.Task, config.Planner, config.Developer,
		config.Reviewer, config.MaxFixes, config.ContractVersion, config.ChecksFingerprint, nullableInt(config.CheckCount),
		plannerModel, developerModel, reviewerModel, plannerEffort, developerEffort, reviewerEffort, stepTimeout, projectPresent, projectSHA, projectChecks, cliChecks, configVersion, evidenceVersion, evidenceEnabled, sourceTree, string(data))
	if err != nil {
		return "", fmt.Errorf("insert run: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit run: %w", err)
	}
	return id, nil
}

func (s *SQLiteStore) LoadRun(ctx context.Context, id engine.RunID) (engine.RunConfig, engine.Baseline, error) {
	if !validRunID(id) {
		return engine.RunConfig{}, engine.Baseline{}, fmt.Errorf("invalid run ID")
	}
	var config engine.RunConfig
	var baseline engine.Baseline
	var baselineJSON string
	countExpr := "COALESCE(check_count,-1)"
	m4Expr := "planner_model, developer_model, reviewer_model, planner_effort, developer_effort, reviewer_effort, step_timeout, project_config_present, project_config_sha256, project_checks, cli_checks, config_version, evidence_contract_version, evidence_enabled, processor_source_tree"
	if s.legacyCounts {
		countExpr = "-1"
	}
	if s.legacyM4 {
		m4Expr = "NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL"
	}
	if s.legacyV4 || s.legacyV5 {
		m4Expr = "planner_model, developer_model, reviewer_model, NULL, NULL, NULL, step_timeout, project_config_present, project_config_sha256, project_checks, cli_checks, config_version"
		if s.legacyV5 {
			m4Expr += ", evidence_contract_version, evidence_enabled, processor_source_tree"
		}
	}
	var plannerModel, developerModel, reviewerModel, plannerEffort, developerEffort, reviewerEffort, projectSHA, sourceTree sql.NullString
	var stepTimeout, projectPresent, projectChecks, cliChecks, configVersion, evidenceVersion, evidenceEnabled sql.NullInt64
	row := s.db.QueryRowContext(ctx, `SELECT task, planner, developer, reviewer, max_fixes, contract_version, checks_fingerprint, `+countExpr+`, `+m4Expr+`, baseline_json FROM runs WHERE run_id = ?`, string(id))
	scan := []any{&config.Task, &config.Planner, &config.Developer, &config.Reviewer, &config.MaxFixes, &config.ContractVersion, &config.ChecksFingerprint, &config.CheckCount, &plannerModel, &developerModel, &reviewerModel, &plannerEffort, &developerEffort, &reviewerEffort, &stepTimeout, &projectPresent, &projectSHA, &projectChecks, &cliChecks, &configVersion}
	if !s.legacyM4 && !s.legacyV4 {
		scan = append(scan, &evidenceVersion, &evidenceEnabled, &sourceTree)
	}
	scan = append(scan, &baselineJSON)
	if err := row.Scan(scan...); err != nil {
		if err == sql.ErrNoRows {
			return engine.RunConfig{}, engine.Baseline{}, ErrNotFound
		}
		return engine.RunConfig{}, engine.Baseline{}, fmt.Errorf("load run: %w", err)
	}
	if plannerEffort.Valid {
		config.PlannerEffort = plannerEffort.String
	}
	if developerEffort.Valid {
		config.DeveloperEffort = developerEffort.String
	}
	if reviewerEffort.Valid {
		config.ReviewerEffort = reviewerEffort.String
	}
	if plannerModel.Valid {
		config.PlannerModel = plannerModel.String
	}
	if developerModel.Valid {
		config.DeveloperModel = developerModel.String
	}
	if reviewerModel.Valid {
		config.ReviewerModel = reviewerModel.String
	}
	if stepTimeout.Valid {
		config.StepTimeout = time.Duration(stepTimeout.Int64)
	}
	if projectPresent.Valid {
		config.ProjectConfigPresent = projectPresent.Int64 != 0
	}
	if projectSHA.Valid {
		config.ProjectConfigSHA256 = projectSHA.String
	}
	if projectChecks.Valid {
		config.ProjectChecks = int(projectChecks.Int64)
	}
	if cliChecks.Valid {
		config.CLIChecks = int(cliChecks.Int64)
	}
	if configVersion.Valid {
		config.ConfigVersion = int(configVersion.Int64)
	}
	if evidenceVersion.Valid {
		config.EvidenceContractVersion = int(evidenceVersion.Int64)
	}
	if evidenceEnabled.Valid {
		config.EvidenceEnabled = evidenceEnabled.Int64 != 0
	}
	if sourceTree.Valid {
		config.ProcessorSourceTree = sourceTree.String
	}
	if err := json.Unmarshal([]byte(baselineJSON), &baseline); err != nil || baseline.Head == "" {
		return engine.RunConfig{}, engine.Baseline{}, fmt.Errorf("invalid stored baseline")
	}
	if !validRunID(id) {
		return engine.RunConfig{}, engine.Baseline{}, fmt.Errorf("invalid stored run")
	}
	if err := engine.ValidateRunConfig(config); err != nil {
		return engine.RunConfig{}, engine.Baseline{}, fmt.Errorf("invalid stored run: %w", err)
	}
	return config, baseline, nil
}

func (s *SQLiteStore) ListRuns(ctx context.Context) ([]engine.RunSummary, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.run_id, r.created_at,
		COALESCE((SELECT CASE WHEN s.status = 'started' THEN 'running' WHEN s.status='final' THEN (SELECT json_extract(checkpoint_json,'$.final_state') FROM checkpoints c WHERE c.run_id=s.run_id AND c.invocation_id=s.invocation_id) ELSE s.outcome END FROM stages s WHERE s.run_id = r.run_id ORDER BY s.event_order DESC LIMIT 1), 'created'),
		COALESCE((SELECT s.kind FROM stages s WHERE s.run_id = r.run_id ORDER BY s.event_order DESC LIMIT 1), ''),
		COALESCE((SELECT s.attempt FROM stages s WHERE s.run_id = r.run_id ORDER BY s.event_order DESC LIMIT 1), 0)
		FROM runs r ORDER BY r.created_at DESC, r.rowid DESC LIMIT 20`)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer rows.Close()
	var result []engine.RunSummary
	owner, lockErr := activeRun(s.layout.WorkspaceLock)
	if lockErr != nil {
		return nil, fmt.Errorf("inspect workspace activity: %w", lockErr)
	}
	for rows.Next() {
		var id, created, state, stage string
		var attempt int
		if err := rows.Scan(&id, &created, &state, &stage, &attempt); err != nil {
			return nil, err
		}
		active := owner == engine.RunID(id)
		if active {
			state = "running"
		}
		if state == "running" && !active {
			state = "interrupted"
		}
		result = append(result, engine.RunSummary{RunID: engine.RunID(id), State: state, CreatedAt: created, Stage: engine.StageKind(stage), Attempt: engine.LogicalAttempt(attempt), Active: active})
	}
	return result, rows.Err()
}

func (s *SQLiteStore) LoadRunDetails(ctx context.Context, id engine.RunID) (engine.RunDetails, error) {
	config, baseline, err := s.LoadRun(ctx, id)
	if err != nil {
		return engine.RunDetails{}, err
	}
	history, err := s.History(ctx, id)
	if err != nil {
		return engine.RunDetails{}, err
	}
	checkpoint, err := s.LoadCheckpoint(ctx, id)
	hasCheckpoint := err == nil
	if err != nil && err != engine.ErrCheckpointNotFound {
		return engine.RunDetails{}, err
	}
	owner, err := activeRun(s.layout.WorkspaceLock)
	if err != nil {
		return engine.RunDetails{}, err
	}
	active := owner == id
	checks := config.CheckCount
	publication := engine.Publication{}
	if checkpoint.FinalState == "accepted" {
		publication = s.publication(id)
		if !active && (publication.Status == "committing" || publication.Status == "pushing") {
			publication.Status = "publication_unknown"
		}
	}
	return engine.RunDetails{Publication: publication, RunID: id, Config: config, Baseline: baseline, History: history, Checkpoint: checkpoint, HasCheckpoint: hasCheckpoint, Active: active, Checks: checks}, nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullableInt(value int) any {
	if value < 0 {
		return nil
	}
	return value
}

func rollback(tx *sql.Tx) { _ = tx.Rollback() }

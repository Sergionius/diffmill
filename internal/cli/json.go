package cli

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

type JSONResponse struct {
	SchemaVersion int         `json:"schema_version"`
	OK            bool        `json:"ok"`
	ErrorCode     string      `json:"error_code,omitempty"`
	State         string      `json:"state,omitempty"`
	RunID         string      `json:"run_id,omitempty"`
	Reason        string      `json:"reason,omitempty"`
	NextAction    string      `json:"next_action,omitempty"`
	WorktreePath  string      `json:"worktree_path,omitempty"`
	ExitCode      int         `json:"exit_code"`
	Stages        []JSONStage `json:"stages,omitempty"`
	Data          any         `json:"data,omitempty"`
}
type JSONStage struct {
	Stage   string `json:"stage"`
	Attempt int    `json:"attempt,omitempty"`
	Status  string `json:"status,omitempty"`
	Outcome string `json:"outcome,omitempty"`
}

func encodeJSON(w io.Writer, response JSONResponse) {
	response.SchemaVersion = 1
	_ = json.NewEncoder(w).Encode(response)
}
func jsonError(w io.Writer, code string, exit int) {
	encodeJSON(w, JSONResponse{OK: false, ErrorCode: code, ExitCode: exit})
}
func jsonResult(w io.Writer, r engine.Result) int { return jsonResultWithPath(w, r, "") }
func jsonResultWithPath(w io.Writer, r engine.Result, worktreePath string) int {
	code := ResultExitCode(r)
	st := r.State
	if st == "" {
		st = domain.Failed
	}
	stages := make([]JSONStage, 0, len(r.History))
	for _, s := range r.History {
		stages = append(stages, JSONStage{Stage: s.Stage, Attempt: s.Attempt, Status: stageStatus(s), Outcome: stageOutcome(s)})
	}
	response := JSONResponse{OK: code == 0, RunID: safeID(r.RunID), State: string(st), Reason: safeJSONReason(r.Reason), WorktreePath: worktreePath, ExitCode: code, Stages: stages}
	if r.Publication.Status != "" {
		response.Data = map[string]any{"git": r.Publication}
	}
	if r.Publication.Failed() {
		response.ErrorCode = r.Publication.Status
		response.NextAction = "inspect_git"
	} else if code != 0 {
		response.ErrorCode = string(st)
		switch response.Reason {
		case "timeout", "inactivity timeout", "active tool timeout":
			response.ErrorCode = "provider_timeout"
		case "invalid review":
			response.ErrorCode = "invalid_review"
		}
	}
	encodeJSON(w, response)
	return code
}
func stageStatus(s engine.StageRecord) string {
	if s.Failed {
		return "failed"
	}
	return "completed"
}
func stageOutcome(s engine.StageRecord) string {
	if s.Review != nil {
		return string(s.Review.Verdict)
	}
	if s.Check != nil && s.Check.Comparison != nil {
		return string(s.Check.Comparison.Kind)
	}
	return ""
}
func safeID(id engine.RunID) string {
	if !id.Valid() {
		return ""
	}
	return string(id)
}
func safeJSONReason(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return ""
	}
	return safeReason(reason)
}
func isolationNextAction(err error, path string) string {
	if path != "" && errors.Is(err, ErrProjectConfigNotTrusted) {
		return "enter the worktree, review diffmill.yaml, run diffmill trust interactively, then retry without --isolated"
	}
	return ""
}

func jsonErrorCode(err error) string {
	if err == nil {
		return ""
	}
	s := safeReason(err.Error())
	switch {
	case errors.Is(err, ErrProjectConfigNotTrusted), strings.Contains(s, "not trusted"):
		return "trust_required"
	case strings.Contains(s, "invalid run ID"):
		return "invalid_run_id"
	case strings.Contains(s, "history"):
		return "history_unavailable"
	case strings.Contains(s, "task"):
		return "invalid_task"
	case strings.Contains(s, "checks"):
		return "invalid_checks"
	default:
		return "operation_failed"
	}
}

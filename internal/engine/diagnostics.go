package engine

import "errors"

// ProviderFailure can wrap a private adapter error without publishing its text.
type ProviderFailure string

func (f ProviderFailure) Error() string { return string(f) }

const (
	ProviderProtocol     ProviderFailure = "provider_protocol"
	ProviderExit         ProviderFailure = "provider_exit"
	ProviderTransport    ProviderFailure = "provider_transport"
	ProviderRetries      ProviderFailure = "provider_retries_exhausted"
	ProviderAssistant    ProviderFailure = "provider_assistant_error"
	ProviderOutputLimit  ProviderFailure = "provider_output_limit"
	ProviderMissingFinal ProviderFailure = "provider_missing_final"
	ProviderRateLimit    ProviderFailure = "provider_rate_limit"
)

// SafeErrorCategory is also applied when reading history: a database value is
// not permission to print arbitrary text in a public log or JSON response.
func SafeErrorCategory(code string) string {
	switch ProviderFailure(code) {
	case ProviderProtocol, ProviderExit, ProviderTransport, ProviderRetries,
		ProviderAssistant, ProviderOutputLimit, ProviderMissingFinal, ProviderRateLimit,
		"call_timeout", "inactivity_timeout", "active_tool_timeout", "canceled",
		"unknown_model", "authorization_failed", "model_mismatch", "workspace_changed",
		"invalid_plan", "invalid_review", "persistence_failed", "check_failed",
		"processor_failed", "snapshot_failed", "provider_failed", "stage_failed":
		return code
	}
	return ""
}

func failureCategory(err error, reason string) string {
	switch reason {
	case ErrUnknownModel.Error():
		return "unknown_model"
	case ErrAuthorization.Error():
		return "authorization_failed"
	case ErrModelMismatch.Error():
		return "model_mismatch"
	}
	var provider ProviderFailure
	if errors.As(err, &provider) {
		if code := SafeErrorCategory(string(provider)); code != "" {
			return code
		}
	}
	switch reason {
	case "workspace changed unexpectedly":
		return "workspace_changed"
	case "invalid plan outputs", "cannot inspect planned outputs", ErrOutputConflict.Error(), ErrLocalOutput.Error():
		return "invalid_plan"
	case "invalid review":
		return "invalid_review"
	case "check failed", "baseline check failed":
		return "check_failed"
	case "check processor failed", "baseline processor failed", "invalid check evidence", "invalid baseline evidence", "processor source unavailable", "processor source cleanup failed":
		return "processor_failed"
	case "snapshot failed", "diff failed", ErrBinaryChange.Error():
		return "snapshot_failed"
	case "planning failed", "implementation failed", "fix failed", "review failed", "partial continuation failed":
		return "provider_failed"
	default:
		return "stage_failed"
	}
}

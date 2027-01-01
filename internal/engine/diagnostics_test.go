package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestSafeStageDiagnostics(t *testing.T) {
	for err, want := range map[error]string{
		ErrCallTimeout: "call_timeout", ErrInactivityTimeout: "inactivity_timeout", ErrActiveToolTimeout: "active_tool_timeout",
		context.Canceled: "canceled", ErrUnknownModel: "unknown_model", ErrAuthorization: "authorization_failed", ErrModelMismatch: "model_mismatch",
		ProviderProtocol: "provider_protocol", ProviderRetries: "provider_retries_exhausted", ProviderOutputLimit: "provider_output_limit",
		ProviderExit: "provider_exit", ProviderMissingFinal: "provider_missing_final", ProviderTransport: "provider_transport",
		errors.New("PRIVATE"): "provider_failed", ProviderFailure("PRIVATE"): "provider_failed",
	} {
		r := terminalError(context.Background(), fmt.Errorf("PRIVATE: %w", err), "implementation failed")
		if r.ErrorCategory != want || SafeErrorCategory(r.ErrorCategory) != want || strings.Contains(r.Reason, "PRIVATE") {
			t.Errorf("%v: %+v, want %s", err, r, want)
		}
	}
	if SafeErrorCategory("provider_exit\nPRIVATE") != "" {
		t.Fatal("accepted untrusted stored category")
	}
}

package cli

import (
	"context"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestRecoveryAdvice(t *testing.T) {
	tests := []struct {
		name       string
		details    engine.RunDetails
		state      string
		nextAction string
	}{
		{
			name:       "active",
			details:    engine.RunDetails{RunID: "run-active", Active: true},
			state:      "active",
			nextAction: "wait_or_inspect",
		},
		{
			name:       "terminal",
			details:    engine.RunDetails{RunID: "run-terminal", HasCheckpoint: true, Checkpoint: engine.Checkpoint{FinalState: domain.Accepted, NextAction: engine.ActionNone}},
			state:      "terminal",
			nextAction: "none",
		},
		{
			name: "unfinished developer write",
			details: engine.RunDetails{
				RunID:   "run-partial",
				Config:  engine.RunConfig{ConfigVersion: engine.ConfigVersion},
				History: []engine.StageHistoryEntry{{Kind: engine.StageImplement, Status: engine.InvocationStarted}},
			},
			state:      "partial",
			nextAction: "resume_with_continue_partial",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			advice, err := recoveryAdvice(context.Background(), tt.details.RunID, fakeHistory{details: tt.details})
			if err != nil {
				t.Fatalf("recoveryAdvice() error = %v", err)
			}
			if advice.State != tt.state || advice.NextAction != tt.nextAction || advice.RequiresConfirmation != (tt.state == "partial") {
				t.Fatalf("recoveryAdvice() = %+v, want state=%q next_action=%q", advice, tt.state, tt.nextAction)
			}
		})
	}
}

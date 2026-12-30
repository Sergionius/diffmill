package domain

import (
	"errors"
	"testing"
)

func TestValidateRecoveryTransitions(t *testing.T) {
	tests := []struct {
		name  string
		input RecoveryInput
		want  RecoveryAction
		err   error
	}{
		{"plan", RecoveryInput{ContractVersion: 1, MaxFixes: 2, Checkpoint: RecoveryCheckpoint{Contract: 1, Next: RecoveryPlan}}, RecoveryPlan, nil},
		{"incompatible version", RecoveryInput{ContractVersion: 2, MaxFixes: 2, Checkpoint: RecoveryCheckpoint{Contract: 1, Next: RecoveryPlan}}, "", ErrRecoveryContract},
		{"duplicate checks", RecoveryInput{ContractVersion: 1, MaxFixes: 2, Checkpoint: RecoveryCheckpoint{Contract: 1, Next: RecoveryCheck, Confirmed: []ConfirmedCheck{{Index: 0}, {Index: 0}}}}, "", ErrRecoveryCheckpoint},
		{"broken order", RecoveryInput{ContractVersion: 1, MaxFixes: 2, Checkpoint: RecoveryCheckpoint{Contract: 1, Next: RecoveryCheck, Confirmed: []ConfirmedCheck{{Index: 1}}}}, "", ErrRecoveryCheckpoint},
		{"valid fix budget", RecoveryInput{ContractVersion: 1, MaxFixes: 2, Checkpoint: RecoveryCheckpoint{Contract: 1, Attempt: 2, FixesUsed: 1, Next: RecoveryFix}}, RecoveryFix, nil},
		{"budget reset", RecoveryInput{ContractVersion: 1, MaxFixes: 2, Checkpoint: RecoveryCheckpoint{Contract: 1, Attempt: 2, FixesUsed: 0, Next: RecoveryFix}}, "", ErrRecoveryCheckpoint},
		{"budget exhausted", RecoveryInput{ContractVersion: 1, MaxFixes: 2, Checkpoint: RecoveryCheckpoint{Contract: 1, Attempt: 3, FixesUsed: 2, Next: RecoveryFix}}, "", ErrRecoveryBudget},
		{"terminal", RecoveryInput{ContractVersion: 1, MaxFixes: 2, Checkpoint: RecoveryCheckpoint{Contract: 1, Terminal: true, Next: RecoveryNone}}, "", ErrRecoveryTerminal},
		{"partial write", RecoveryInput{ContractVersion: 1, MaxFixes: 2, Checkpoint: RecoveryCheckpoint{Contract: 1, Attempt: 1, Next: RecoveryCheck}, StartedStage: &StartedStage{Stage: "implement", Attempt: 1}}, RecoveryPartial, ErrRecoveryUnfinishedStage},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateRecovery(tc.input)
			if tc.err == nil {
				if err != nil || got.Action != tc.want {
					t.Fatalf("got action=%q err=%v, want %q", got.Action, err, tc.want)
				}
				return
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("err=%v, want %v", err, tc.err)
			}
			if tc.want != "" && got.Action != tc.want {
				t.Fatalf("action=%q, want %q", got.Action, tc.want)
			}
		})
	}
}

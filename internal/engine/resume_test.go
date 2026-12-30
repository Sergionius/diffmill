package engine

import (
	"context"
	"testing"
)

func TestResumeRejectsInvalidRunID(t *testing.T) {
	result := Resume(context.Background(), RunRequest{}, Dependencies{})
	if result.Reason != "invalid run ID" {
		t.Fatalf("result=%+v", result)
	}
}

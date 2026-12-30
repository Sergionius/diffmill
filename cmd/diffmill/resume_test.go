package main

import (
	"strings"
	"testing"
)

func TestHelpIncludesResumeCommand(t *testing.T) {
	if !strings.Contains(help, "diffmill resume <run-id>") {
		t.Fatal("help does not document resume")
	}
}

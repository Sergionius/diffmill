package config

import (
	"strings"
	"testing"
)

func validProject() string {
	return `version: 1
agents:
  planner:
    engine: pi
  developer:
    engine: pi
  reviewer:
    engine: claude
workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      - run: [go, vet, ./...]
      - run: [go, test, ./...]
      - agent: reviewer
    max_fixes: 0
    step_timeout: 1s
`
}

func TestValidateProjectAllowsChecksOnlyBetweenAgents(t *testing.T) {
	if _, err := DecodeProject([]byte(validProject())); err != nil {
		t.Fatal(err)
	}
	for _, replacement := range []string{
		"      - run: [before]\n      - agent: planner",
		"      - agent: reviewer\n      - run: [after]",
		"      - agent: planner\n      - agent: planner",
	} {
		data := strings.Replace(validProject(), "      - agent: planner\n", replacement+"\n", 1)
		if _, err := DecodeProject([]byte(data)); err == nil {
			t.Fatalf("accepted invalid step order: %q", replacement)
		}
	}
}

func TestDecodeReaderRejectsOversizeSnapshot(t *testing.T) {
	_, err := DecodeGlobalReader(strings.NewReader(strings.Repeat("x", int(MaxBytes)+1)))
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("expected size-limit error, got %v", err)
	}
}

func TestDecodeRejectsUnsupportedSchemaFields(t *testing.T) {
	data := []byte("version: 1\nagents:\n  planner:\n    engine: pi\n    api_key: secret\n")
	if _, err := DecodeGlobal(data); err == nil {
		t.Fatal("accepted credential field")
	}
}

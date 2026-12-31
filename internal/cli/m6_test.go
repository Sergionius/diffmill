package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Sergionius/diffmill/internal/engine"
	"os"
	"path/filepath"
	"testing"
)

type testHistory struct{}

func (testHistory) ListRuns(context.Context) ([]engine.RunSummary, error) {
	return []engine.RunSummary{{RunID: "abcdef0123456789", State: "active", CreatedAt: "now", Stage: engine.StagePlan, Attempt: 1}}, nil
}
func (testHistory) LoadRunDetails(context.Context, engine.RunID) (engine.RunDetails, error) {
	return engine.RunDetails{RunID: "abcdef0123456789"}, nil
}
func (testHistory) Events(context.Context, engine.RunID, *engine.LogicalAttempt) ([]engine.HistoryEvent, error) {
	return nil, nil
}
func TestJSONStatusAndTaskFile(t *testing.T) {
	var out bytes.Buffer
	if code := Run(context.Background(), []string{"status", "--json"}, t.TempDir(), "v", &out, &bytes.Buffer{}, engine.Dependencies{History: testHistory{}}); code != 0 {
		t.Fatal(code)
	}
	var response map[string]any
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["schema_version"] != float64(1) {
		t.Fatal(response)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "task.txt")
	if err := os.WriteFile(path, []byte("bounded task"), 0600); err != nil {
		t.Fatal(err)
	}
	var got string
	out.Reset()
	code := RunWithFactoryInput(context.Background(), []string{"run", "feature", "--task-file", path, "--json"}, dir, "v", &out, &bytes.Buffer{}, bytes.NewBuffer(nil), func(_ context.Context, _ string, o Options) (Dependencies, func() error, error) {
		got = o.Task
		return engine.Dependencies{}, nil, nil
	})
	if got != "bounded task" {
		t.Fatalf("task=%q", got)
	}
	if code != 1 && code != 3 {
		t.Fatalf("unexpected code %d: %s", code, out.String())
	}
}

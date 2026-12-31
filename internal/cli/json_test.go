package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Sergionius/diffmill/internal/engine"
	"strings"
	"testing"
)

func TestJSONSyntaxIsSingleSafeResponse(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"run", "feature", "--json", "--unknown", "SECRET"}, t.TempDir(), "test", &out, &errOut, engine.Dependencies{})
	if code != 2 || errOut.Len() != 0 || strings.Count(strings.TrimSpace(out.String()), "\n") != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	var v map[string]any
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v["schema_version"] != float64(1) || v["error_code"] != "invalid_arguments" || strings.Contains(out.String(), "SECRET") {
		t.Fatalf("unsafe response %s", out.String())
	}
}
func TestJSONResultDoesNotExposeRawReason(t *testing.T) {
	var out bytes.Buffer
	code := jsonResult(&out, engine.Result{State: "failed", Reason: "provider output SECRET task"})
	if code != 1 || strings.Contains(out.String(), "SECRET") || strings.Contains(out.String(), "task") {
		t.Fatalf("leak %s", out.String())
	}
}

package pi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestPiAdapterThinkingArgumentsThroughFakeRunner(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	script := filepath.Join(dir, "fake-pi")
	body := `#!/bin/sh
printf '%s\n' "$@" > "$PI_ARGS_FILE"
IFS= read -r request
id=$(printf '%s' "$request" | sed -n 's/.*"id":"\([^\"]*\)".*/\1/p')
printf '{"type":"response","id":"%s","command":"prompt","success":true}\n' "$id"
printf '%s\n' '{"type":"agent_start"}' '{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"{\"plan\":\"ok\",\"outputs\":[{\"path\":\"x\",\"kind\":\"tracked\"}]}"}]}}' '{"type":"agent_settled"}'
`
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_ARGS_FILE", argsFile)
	runner := process.NewRunner(process.TimeoutPolicy{CallTimeout: 5 * time.Second, GracePeriod: 10 * time.Millisecond})
	for _, effort := range []string{"", "off", "high"} {
		t.Run(effort, func(t *testing.T) {
			var value *string
			if effort != "" {
				value = &effort
			}
			if _, err := NewWithModelAndEffort(script, "provider/model", value, runner).Plan(context.Background(), engine.PlanRequest{Task: "task", Workdir: dir}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(argsFile)
			if err != nil {
				t.Fatal(err)
			}
			args := strings.Fields(string(data))
			count := 0
			for i := range args {
				if args[i] == "--thinking" {
					count++
					if effort == "" || i+1 >= len(args) || args[i+1] != effort {
						t.Fatalf("thinking args=%v", args)
					}
				}
			}
			want := 0
			if effort != "" {
				want = 1
			}
			if count != want || !containsPair(args, "--model", "provider/model") {
				t.Fatalf("args=%v, thinking count=%d want=%d", args, count, want)
			}
		})
	}
}

func containsPair(args []string, key, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == key && args[i+1] == value {
			return true
		}
	}
	return false
}

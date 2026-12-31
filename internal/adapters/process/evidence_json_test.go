package process

import (
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestDecodeEvidenceReportStrictContract(t *testing.T) {
	valid := `{"version":1,"complete":true,"items":[{"id":"a","status":"passed","issues":[]}]}`
	if _, err := decodeEvidenceReport(valid, 0); err != nil {
		t.Fatalf("valid report rejected: %v", err)
	}
	cases := []struct {
		name string
		raw  string
		exit int
	}{
		{"empty", ``, 0},
		{"wrong version", `{"version":2,"complete":true,"items":[{"id":"a","status":"passed","issues":[]}]}`, 0},
		{"incomplete", `{"version":1,"complete":false,"items":[{"id":"a","status":"passed","issues":[]}]}`, 0},
		{"unknown field", `{"version":1,"complete":true,"items":[],"extra":1}`, 0},
		{"duplicate key", `{"version":1,"version":1,"complete":true,"items":[{"id":"a","status":"passed","issues":[]}]}`, 0},
		{"case variant", `{"version":1,"complete":true,"Items":[{"id":"a","status":"passed","issues":[]}]}`, 0},
		{"multiple documents", `{"version":1,"complete":true,"items":[{"id":"a","status":"passed","issues":[]}]} {}`, 0},
		{"failed without issue", `{"version":1,"complete":true,"items":[{"id":"a","status":"failed","issues":[]}]}`, 1},
		{"nonzero without failure", `{"version":1,"complete":true,"items":[{"id":"a","status":"passed","issues":[]}]}`, 1},
		{"invalid utf8", string([]byte(`{"version":1,"complete":true,"items":[{"id":"`)) + string([]byte{0xff}) + `","status":"passed","issues":[]}]}`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeEvidenceReport(tc.raw, tc.exit); err == nil {
				t.Fatal("invalid report accepted")
			}
		})
	}
}

func TestMarshalEvidenceInput(t *testing.T) {
	data, err := marshalEvidenceInput(engineCheck(3, "out", "err"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"version":1,"exit_code":3,"stdout":"out","stderr":"err"}` {
		t.Fatalf("unexpected input: %s", data)
	}
}

func engineCheck(exit int, stdout, stderr string) engine.CheckResult {
	return engine.CheckResult{ExitCode: exit, Stdout: stdout, Stderr: stderr, OutputComplete: true}
}

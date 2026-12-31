package storage

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDiagnosticsRedactsAndTruncatesUTF8(t *testing.T) {
	value := SanitizeDiagnostics(`Authorization: Bearer abc123
password="secret-Ω" token: xyz`, "abc123")
	if contains := value; contains == "" || len(contains) > MaxDiagnosticMessage {
		t.Fatalf("unexpected diagnostic: %q", value)
	}
	for _, secret := range []string{"abc123", "secret-Ω", "xyz"} {
		if strings.Contains(value, secret) {
			t.Fatalf("secret leaked: %q", secret)
		}
	}
	truncated := LimitUTF8("😀😀😀😀", 15)
	if !utf8.ValidString(truncated) || !strings.HasSuffix(truncated, "[truncated]") {
		t.Fatalf("invalid truncation: %q", truncated)
	}
}

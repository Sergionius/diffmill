package storage

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Sergionius/diffmill/internal/engine"
)

const (
	MaxDiagnosticMessage = 4096
	MaxAttemptLogBytes   = 256 * 1024
)

// SanitizeDiagnostics removes common credential-bearing forms before data is
// persisted. It is intentionally conservative: callers must still minimize
// what they pass to this function.
var sensitivePair = regexp.MustCompile(`(?i)(password|passwd|token|secret|api[_-]?key|access[_-]?key)(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;}]+)`)

func SanitizeDiagnostics(input string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			input = strings.ReplaceAll(input, secret, "[REDACTED]")
		}
	}
	input = sensitivePair.ReplaceAllString(input, `${1}${2}[REDACTED]`)
	lines := strings.Split(input, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "authorization:") || strings.HasPrefix(lower, "proxy-authorization:") || strings.HasPrefix(lower, "cookie:") {
			lines[i] = trimmed[:strings.Index(trimmed, ":")+1] + " [REDACTED]"
			continue
		}
		if strings.Contains(lower, "bearer ") {
			idx := strings.Index(lower, "bearer ")
			lines[i] = trimmed[:idx] + "bearer [REDACTED]"
			continue
		}
		for _, key := range []string{"password", "passwd", "token", "secret", "api_key", "apikey", "access_key"} {
			if strings.Contains(lower, key+"=") || strings.Contains(lower, key+":") {
				sep := strings.IndexAny(trimmed[strings.Index(strings.ToLower(trimmed), key)+len(key):], "=:")
				if sep >= 0 {
					start := strings.Index(strings.ToLower(trimmed), key) + len(key) + sep
					lines[i] = trimmed[:start+1] + "[REDACTED]"
				}
			}
		}
	}
	return LimitUTF8(strings.Join(lines, "\n"), MaxDiagnosticMessage)
}

// LimitUTF8 truncates at a valid UTF-8 boundary and marks the result.
func (s *SQLiteStore) SaveCheckDiagnostics(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt, checkIndex int, raw string, secrets ...string) error {
	if !validRunID(runID) || attempt < 1 || checkIndex < 1 {
		return fmt.Errorf("invalid check diagnostics")
	}
	if err := s.requireRun(ctx, runID); err != nil {
		return err
	}
	value := SanitizeDiagnostics(raw, secrets...)
	_, err := s.db.ExecContext(ctx, `INSERT INTO private_diagnostics(run_id, attempt, check_index, diagnostics) VALUES (?, ?, ?, ?)`, string(runID), int(attempt), checkIndex, value)
	if err != nil {
		return fmt.Errorf("save check diagnostics: %w", err)
	}
	return nil
}

func (s *SQLiteStore) LoadCheckDiagnostics(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt, checkIndex int) (string, error) {
	if !validRunID(runID) || attempt < 1 || checkIndex < 1 {
		return "", fmt.Errorf("invalid check diagnostics")
	}
	var value string
	if err := s.db.QueryRowContext(ctx, `SELECT diagnostics FROM private_diagnostics WHERE run_id = ? AND attempt = ? AND check_index = ?`, string(runID), int(attempt), checkIndex).Scan(&value); err != nil {
		if err == sql.ErrNoRows {
			return "", ErrNotFound
		}
		return "", err
	}
	return value, nil
}

func LimitUTF8(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if !utf8.ValidString(value) {
		value = strings.ToValidUTF8(value, "�")
	}
	if len(value) <= limit {
		return value
	}
	mark := "… [truncated]"
	if limit <= len(mark) {
		return mark[:limit]
	}
	cut := limit - len(mark)
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut] + mark
}

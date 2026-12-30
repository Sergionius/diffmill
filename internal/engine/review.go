package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/Sergionius/diffmill/internal/domain"
)

// The structured verdict is exactly one JSON object with exactly the two
// prescribed field names "verdict" and "findings". Any other spelling,
// including a different letter case, is an unknown field.
const (
	verdictField  = "verdict"
	findingsField = "findings"
)

func parseReview(raw string) (domain.Review, error) {
	data := []byte(raw)
	if len(bytes.TrimSpace(data)) == 0 {
		return domain.Review{}, fmt.Errorf("invalid review: empty response")
	}
	// encoding/json silently replaces invalid UTF-8 bytes with U+FFFD: a
	// response containing them is rejected instead of being quietly
	// rewritten behind the reviewer's back.
	if !utf8.Valid(data) {
		return domain.Review{}, fmt.Errorf("invalid review: response is not valid UTF-8")
	}
	// Duplicate keys and field names that differ only in letter case are
	// invisible to the struct decoder (it keeps the last duplicate and
	// matches names case-insensitively), so the top-level object is
	// inspected token by token before it is decoded.
	if err := validateObjectFields(data, verdictField, findingsField); err != nil {
		return domain.Review{}, fmt.Errorf("invalid review: %w", err)
	}
	var wire struct {
		Verdict  *string   `json:"verdict"`
		Findings *[]string `json:"findings"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return domain.Review{}, fmt.Errorf("invalid review: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return domain.Review{}, fmt.Errorf("invalid review: multiple JSON values")
		}
		return domain.Review{}, fmt.Errorf("invalid review: trailing data")
	}
	if wire.Verdict == nil || wire.Findings == nil {
		return domain.Review{}, fmt.Errorf("invalid review: required fields missing or null")
	}
	r := domain.Review{Verdict: domain.Verdict(*wire.Verdict), Findings: *wire.Findings}
	if err := r.Validate(); err != nil {
		return domain.Review{}, err
	}
	return r, nil
}

// validateObjectFields walks the top-level object with the token decoder.
// Keys are compared on their unescaped JSON text, so "\u0076erdict" is the
// same key as "verdict": an escaped spelling of a prescribed name passes,
// while any repeated key is rejected even when both occurrences carry the
// same value. Conflicting duplicate verdicts therefore cannot survive in
// any order — the decision is made from the collected key counts before
// any field value is decoded.
func validateObjectFields(data []byte, first, second string) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	tok, err := decoder.Token()
	if err != nil {
		return err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return fmt.Errorf("expected a single JSON object")
	}
	seen := make(map[string]int)
	for decoder.More() {
		tok, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := tok.(string)
		if !ok {
			return fmt.Errorf("expected a field name")
		}
		if key != first && key != second {
			return fmt.Errorf("unknown field %q", key)
		}
		seen[key]++
		if err := skipJSONValue(decoder); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != nil { // closing '}'
		return err
	}
	for _, field := range []string{first, second} {
		if seen[field] > 1 {
			return fmt.Errorf("duplicate field %q", field)
		}
	}
	return nil
}

// skipJSONValue consumes exactly one JSON value, including composite
// objects and arrays with all of their nested tokens.
func skipJSONValue(decoder *json.Decoder) error {
	tok, err := decoder.Token()
	if err != nil {
		return err
	}
	if _, ok := tok.(json.Delim); ok {
		depth := 1
		for depth > 0 {
			tok, err := decoder.Token()
			if err != nil {
				return err
			}
			if delim, isDelim := tok.(json.Delim); isDelim {
				switch delim {
				case '{', '[':
					depth++
				case '}', ']':
					depth--
				}
			}
		}
	}
	return nil
}

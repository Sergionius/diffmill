package domain

import "fmt"

// EffortValues is the complete Pi thinking-effort vocabulary.
var EffortValues = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

func ValidEffort(value string) bool {
	for _, allowed := range EffortValues {
		if value == allowed {
			return true
		}
	}
	return false
}

func ValidateEffort(value string) error {
	if !ValidEffort(value) {
		return fmt.Errorf("unsupported effort %q", value)
	}
	return nil
}

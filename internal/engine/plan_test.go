package engine

import "testing"

func TestDecodePlanRejectsAmbiguousFields(t *testing.T) {
	for _, raw := range []string{
		`{"plan":"p","plan":"q","outputs":[{"path":"a","kind":"tracked"}]}`,
		`{"Plan":"p","outputs":[{"path":"a","kind":"tracked"}]}`,
		`{"plan":"p","outputs":[{"path":"a","kind":"tracked","kind":"local"}]}`,
		`{"plan":"p","outputs":[{"path":"a","kind":"tracked","\u006bind":"local"}]}`,
		`{"plan":"p","outputs":[{"Path":"a","kind":"local"}]}`,
		`{"plan":"p","outputs":[]}`,
	} {
		if _, err := DecodePlanResult(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestRequiredOutputsPresent(t *testing.T) {
	outputs := []PlannedOutput{{Path: "notes", Kind: LocalMaterial}, {Path: "a", Kind: TrackedResult}, {Path: "b", Kind: TrackedResult}}
	if requiredOutputsPresent(outputs[:1], []string{"notes"}) || requiredOutputsPresent(outputs, []string{"a", "other"}) || !requiredOutputsPresent(outputs, []string{"a", "b"}) {
		t.Fatal("local or unrelated paths cannot satisfy required changes")
	}
}

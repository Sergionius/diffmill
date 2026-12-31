package main

import "testing"

func TestSavedEffortConversionPreservesAbsence(t *testing.T) {
	if optionalEffort("") != nil {
		t.Fatal("empty saved effort became explicit")
	}
	value := optionalEffort("off")
	if value == nil || *value != "off" {
		t.Fatalf("value = %v", value)
	}
	if effortString(value) != "off" || effortString(nil) != "" {
		t.Fatal("effort conversion did not round trip")
	}
}

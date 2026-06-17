package validate

import (
	"encoding/json"
	"testing"
)

func TestIsUUID(t *testing.T) {
	valid := []string{
		"123e4567-e89b-12d3-a456-426614174000",
		"00000000-0000-0000-0000-000000000000",
		"ABCDEF12-3456-7890-ABCD-EF1234567890",
	}
	for _, s := range valid {
		if !IsUUID(s) {
			t.Errorf("IsUUID(%q) = false, want true", s)
		}
	}
	invalid := []string{
		"",
		"not-a-uuid",
		"123e4567e89b12d3a456426614174000",       // no dashes
		"123e4567-e89b-12d3-a456-42661417400",    // too short
		"123e4567-e89b-12d3-a456-4266141740000",  // too long
		"123e4567-e89b-12d3-a456-42661417400g",   // bad hex
		"{123e4567-e89b-12d3-a456-426614174000}", // braces
	}
	for _, s := range invalid {
		if IsUUID(s) {
			t.Errorf("IsUUID(%q) = true, want false", s)
		}
	}
}

func TestMatchPattern(t *testing.T) {
	if !MatchPattern(`^[A-Z]+-[0-9]+$`, "PROJ-123") {
		t.Error("PROJ-123 should match issue-key pattern")
	}
	if MatchPattern(`^[A-Z]+-[0-9]+$`, "proj-123") {
		t.Error("proj-123 should not match")
	}
	// Cached path: second call with the same pattern.
	if !MatchPattern(`^[A-Z]+-[0-9]+$`, "ABC-9") {
		t.Error("ABC-9 should match on cached pattern")
	}
}

func TestNumberAsFloat(t *testing.T) {
	cases := map[json.Number]float64{
		"":       0,
		"42":     42,
		"3.14":   3.14,
		"-7":     -7,
		"notnum": 0,
	}
	for in, want := range cases {
		if got := NumberAsFloat(in); got != want {
			t.Errorf("NumberAsFloat(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestHasJSONKey(t *testing.T) {
	probe := map[string]json.RawMessage{"type": json.RawMessage(`"x"`), "id": nil}
	if !HasJSONKey(probe, "type") {
		t.Error("probe should have key type")
	}
	if !HasJSONKey(probe, "id") {
		t.Error("probe should have key id (even with nil value)")
	}
	if HasJSONKey(probe, "missing") {
		t.Error("probe should not have key missing")
	}
}

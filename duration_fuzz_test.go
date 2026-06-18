package jira

import "testing"

// FuzzDurationRoundTrip asserts that a minute-granular duration survives
// Format→Parse exactly, for any realistic hours-per-day / days-per-week.
// (FormatDuration drops sub-minute remainder, so the input is floored to a
// whole minute first.)
func FuzzDurationRoundTrip(f *testing.F) {
	f.Add(int64(0), uint8(8), uint8(5))
	f.Add(int64(3600), uint8(8), uint8(5))
	f.Add(int64(1_234_560), uint8(8), uint8(5))
	f.Add(int64(90), uint8(24), uint8(7))
	f.Fuzz(func(t *testing.T, secsRaw int64, hRaw, dRaw uint8) {
		h := float64(hRaw%24 + 1) // 1..24 hours/day
		d := float64(dRaw%7 + 1)  // 1..7 days/week
		secs := secsRaw % 1_000_000_000
		if secs < 0 {
			secs = -secs
		}
		secs -= secs % 60 // FormatDuration drops the sub-minute remainder
		s := FormatDuration(secs, h, d)
		got, err := ParseDuration(s, h, d)
		if err != nil {
			t.Fatalf("ParseDuration(%q, %v, %v): %v", s, h, d, err)
		}
		if got != secs {
			t.Errorf("round-trip: secs=%d h=%v d=%v fmt=%q got=%d", secs, h, d, s, got)
		}
	})
}

// FuzzParseDurationNoPanic asserts ParseDuration rejects arbitrary input with
// an error rather than panicking.
func FuzzParseDurationNoPanic(f *testing.F) {
	for _, s := range []string{"2w 3d 4h 5m", "90", "1.5h", "", ".", "1.2.3", "wdhm", "  ", "999999999999w"} {
		f.Add(s, uint8(8), uint8(5))
	}
	f.Fuzz(func(t *testing.T, s string, hRaw, dRaw uint8) {
		h := float64(hRaw%24 + 1)
		d := float64(dRaw%7 + 1)
		_, _ = ParseDuration(s, h, d) // must not panic
	})
}

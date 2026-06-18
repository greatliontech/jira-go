package core

import (
	"encoding/json"
	"testing"
	"time"
)

// FuzzDateTimeRoundTrip asserts that any millisecond-precision instant with a
// realistic fixed offset survives Marshal→Unmarshal: same instant, same
// offset. (Jira's wire layout carries milliseconds and an HHMM offset.)
func FuzzDateTimeRoundTrip(f *testing.F) {
	f.Add(int64(0), int16(0))
	f.Add(int64(1_700_000_000_000), int16(330)) // +05:30
	f.Add(int64(-6_200_000_000), int16(-480))   // pre-epoch, -08:00
	f.Fuzz(func(t *testing.T, unixMilli int64, offsetMin int16) {
		off := int(offsetMin) % (14*60 + 1) // ±14h; the HHMM offset can't go wider
		in := DateTime{Time: time.UnixMilli(unixMilli).In(time.FixedZone("x", off*60))}
		if y := in.Year(); y < 1 || y > 9999 {
			t.Skip() // the 4-digit-year layout can't represent these
		}
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var out DateTime
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("unmarshal %s: %v", b, err)
		}
		if !in.Time.Equal(out.Time) {
			t.Errorf("instant changed: in=%v out=%v (json=%s)", in.Time, out.Time, b)
		}
		_, inOff := in.Zone()
		_, outOff := out.Zone()
		if inOff != outOff {
			t.Errorf("offset changed: in=%d out=%d (json=%s)", inOff, outOff, b)
		}
	})
}

// FuzzDateTimeUnmarshalNoPanic asserts the codecs reject arbitrary input with
// an error rather than panicking.
func FuzzDateTimeUnmarshalNoPanic(f *testing.F) {
	for _, s := range []string{
		`"2023-10-15T10:30:00.000+0000"`, `"2023-10-15T10:30:00Z"`, `null`, `""`,
		`"garbage"`, `"2023-13-99T99:99:99"`, `"2023-10-15"`, `42`, `[]`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var dt DateTime
		_ = dt.UnmarshalJSON(data) // must not panic; an error is fine
		var d Date
		_ = d.UnmarshalJSON(data)
	})
}

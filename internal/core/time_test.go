package core

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDateTimeUnmarshalJiraFormat(t *testing.T) {
	// Jira's wire format: numeric offset with no colon (not RFC 3339).
	cases := []string{
		`"2023-10-15T10:30:00.000+0000"`,
		`"2023-10-15T10:30:00.000-0500"`,
		`"2023-10-15T10:30:00-0500"`,
		`"2023-10-15T10:30:00.000+00:00"`, // RFC 3339, accepted defensively
		`"2023-10-15T10:30:00Z"`,
	}
	for _, in := range cases {
		var d DateTime
		if err := json.Unmarshal([]byte(in), &d); err != nil {
			t.Errorf("Unmarshal(%s): %v", in, err)
			continue
		}
		if d.Year() != 2023 || d.Month() != time.October || d.Day() != 15 {
			t.Errorf("Unmarshal(%s) → %v", in, d.Time)
		}
	}
}

func TestDateTimeRoundTrip(t *testing.T) {
	in := DateTime{Time: time.Date(2023, 10, 15, 10, 30, 0, 0, time.FixedZone("", -5*3600))}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `"2023-10-15T10:30:00.000-0500"` {
		t.Fatalf("Marshal = %s", b)
	}
	var out DateTime
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if !out.Time.Equal(in.Time) {
		t.Errorf("round-trip: in=%v out=%v", in.Time, out.Time)
	}
}

func TestDateTimeZeroAndNull(t *testing.T) {
	b, err := json.Marshal(DateTime{})
	if err != nil || string(b) != "null" {
		t.Fatalf("zero Marshal = %s, %v; want null", b, err)
	}
	var d DateTime
	if err := json.Unmarshal([]byte("null"), &d); err != nil || !d.Time.IsZero() {
		t.Fatalf("null Unmarshal → %v, %v", d.Time, err)
	}
}

func TestDateRoundTrip(t *testing.T) {
	var d Date
	if err := json.Unmarshal([]byte(`"2023-10-15"`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Year() != 2023 || d.Month() != time.October || d.Day() != 15 {
		t.Errorf("Date → %v", d.Time)
	}
	b, err := json.Marshal(d)
	if err != nil || string(b) != `"2023-10-15"` {
		t.Fatalf("Date Marshal = %s, %v", b, err)
	}
}

func TestDateTimeInvalid(t *testing.T) {
	var d DateTime
	if err := json.Unmarshal([]byte(`"not-a-date"`), &d); err == nil {
		t.Error("expected error for invalid timestamp")
	}
}

package jira

import (
	"encoding/json"
	"testing"
	"time"
)

func TestNewDateTime(t *testing.T) {
	tm := time.Date(2023, time.October, 15, 10, 30, 0, 0, time.UTC)
	b, err := json.Marshal(NewDateTime(tm))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `"2023-10-15T10:30:00.000+0000"` {
		t.Errorf("got %s", b)
	}
}

func TestNewDate(t *testing.T) {
	d := NewDate(time.Date(2023, time.December, 1, 14, 30, 0, 0, time.UTC))
	if b, _ := json.Marshal(d); string(b) != `"2023-12-01"` {
		t.Errorf("got %s", b)
	}
	if d.Hour() != 0 || d.Minute() != 0 {
		t.Errorf("time-of-day not dropped: %v", d.Time)
	}
}

func TestParseDuration(t *testing.T) {
	cases := []struct {
		in   string
		h, d float64
		want int64
	}{
		{"2w 3d 4h 5m", 8, 5, 389100},
		{"1h", 8, 5, 3600},
		{"30m", 8, 5, 1800},
		{"120", 8, 5, 7200},    // bare number → minutes
		{"2w3d", 8, 5, 374400}, // no whitespace
		{"1d", 7.5, 5, 27000},  // custom hours-per-day
		{"1.5h", 8, 5, 5400},   // fractional
		{"0.1h", 8, 5, 360},    // float-rounding guard
		{"  2h  ", 8, 5, 7200}, // surrounding space
	}
	for _, c := range cases {
		got, err := ParseDuration(c.in, c.h, c.d)
		if err != nil || got != c.want {
			t.Errorf("ParseDuration(%q,%v,%v) = %d, %v; want %d", c.in, c.h, c.d, got, err, c.want)
		}
	}
	if _, err := ParseDuration("abc", 8, 5); err == nil {
		t.Error("invalid input should error")
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		secs int64
		h, d float64
		want string
	}{
		{389100, 8, 5, "2w 3d 4h 5m"},
		{3600, 8, 5, "1h"},
		{1800, 8, 5, "30m"},
		{0, 8, 5, "0m"},
		{-5, 8, 5, "0m"},
		{27000, 7.5, 5, "1d"},
	}
	for _, c := range cases {
		if got := FormatDuration(c.secs, c.h, c.d); got != c.want {
			t.Errorf("FormatDuration(%d,%v,%v) = %q; want %q", c.secs, c.h, c.d, got, c.want)
		}
	}
}

func TestDurationRoundTrip(t *testing.T) {
	for _, n := range []int64{60, 3600, 28800, 144000, 389100, 234540} {
		s := FormatDuration(n, DefaultHoursPerDay, DefaultDaysPerWeek)
		got, err := ParseDuration(s, DefaultHoursPerDay, DefaultDaysPerWeek)
		if err != nil || got != n {
			t.Errorf("round-trip %d → %q → %d (%v)", n, s, got, err)
		}
	}
}

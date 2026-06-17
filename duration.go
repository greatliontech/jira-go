package jira

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Jira's default time-tracking settings. An instance's admin can change both
// (Settings → Issues → Time tracking), so fetch the real values rather than
// assume these — but they are the defaults.
const (
	DefaultHoursPerDay = 8
	DefaultDaysPerWeek = 5
)

// ParseDuration parses a Jira time-tracking duration ("2w 3d 4h 5m") into
// seconds. Because a "day" and "week" depend on the instance's time-tracking
// settings, hoursPerDay and daysPerWeek must be supplied (see
// [DefaultHoursPerDay] / [DefaultDaysPerWeek]). Units are w, d, h, m; a number
// with no unit is read as minutes, matching Jira. Whitespace between tokens is
// optional.
func ParseDuration(s string, hoursPerDay, daysPerWeek float64) (int64, error) {
	secPerDay := hoursPerDay * 3600
	secPerWeek := daysPerWeek * secPerDay

	var total float64
	i := 0
	for i < len(s) {
		for i < len(s) && s[i] == ' ' {
			i++
		}
		if i >= len(s) {
			break
		}
		start := i
		for i < len(s) && (s[i] == '.' || (s[i] >= '0' && s[i] <= '9')) {
			i++
		}
		if i == start {
			return 0, fmt.Errorf("jira: invalid duration %q", s)
		}
		num, err := strconv.ParseFloat(s[start:i], 64)
		if err != nil {
			return 0, fmt.Errorf("jira: invalid duration %q: %w", s, err)
		}
		unit := byte('m') // a bare number is minutes
		if i < len(s) {
			switch s[i] {
			case 'w', 'd', 'h', 'm':
				unit = s[i]
				i++
			}
		}
		switch unit {
		case 'w':
			total += num * secPerWeek
		case 'd':
			total += num * secPerDay
		case 'h':
			total += num * 3600
		case 'm':
			total += num * 60
		}
	}
	return int64(math.Round(total)), nil // round away float error (e.g. 0.1h)
}

// FormatDuration renders seconds as a Jira time-tracking duration string
// ("2w 3d 4h 5m") using the given settings. Zero or negative renders as "0m";
// any sub-minute remainder is dropped.
func FormatDuration(seconds int64, hoursPerDay, daysPerWeek float64) string {
	if seconds <= 0 {
		return "0m"
	}
	secPerDay := hoursPerDay * 3600
	secPerWeek := daysPerWeek * secPerDay
	s := float64(seconds)

	var parts []string
	emit := func(unitSecs float64, suffix string) {
		if unitSecs <= 0 {
			return
		}
		if n := math.Floor(s / unitSecs); n >= 1 {
			parts = append(parts, strconv.FormatInt(int64(n), 10)+suffix)
			s -= n * unitSecs
		}
	}
	emit(secPerWeek, "w")
	emit(secPerDay, "d")
	emit(3600, "h")
	emit(60, "m")
	if len(parts) == 0 {
		return "0m"
	}
	return strings.Join(parts, " ")
}

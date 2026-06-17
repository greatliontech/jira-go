package jira

import "time"

// NewDateTime returns a [DateTime] wrapping t — a convenience over the
// DateTime{Time: t} literal.
func NewDateTime(t time.Time) DateTime { return DateTime{Time: t} }

// NewDate returns a [Date] for the calendar day of t (in t's location); the
// time-of-day is dropped, matching the date-only wire form.
func NewDate(t time.Time) Date {
	y, m, d := t.Date()
	return Date{Time: time.Date(y, m, d, 0, 0, 0, 0, t.Location())}
}

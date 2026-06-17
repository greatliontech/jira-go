package core

import (
	"strings"
	"time"
)

// Jira Cloud emits timestamps with a numeric timezone offset that has no
// colon ("2023-10-15T10:30:00.000+0000"), which is NOT RFC 3339, so
// time.Time's default JSON codec cannot parse them. DateTime and Date
// wrap time.Time with codecs that handle Jira's wire format (and accept
// RFC 3339 too, defensively).

// dateTimeLayout is Jira's canonical timestamp form, emitted on marshal.
const dateTimeLayout = "2006-01-02T15:04:05.000-0700"

// dateTimeParseLayouts are tried in order on unmarshal. Jira's own form
// first, then RFC 3339 variants in case an endpoint or proxy normalises.
var dateTimeParseLayouts = []string{
	dateTimeLayout,
	"2006-01-02T15:04:05-0700",
	"2006-01-02T15:04:05.999999999-0700",
	time.RFC3339Nano,
	time.RFC3339,
}

// DateTime is a Jira timestamp. The embedded time.Time exposes the usual
// accessors; the JSON codec round-trips Jira's wire format.
type DateTime struct {
	time.Time
}

// MarshalJSON emits Jira's timestamp format, or null for the zero value.
func (d DateTime) MarshalJSON() ([]byte, error) {
	if d.Time.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + d.Time.Format(dateTimeLayout) + `"`), nil
}

// UnmarshalJSON parses Jira's timestamp format (and RFC 3339).
func (d *DateTime) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	if s == "" || s == "null" {
		d.Time = time.Time{}
		return nil
	}
	var lastErr error
	for _, layout := range dateTimeParseLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			d.Time = t
			return nil
		} else {
			lastErr = err
		}
	}
	return lastErr
}

// dateLayout is the date-only wire form ("2023-10-15").
const dateLayout = "2006-01-02"

// Date is a Jira date with no time component.
type Date struct {
	time.Time
}

// MarshalJSON emits the date-only form, or null for the zero value.
func (d Date) MarshalJSON() ([]byte, error) {
	if d.Time.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + d.Time.Format(dateLayout) + `"`), nil
}

// UnmarshalJSON parses the date-only form.
func (d *Date) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	if s == "" || s == "null" {
		d.Time = time.Time{}
		return nil
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return err
	}
	d.Time = t
	return nil
}

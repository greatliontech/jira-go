package jira

import "github.com/greatliontech/jira-go/internal/core"

// DateTime is a Jira timestamp. Generated request/response structs use it
// for date-time fields; it round-trips Jira's wire format (which is not
// RFC 3339) and exposes the embedded time.Time:
//
//	due := jira.DateTime{Time: time.Now().Add(48 * time.Hour)}
type DateTime = core.DateTime

// Date is a Jira date with no time component, used by generated structs
// for date fields.
type Date = core.Date

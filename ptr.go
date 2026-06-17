package jira

// Ptr returns a pointer to v. It's a convenience for the optional pointer
// fields and query params in this package, which use *T to distinguish unset
// from a zero value:
//
//	c.Issues.GetIssue(ctx, "PROJ-1", &jira.GetIssueParams{FailFast: jira.Ptr(false)})
func Ptr[T any](v T) *T { return &v }

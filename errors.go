package jira

import "github.com/greatliontech/jira-go/internal/core"

// APIError is returned when a Jira endpoint responds with a non-2xx
// status. It carries the status code, the decoded ErrorCollection fields
// (ErrorMessages, Errors), and the raw body. Use [AsAPIError] to extract
// it from a returned error.
type APIError = core.APIError

// AsAPIError unwraps err into an *[APIError] if the failure came from a
// Jira error response, so callers can branch on StatusCode or field
// errors:
//
//	if apiErr, ok := jira.AsAPIError(err); ok && apiErr.StatusCode == 404 {
//		// not found
//	}
func AsAPIError(err error) (*APIError, bool) {
	return core.AsAPIError(err)
}

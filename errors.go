package jira

import "github.com/greatliontech/jira-go/internal/core"

// APIError is returned when a Jira endpoint responds with a non-2xx status.
// It carries the status code, the decoded ErrorCollection fields
// (ErrorMessages, Errors), and the raw body. Extract it with errors.As:
//
//	var apiErr *jira.APIError
//	if errors.As(err, &apiErr) && apiErr.StatusCode == 404 {
//		// not found
//	}
type APIError = core.APIError

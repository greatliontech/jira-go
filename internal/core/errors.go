package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// APIError is returned when a Jira endpoint responds with a non-2xx
// status. It carries the HTTP method/URL that were called, the status
// code, the decoded fields of Jira's ErrorCollection
// (https://developer.atlassian.com/cloud/jira/platform/rest/v3/intro/#error-responses),
// and the raw response body for cases the structured fields don't cover.
//
// RetryAfter is parsed from the Retry-After response header when the
// server supplies it (typical for 429 Too Many Requests and 503 Service
// Unavailable). Zero when the header is absent, malformed, or the
// response carried no retry hint.
type APIError struct {
	Method     string
	URL        string
	StatusCode int
	// ErrorMessages are the top-level messages from
	// ErrorCollection.errorMessages, e.g. "Issue does not exist".
	ErrorMessages []string
	// Errors maps a field or parameter name to its message, from
	// ErrorCollection.errors, e.g. {"summary": "You must specify a summary."}.
	Errors map[string]string
	// Body is the raw response body, capped at the transport's configured
	// MaxResponseBytes. Non-nil for non-empty error responses even when
	// the body is not a well-formed ErrorCollection.
	Body       []byte
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	var head string
	if e.Method != "" && e.URL != "" {
		head = fmt.Sprintf("jira: %s %s: %d", e.Method, e.URL, e.StatusCode)
	} else {
		head = fmt.Sprintf("jira: %d", e.StatusCode)
	}
	var parts []string
	parts = append(parts, e.ErrorMessages...)
	// Field errors in a stable (sorted) order so the message is
	// deterministic across runs.
	if len(e.Errors) > 0 {
		keys := make([]string, 0, len(e.Errors))
		for k := range e.Errors {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s: %s", k, e.Errors[k]))
		}
	}
	if len(parts) == 0 {
		return head
	}
	return head + " " + strings.Join(parts, "; ")
}

// Decode unmarshals e.Body into out, so callers that need a response
// schema the structured fields don't capture can access it without
// re-fetching.
func (e *APIError) Decode(out any) error {
	if len(e.Body) == 0 {
		return errors.New("jira: APIError has no body to decode")
	}
	return json.Unmarshal(e.Body, out)
}

// AsAPIError unwraps err into an *APIError if possible.
func AsAPIError(err error) (*APIError, bool) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr, true
	}
	return nil, false
}

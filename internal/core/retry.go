package core

import (
	"net/http"
	"time"
)

// RetryPolicy decides whether the transport should retry a failed
// request. It is queried after every transport-level outcome — both
// transport errors (resp == nil, err != nil) and non-2xx responses
// (resp != nil, err == nil) — and returns the delay to wait plus whether
// to attempt again.
//
// The transport calls Next with attempt=1 after the first failure, 2
// after the second, and so on. Returning (0, false) stops the retry loop
// and surfaces the last response/error to the caller. When the policy
// asks to retry with a zero delay, the transport falls back to the
// response's Retry-After header if present.
//
// Implementations MUST be safe for concurrent use: a single policy
// instance drives every concurrent call.
type RetryPolicy interface {
	Next(attempt int, resp *http.Response, err error) (delay time.Duration, retry bool)
}

// RetryPolicyFunc adapts a plain function to RetryPolicy.
type RetryPolicyFunc func(attempt int, resp *http.Response, err error) (time.Duration, bool)

// Next implements RetryPolicy.
func (f RetryPolicyFunc) Next(attempt int, resp *http.Response, err error) (time.Duration, bool) {
	return f(attempt, resp, err)
}

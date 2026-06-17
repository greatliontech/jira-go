package core

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBasicAuth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if err := BasicAuth("you@example.com", "tok123").Apply(req); err != nil {
		t.Fatal(err)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("you@example.com:tok123"))
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("Authorization = %q, want %q", got, want)
	}
}

func TestBearerToken(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if err := BearerToken("abc.def.ghi").Apply(req); err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer abc.def.ghi" {
		t.Fatalf("Authorization = %q, want Bearer abc.def.ghi", got)
	}
}

func TestAPIErrorMessageDeterministic(t *testing.T) {
	e := &APIError{
		Method:        "POST",
		URL:           "https://x.atlassian.net/rest/api/3/issue",
		StatusCode:    400,
		ErrorMessages: []string{"Field 'summary' is required."},
		Errors:        map[string]string{"project": "bad", "assignee": "missing"},
	}
	got := e.Error()
	// Field errors must be sorted for a stable message.
	want := "jira: POST https://x.atlassian.net/rest/api/3/issue: 400 Field 'summary' is required.; assignee: missing; project: bad"
	if got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

func TestAPIErrorMessageNoContext(t *testing.T) {
	e := &APIError{StatusCode: 503}
	if got := e.Error(); got != "jira: 503" {
		t.Fatalf("Error() = %q, want %q", got, "jira: 503")
	}
}

func TestAsAPIError(t *testing.T) {
	base := &APIError{StatusCode: 404}
	wrapped := fmt.Errorf("context: %w", base)
	got, ok := AsAPIError(wrapped)
	if !ok || got != base {
		t.Fatalf("AsAPIError() = %v, %v; want the wrapped *APIError", got, ok)
	}
	if _, ok := AsAPIError(errors.New("plain")); ok {
		t.Fatal("AsAPIError matched a non-APIError")
	}
}

func TestAPIErrorDecode(t *testing.T) {
	e := &APIError{Body: []byte(`{"status":418}`)}
	var out struct {
		Status int `json:"status"`
	}
	if err := e.Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Status != 418 {
		t.Fatalf("decoded status = %d, want 418", out.Status)
	}
	if err := (&APIError{}).Decode(&out); err == nil {
		t.Fatal("Decode on empty body should error")
	}
}

func TestRetryPolicyFunc(t *testing.T) {
	var p RetryPolicy = RetryPolicyFunc(func(attempt int, resp *http.Response, err error) (time.Duration, bool) {
		return time.Second, attempt < 3
	})
	if d, ok := p.Next(1, nil, nil); !ok || d != time.Second {
		t.Fatalf("Next(1) = %v, %v; want 1s, true", d, ok)
	}
	if _, ok := p.Next(3, nil, nil); ok {
		t.Fatal("Next(3) should stop retrying")
	}
}

package jira

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// These tests exercise the GENERATED client end-to-end against an httptest
// server: construction, an authenticated path-param request, query encoding,
// JSON decode, a pagination iterator, and typed error handling.

func TestNewValidation(t *testing.T) {
	if _, err := New(BasicAuth("e", "t")); err == nil {
		t.Error("New without a base URL should error")
	}
	if _, err := New(SiteBaseURL("x")); err == nil {
		t.Error("New without auth should error")
	}
}

func TestGeneratedGetIssue(t *testing.T) {
	var gotPath, gotAuth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"10001","key":"TEST-1","self":"https://x/rest/api/3/issue/10001"}`)
	}))
	defer ts.Close()

	c, err := New(BaseURL(ts.URL), BasicAuth("you@example.com", "tok"))
	if err != nil {
		t.Fatal(err)
	}
	issue, err := c.Issues.GetIssue(context.Background(), "TEST-1", nil)
	if err != nil {
		t.Fatalf("GetIssue: %v", err)
	}
	if issue.Key != "TEST-1" || issue.ID != "10001" {
		t.Errorf("decoded issue = %+v", issue)
	}
	if gotPath != "/rest/api/3/issue/TEST-1" {
		t.Errorf("request path = %q", gotPath)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("you@example.com:tok"))
	if gotAuth != want {
		t.Errorf("auth = %q", gotAuth)
	}
}

func TestGeneratedQueryParams(t *testing.T) {
	var gotQuery string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"id":"1","key":"K-1"}`)
	}))
	defer ts.Close()
	c, _ := New(BaseURL(ts.URL), BasicAuth("e", "t"))
	_, err := c.Issues.GetIssue(context.Background(), "K-1", &GetIssueParams{
		Fields: []string{"summary", "status"},
		Expand: "names",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Array query params expand to repeated keys; scalars are single.
	if !contains(gotQuery, "fields=summary") || !contains(gotQuery, "fields=status") || !contains(gotQuery, "expand=names") {
		t.Errorf("query = %q", gotQuery)
	}
}

func TestGeneratedTypedError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"errorMessages":["Issue does not exist"],"errors":{}}`)
	}))
	defer ts.Close()
	c, _ := New(BaseURL(ts.URL), BasicAuth("e", "t"))
	_, err := c.Issues.GetIssue(context.Background(), "NOPE-1", nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error is not *APIError: %v", err)
	}
	if apiErr.StatusCode != 404 || len(apiErr.ErrorMessages) != 1 {
		t.Errorf("APIError = %+v", apiErr)
	}
}

func TestGeneratedPaginationIterator(t *testing.T) {
	var calls int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			_, _ = io.WriteString(w, `{"startAt":0,"maxResults":2,"total":3,"isLast":false,"dashboards":[{"id":"1"},{"id":"2"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"startAt":2,"maxResults":2,"total":3,"isLast":true,"dashboards":[{"id":"3"}]}`)
	}))
	defer ts.Close()
	c, _ := New(BaseURL(ts.URL), BasicAuth("e", "t"))
	var ids []string
	for d, err := range c.Dashboards.GetAllDashboardsAll(context.Background(), nil) {
		if err != nil {
			t.Fatalf("iterator: %v", err)
		}
		if d.ID != "" {
			ids = append(ids, d.ID)
		}
	}
	if len(ids) != 3 {
		t.Errorf("iterated %d dashboards (%v), want 3 across 2 pages", len(ids), ids)
	}
	if calls != 2 {
		t.Errorf("server hit %d times, want 2", calls)
	}
}

// TestUnionFieldRoundTrip exercises a struct with a union-interface field:
// MarshalJSON must inject the discriminator, and UnmarshalJSON must decode
// the field into the right concrete variant (encoding/json alone cannot).
func TestUnionFieldRoundTrip(t *testing.T) {
	// Marshal: the variant injects its nodeType tag.
	b, err := json.Marshal(WorkflowSimpleCondition{Type: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(string(b), `"nodeType":"simple"`) {
		t.Errorf("marshal = %s, want nodeType=simple", b)
	}
	// Unmarshal a struct whose conditionsTree field is the union.
	var wr WorkflowRules
	if err := json.Unmarshal([]byte(`{"conditionsTree":{"nodeType":"simple","type":"only-assignee"}}`), &wr); err != nil {
		t.Fatalf("unmarshal union field: %v", err)
	}
	sc, ok := wr.ConditionsTree.(WorkflowSimpleCondition)
	if !ok {
		t.Fatalf("ConditionsTree = %T, want WorkflowSimpleCondition", wr.ConditionsTree)
	}
	if sc.Type != "only-assignee" {
		t.Errorf("decoded variant Type = %q", sc.Type)
	}
}

// TestOptionalBoolParam verifies an optional bool query param (modeled as
// *bool) can send an explicit false.
func TestOptionalBoolParam(t *testing.T) {
	var gotQuery string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"id":"1","key":"K-1"}`)
	}))
	defer ts.Close()
	c, _ := New(BaseURL(ts.URL), BasicAuth("e", "t"))
	no := false
	if _, err := c.Issues.GetIssue(context.Background(), "K-1", &GetIssueParams{FailFast: &no}); err != nil {
		t.Fatal(err)
	}
	if !contains(gotQuery, "failFast=false") {
		t.Errorf("query = %q, want explicit failFast=false", gotQuery)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

package jira

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestBodyCursorPagination verifies that for a POST endpoint whose cursor
// rides in the request body, the iterator threads nextPageToken back through
// the body between pages and stops when the server returns an empty token.
func TestBodyCursorPagination(t *testing.T) {
	var bodyTokens []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			NextPageToken string `json:"nextPageToken"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodyTokens = append(bodyTokens, body.NextPageToken)
		if len(bodyTokens) == 1 {
			_, _ = io.WriteString(w, `{"issues":[{"key":"A"},{"key":"B"}],"nextPageToken":"tok1"}`)
			return
		}
		_, _ = io.WriteString(w, `{"issues":[{"key":"C"}],"nextPageToken":""}`)
	}))
	defer ts.Close()

	c, _ := New(BaseURL(ts.URL), BasicAuth("e", "t"))
	var keys []string
	req := SearchAndReconcileRequestBean{JQL: "project = TEST"}
	for issue, err := range c.IssueSearch.SearchAndReconsileIssuesUsingJQLPostAll(context.Background(), req) {
		if err != nil {
			t.Fatalf("iterator: %v", err)
		}
		keys = append(keys, issue.Key)
	}
	if len(keys) != 3 {
		t.Errorf("iterated %d issues (%v), want 3 across 2 pages", len(keys), keys)
	}
	if len(bodyTokens) != 2 || bodyTokens[0] != "" || bodyTokens[1] != "tok1" {
		t.Errorf("body nextPageToken across calls = %v, want [\"\", \"tok1\"]", bodyTokens)
	}
}

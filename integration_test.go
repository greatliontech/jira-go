//go:build integration

// Package jira live integration tests. Gated by the `integration` build tag
// so the default `go test` / `task test` never touches the network. Run with:
//
//	JIRA_SITE=your-domain JIRA_EMAIL=you@example.com JIRA_API_TOKEN=xxx \
//	  go test -tags integration -run Integration ./jira/
package jira

import (
	"context"
	"os"
	"testing"
)

func integrationClient(t *testing.T) *Client {
	t.Helper()
	site, email, token := os.Getenv("JIRA_SITE"), os.Getenv("JIRA_EMAIL"), os.Getenv("JIRA_API_TOKEN")
	if site == "" || email == "" || token == "" {
		t.Skip("set JIRA_SITE, JIRA_EMAIL, JIRA_API_TOKEN to run integration tests")
	}
	c, err := New(SiteBaseURL(site), BasicAuth(email, token))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestIntegrationGetCurrentUser(t *testing.T) {
	c := integrationClient(t)
	user, err := c.Myself.GetCurrentUser(context.Background(), nil)
	if err != nil {
		t.Fatalf("GetCurrentUser: %v", err)
	}
	if user.AccountID == "" {
		t.Errorf("current user has no accountId: %+v", user)
	}
	t.Logf("authenticated as %s (%s)", user.DisplayName, user.AccountID)
}

func TestIntegrationSearchJQL(t *testing.T) {
	c := integrationClient(t)
	opts := &SearchAndReconcileIssuesUsingJQLParams{JQL: "ORDER BY created DESC"}
	n := 0
	for issue, err := range c.IssueSearch.SearchAndReconcileIssuesUsingJQLAll(context.Background(), opts) {
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		if issue.Key == "" {
			t.Error("issue with empty key")
		}
		if n++; n >= 5 {
			break // a handful is enough to prove the iterator works
		}
	}
	t.Logf("iterated %d issues", n)
}

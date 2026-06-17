package jira_test

import (
	"context"
	"fmt"
	"log"

	"github.com/greatliontech/jira-go/jira"
)

func ExampleNew() {
	// API token (Basic auth) against https://your-domain.atlassian.net.
	c, err := jira.New(
		jira.SiteBaseURL("your-domain"),
		jira.BasicAuth("you@example.com", "api-token"),
	)
	if err != nil {
		log.Fatal(err)
	}
	_ = c
}

func ExampleClient_oauth2() {
	// OAuth 2.0 (3LO) against https://api.atlassian.com/ex/jira/{cloudID}.
	c, err := jira.New(
		jira.CloudBaseURL("cloud-id"),
		jira.OAuth2("access-token"),
	)
	if err != nil {
		log.Fatal(err)
	}
	_ = c
}

func ExampleIssues_GetIssue() {
	c, _ := jira.New(jira.SiteBaseURL("your-domain"), jira.BasicAuth("you@example.com", "tok"))

	issue, err := c.Issues.GetIssue(context.Background(), "PROJ-123", nil)
	if apiErr, ok := jira.AsAPIError(err); ok && apiErr.StatusCode == 404 {
		fmt.Println("issue not found")
		return
	} else if err != nil {
		log.Fatal(err)
	}
	fmt.Println(issue.Key)
}

func ExampleIssueSearch_SearchAndReconsileIssuesUsingJQLAll() {
	c, _ := jira.New(jira.SiteBaseURL("your-domain"), jira.BasicAuth("you@example.com", "tok"))

	opts := &jira.SearchAndReconsileIssuesUsingJQLParams{
		JQL: "project = PROJ ORDER BY created DESC",
	}
	// Auto-paginating iterator over every matching issue (Go 1.23 range-over-func).
	for issue, err := range c.IssueSearch.SearchAndReconsileIssuesUsingJQLAll(context.Background(), opts) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(issue.Key)
	}
}

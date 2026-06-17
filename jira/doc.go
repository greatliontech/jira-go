// Package jira is an idiomatic Go client for the Jira Cloud platform REST
// API v3. The resource methods and request/response types are generated
// from Atlassian's OpenAPI document; this file and the other hand-written
// files (auth, options, errors) provide the client construction surface.
//
// A client pairs one base-URL option with one auth option:
//
//	// API token (Basic auth) against https://your-domain.atlassian.net:
//	c, err := jira.New(
//		jira.SiteBaseURL("your-domain"),
//		jira.BasicAuth("you@example.com", apiToken),
//	)
//
//	// OAuth 2.0 (3LO) against https://api.atlassian.com/ex/jira/{cloudId}:
//	c, err := jira.New(
//		jira.CloudBaseURL(cloudID),
//		jira.OAuth2(accessToken),
//	)
//
// Non-2xx responses are returned as *[APIError]; use [AsAPIError] to
// inspect the status code and field errors.
package jira

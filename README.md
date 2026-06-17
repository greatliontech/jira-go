# jira-go

Idiomatic Go bindings for the **Jira Cloud platform REST API v3**.

The binding code in [`jira/`](jira/) is **generated** from Atlassian's official OpenAPI
document through an intermediate representation we control, so the surface is Go-idiomatic
rather than a mechanical transliteration. The generator lives in [`cmd/jiragen`](cmd/jiragen);
the hand-written runtime lives in [`internal/`](internal/).

Coverage: all 99 API tags — **583 methods**, **1438 types**, **71 auto-pagination iterators**.

## Install

```sh
go get github.com/greatliontech/jira-go/jira
```

## Authentication

Jira Cloud has two access modes; pair one base-URL option with one auth option:

```go
import "github.com/greatliontech/jira-go/jira"

// API token (Basic auth) against https://your-domain.atlassian.net.
// Create a token at https://id.atlassian.com/manage-profile/security/api-tokens.
c, err := jira.New(
    jira.SiteBaseURL("your-domain"),
    jira.BasicAuth("you@example.com", apiToken),
)

// OAuth 2.0 (3LO) against https://api.atlassian.com/ex/jira/{cloudID}.
// You supply (and refresh) the access token; resolve the cloud id via
// https://api.atlassian.com/oauth/token/accessible-resources.
c, err := jira.New(
    jira.CloudBaseURL(cloudID),
    jira.OAuth2(accessToken),
)
```

## Usage

```go
ctx := context.Background()

// Fetch an issue (the second argument is an optional *GetIssueParams for query options).
issue, err := c.Issues.GetIssue(ctx, "PROJ-123", nil)

// Create an issue.
created, err := c.Issues.CreateIssue(ctx, jira.IssueUpdateDetails{
    Fields: map[string]any{
        "project":   map[string]any{"key": "PROJ"},
        "issuetype": map[string]any{"name": "Task"},
        "summary":   "Generated from jira-go",
    },
}, nil)

// Search with JQL and iterate every matching issue across pages (Go 1.23 range-over-func).
opts := &jira.SearchAndReconsileIssuesUsingJQLParams{Jql: "project = PROJ ORDER BY created DESC"}
for issue, err := range c.IssueSearch.SearchAndReconsileIssuesUsingJQLAll(ctx, opts) {
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(issue.Key)
}
```

### Error handling

Non-2xx responses are returned as `*jira.APIError`:

```go
issue, err := c.Issues.GetIssue(ctx, "NOPE-1", nil)
if apiErr, ok := jira.AsAPIError(err); ok {
    if apiErr.StatusCode == 404 {
        // not found; apiErr.ErrorMessages / apiErr.Errors carry Jira's details
    }
}
```

### Dates

Jira timestamps are not RFC 3339 (the timezone offset has no colon), so date-time fields use
`jira.DateTime` (and `jira.Date` for date-only), both embedding `time.Time`:

```go
due := jira.DateTime{Time: time.Now().Add(48 * time.Hour)}
fmt.Println(issue.Fields) // server-populated fields are a free-form map[string]any
```

## Notes and limitations (v0)

- **ADF**: comment/description bodies use Atlassian Document Format, which the spec leaves
  untyped — those fields are `any` / `map[string]any`. A typed ADF builder is future work.
- **Attachment upload / multipart**: the spec models these awkwardly, so the generated
  methods take a pre-built body: `(body io.Reader, contentType string)`.
- **OAuth2**: the runtime consumes an access token; the authorization-code flow and refresh
  are the caller's responsibility.

## Development

```sh
task              # list tasks
task specs:update # refresh the vendored OpenAPI document (pinned build)
task gen          # regenerate the jira package
task check        # build + vet + test (race)
```

The generator is deterministic: regenerating from the same spec produces byte-identical
output. See [`docs/spec.md`](docs/spec.md) for the design contract.

## License

[Apache 2.0](LICENSE).

# jira-go

Idiomatic Go bindings for the **Jira Cloud platform REST API v3**.

The binding code in `jira/` is **generated** from the official Atlassian OpenAPI document
through an intermediate representation we control, so the surface is Go-idiomatic rather
than a mechanical transliteration. The generator lives in `cmd/jiragen`; the hand-written
runtime lives in `internal/`.

> Status: under construction. See [`docs/spec.md`](docs/spec.md) for the requirements
> contract and [`docs/plan.md`](docs/plan.md) for the implementation roadmap.

## Install

```sh
go get github.com/greatliontech/jira-go/jira
```

## Usage (planned surface)

```go
import "github.com/greatliontech/jira-go/jira"

// API token (Basic auth) against your site:
c, err := jira.New(
    jira.SiteBaseURL("your-domain"),
    jira.BasicAuth("you@example.com", apiToken),
)

// OAuth2 3LO against api.atlassian.com:
c, err := jira.New(
    jira.CloudBaseURL(cloudID),
    jira.OAuth2(accessToken),
)

issue, err := c.Issues.GetIssue(ctx, "PROJ-123", nil)
```

## Development

```sh
task              # list tasks
task specs:update # refresh the vendored OpenAPI document (pinned build)
task gen          # regenerate the jira package
task check        # build + vet + test (race)
```

The generator is deterministic: regenerating from the same spec produces byte-identical
output.

## License

See [LICENSE](LICENSE).

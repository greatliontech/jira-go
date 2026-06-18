# jira-go

Idiomatic Go bindings for the **Jira Cloud platform REST API v3**.

The generated client lives at the **module root** (package `jira`); it is **generated** from
Atlassian's official OpenAPI document through an intermediate representation we control, so
the surface is Go-idiomatic rather than a mechanical transliteration. The generator lives in
[`cmd/jiragen`](cmd/jiragen); the hand-written runtime lives in [`internal/`](internal/);
public helper packages (e.g. ADF) live under [`pkg/`](pkg/).

Coverage: all 99 API tags — **583 methods**, **1440 types**, **75 auto-pagination iterators**.

## Install

```sh
go get github.com/greatliontech/jira-go
```

## Authentication

Pair one base-URL option with one auth option:

```go
import "github.com/greatliontech/jira-go"

// API token (Basic auth) against https://your-domain.atlassian.net.
// Create a token at https://id.atlassian.com/manage-profile/security/api-tokens.
c, err := jira.New(
    jira.SiteBaseURL("your-domain"),
    jira.BasicAuth("you@example.com", apiToken),
)

// OAuth 2.0 (3LO) against https://api.atlassian.com/ex/jira/{cloudID}.
// You supply the access token (OAuth2Source refreshes it — see below).
c, err := jira.New(
    jira.CloudBaseURL(cloudID),
    jira.OAuth2(accessToken),
)

// OAuth 2.0 (2LO) client-credentials — a service account, no user, fully
// unattended. The client mints, caches, and refreshes the token for you.
c, err := jira.New(
    jira.CloudBaseURL(cloudID),
    jira.ClientCredentials(clientID, clientSecret),
)
```

Resolve the `cloudID` via `https://api.atlassian.com/oauth/token/accessible-resources`.

## Usage

```go
ctx := context.Background()

// Fetch an issue (the second argument is an optional *GetIssueParams for query options).
issue, err := c.Issues.GetIssue(ctx, "PROJ-123", nil)

// Create an issue. Field values are a dynamic map (the set is instance-specific);
// the By* helpers build the reference shapes Jira expects.
created, err := c.Issues.CreateIssue(ctx, jira.IssueUpdateDetails{
    Fields: map[string]any{
        "project":   jira.ByKey("PROJ"),
        "issuetype": jira.ByName("Task"),
        "summary":   "Generated from jira-go",
    },
}, nil)

// Search with JQL and iterate every matching issue across pages (Go 1.23 range-over-func).
opts := &jira.SearchAndReconcileIssuesUsingJQLParams{JQL: "project = PROJ ORDER BY created DESC"}
for issue, err := range c.IssueSearch.SearchAndReconcileIssuesUsingJQLAll(ctx, opts) {
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(issue.Key)
}
```

Every paginated endpoint has an `…All` iterator alongside the single-page method —
offset (`PageBean`), token-cursor, and cursor-in-the-body POST endpoints all iterate
the same way.

### Dynamic issue fields

Issue fields are an open map (`map[string]any`): the set is instance-specific (custom
fields), so the API does not type it. Read individual values with `jira.FieldValue[T]` —
it works for system and custom fields alike, you name the type:

```go
issue, _ := c.Issues.GetIssue(ctx, "PROJ-123", &jira.GetIssueParams{
    Fields: []string{"summary", "status", "customfield_10016"},
})
summary, _ := jira.FieldValue[string](issue.Fields, "summary")
status, _  := jira.FieldValue[jira.StatusDetails](issue.Fields, "status")
points, err := jira.FieldValue[float64](issue.Fields, "customfield_10016")
if errors.Is(err, jira.ErrFieldAbsent) {
    // not requested, or null on this issue
}
```

On write, `jira.ByKey`/`ByID`/`ByName`/`ByAccountID` build the reference shapes Jira
expects, and `jira.Ptr` takes a pointer to a literal for the optional `*T` fields and
params:

```go
c.Issues.GetIssue(ctx, "PROJ-123", &jira.GetIssueParams{FailFast: jira.Ptr(false)})
```

For a whole-struct view, the [`pkg/fields`](pkg/fields) codec maps the field map to and from
a struct with `jira:` tags — a wrap key handles reference shapes, nested structs recurse, and
a three-state `Optional` distinguishes set / clear / leave-alone for partial updates:

```go
import "github.com/greatliontech/jira-go/pkg/fields"

type Issue struct {
    Summary  string                  `jira:"summary"`
    Project  string                  `jira:"project,key"`        // ⇄ {"key":"PROJ"}
    Points   float64                 `jira:"customfield_10016"`
    Assignee fields.Optional[string] `jira:"assignee,accountId"` // set / clear / leave
    Rest     map[string]any          `jira:",remain"`            // catch-all for everything else
}

var iss Issue
fields.Unmarshal(issue.Fields, &iss)                           // read
m, _ := fields.Marshal(Issue{Summary: "Hi", Project: "PROJ"}) // write
```

### Error handling

Non-2xx responses are returned as `*jira.APIError`:

```go
issue, err := c.Issues.GetIssue(ctx, "NOPE-1", nil)
var apiErr *jira.APIError
if errors.As(err, &apiErr) {
    if apiErr.StatusCode == 404 {
        // not found; apiErr.ErrorMessages / apiErr.Errors carry Jira's details
    }
}
```

### Dates and durations

Jira timestamps are not RFC 3339 (the timezone offset has no colon), so date-time fields use
`jira.DateTime` (and `jira.Date` for date-only), both embedding `time.Time`:

```go
due := jira.NewDate(time.Now().AddDate(0, 0, 7)) // also jira.NewDateTime(t) / DateTime{Time: t}
```

Time-tracking durations (`"2w 3d 4h"`) depend on the instance's hours-per-day and
days-per-week settings, so the converters take them explicitly:

```go
secs, _ := jira.ParseDuration("2d 4h", jira.DefaultHoursPerDay, jira.DefaultDaysPerWeek)
str := jira.FormatDuration(7200, jira.DefaultHoursPerDay, jira.DefaultDaysPerWeek) // "2h"
```

### Rich text (ADF)

Description and comment bodies use Atlassian Document Format. The spec leaves those fields
untyped (`any`), so build them with the [`pkg/adf`](pkg/adf) package:

```go
import "github.com/greatliontech/jira-go/pkg/adf"

body := adf.Doc(
    adf.Paragraph(
        adf.Text("Shipped "),
        adf.Strong(adf.Text("v1.0")),
        adf.Text(" — see "),
        adf.Link("https://example.com", adf.Text("the notes")),
    ),
)
comment := jira.Comment{Body: body}
```

An `adf.Node` marshals straight to ADF JSON, so it drops into any ADF field.

### Attachments

File uploads are typed; the client builds the multipart body and the XSRF header:

```go
f, _ := os.Open("report.pdf")
defer f.Close()
atts, err := c.IssueAttachments.AddAttachment(ctx, "PROJ-1",
    jira.FileUpload{Name: "report.pdf", Content: f})
```

### Async operations

Operations Jira runs asynchronously (it answers with `303` and a task `Location`) return a
pollable `*jira.AsyncTask`:

```go
task, err := c.IssueFields.DeleteCustomField(ctx, "customfield_10000")
if err != nil {
    return err
}
progress, err := c.Tasks.GetTask(ctx, task.TaskID())
```

### OAuth2 token refresh

`OAuth2(token)` attaches a static token. When the token rotates, use `OAuth2Source` — it
pulls a fresh token from your source on every request:

```go
c, _ := jira.New(jira.CloudBaseURL(cloudID), jira.OAuth2Source(
    func(ctx context.Context) (string, error) { return tokenSource.Token() },
))
```

The interactive authorization-code consent that first mints a token runs in your
application — a browser redirect cannot live in a client library.

### Webhooks

Two distinct things. The dynamic-webhook **registration** REST API (`c.Webhooks.*`) is
generated like any other resource — but it is **app-only** (the spec: *"Only Connect and
OAuth 2.0 apps can register and manage webhooks"*), so it is not usable with a Basic API
token or 2LO service account.

For a non-app integration you configure a webhook in the Jira UI (Settings → System →
WebHooks) pointing at your server, and **receive** deliveries with the
[`pkg/webhook`](pkg/webhook) package:

```go
import "github.com/greatliontech/jira-go/pkg/webhook"

func handler(w http.ResponseWriter, r *http.Request) {
    ev, err := webhook.Read(r, secret) // verifies X-Hub-Signature, then parses
    if err != nil {
        http.Error(w, "invalid webhook", http.StatusBadRequest)
        return
    }
    switch ev.WebhookEvent {
    case webhook.EventIssueUpdated:
        issue, _ := ev.Issue()  // *jira.IssueBean — reuses the generated types
    }
}
```

Set a **Secret** on the webhook and Jira Cloud signs the body (HMAC-SHA256, `X-Hub-Signature`);
`Read`/`Verify` check it with a constant-time compare. For a webhook configured without a
secret, use `webhook.ReadUnverified`.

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

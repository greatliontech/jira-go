package jira

import (
	"github.com/greatliontech/jira-go/internal/core"
	"github.com/greatliontech/jira-go/internal/transport"
)

// Authenticator attaches Jira Cloud credentials to an outgoing request.
// Most callers use the BasicAuth or OAuth2 options rather than
// implementing this directly; WithAuth installs a custom implementation.
type Authenticator = core.Authenticator

// RetryPolicy decides whether a failed request is retried. Implement it
// directly or adapt a function with [RetryPolicyFunc].
type RetryPolicy = core.RetryPolicy

// RetryPolicyFunc adapts a plain function to [RetryPolicy].
type RetryPolicyFunc = core.RetryPolicyFunc

// BasicAuth authenticates with a Jira account email and an API token over
// HTTP Basic auth — the access mode for SiteBaseURL. Create an API token
// at https://id.atlassian.com/manage-profile/security/api-tokens.
func BasicAuth(email, apiToken string) Option {
	return WithAuth(core.BasicAuth(email, apiToken))
}

// OAuth2 authenticates with a static OAuth 2.0 (3LO) bearer access token —
// the access mode for CloudBaseURL. The token is attached as-is; use
// [OAuth2Source] when it needs refreshing.
func OAuth2(accessToken string) Option {
	return WithAuth(core.BearerToken(accessToken))
}

// TokenSource returns a currently-valid OAuth 2.0 access token, refreshing
// as needed. A golang.org/x/oauth2.TokenSource adapts in a few lines:
//
//	src := func(ctx context.Context) (string, error) {
//		t, err := ts.Token() // ts is an oauth2.TokenSource
//		if err != nil {
//			return "", err
//		}
//		return t.AccessToken, nil
//	}
type TokenSource = core.TokenSource

// OAuth2Source authenticates with OAuth 2.0 (3LO), pulling a fresh access
// token from src on every request so a refreshing source keeps the client
// authenticated without rebuilding it. The interactive authorization-code
// consent that first mints the token still belongs in your application.
func OAuth2Source(src TokenSource) Option {
	return WithAuth(core.BearerTokenSource(src))
}

// WithAuth installs a custom [Authenticator]. Prefer BasicAuth or OAuth2
// for the standard schemes.
func WithAuth(a Authenticator) Option {
	return func(c *transport.Config) { c.Auth = a }
}

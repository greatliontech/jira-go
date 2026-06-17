package jira

import (
	"context"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/greatliontech/jira-go/internal/core"
	"github.com/greatliontech/jira-go/internal/transport"
)

// atlassianTokenURL is Atlassian's OAuth 2.0 token endpoint, used by the
// client-credentials (2LO) grant.
const atlassianTokenURL = "https://auth.atlassian.com/oauth/token"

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

// ClientCredentials authenticates with the OAuth 2.0 (2LO) client-credentials
// grant — a service account acting with no user. It exchanges clientID and
// clientSecret for a bearer access token at Atlassian's token endpoint
// (https://auth.atlassian.com/oauth/token), then caches the token and
// refreshes it near expiry. Pair it with CloudBaseURL.
//
// Unlike OAuth2 / OAuth2Source there is no interactive consent — the grant is
// fully non-interactive, so this is the option for unattended automation:
//
//	c, err := jira.New(
//		jira.CloudBaseURL(cloudID),
//		jira.ClientCredentials(clientID, clientSecret),
//	)
func ClientCredentials(clientID, clientSecret string, opts ...ClientCredentialsOption) Option {
	cfg := ccConfig{tokenURL: atlassianTokenURL}
	for _, o := range opts {
		o(&cfg)
	}
	cc := &clientcredentials.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		TokenURL:     cfg.tokenURL,
		Scopes:       cfg.scopes,
		AuthStyle:    oauth2.AuthStyleInParams, // client_id/secret in the form body
	}
	// ReuseTokenSource (under TokenSource) caches the token and is safe for
	// concurrent use; it refetches only when the current token is near expiry.
	// The token-endpoint fetch uses this background context, not the per-request
	// context — fine, since refreshes are infrequent and shared across requests.
	ts := cc.TokenSource(context.Background())
	return OAuth2Source(func(ctx context.Context) (string, error) {
		t, err := ts.Token()
		if err != nil {
			return "", err
		}
		return t.AccessToken, nil
	})
}

// ClientCredentialsOption customizes the [ClientCredentials] grant.
type ClientCredentialsOption func(*ccConfig)

type ccConfig struct {
	tokenURL string
	scopes   []string
}

// ClientCredentialsTokenURL overrides the OAuth 2.0 token endpoint (default
// https://auth.atlassian.com/oauth/token).
func ClientCredentialsTokenURL(tokenURL string) ClientCredentialsOption {
	return func(c *ccConfig) { c.tokenURL = tokenURL }
}

// ClientCredentialsScopes sets the OAuth 2.0 scopes requested for the grant.
func ClientCredentialsScopes(scopes ...string) ClientCredentialsOption {
	return func(c *ccConfig) { c.scopes = scopes }
}

// WithAuth installs a custom [Authenticator]. Prefer BasicAuth or OAuth2
// for the standard schemes.
func WithAuth(a Authenticator) Option {
	return func(c *transport.Config) { c.Auth = a }
}

// Package core holds the shared runtime types the generated Jira client
// depends on: the Authenticator abstraction, the concrete auth schemes,
// the typed API error, and the optional retry policy. It exists as its
// own package so the generated jira package and the transport can both
// depend on it without an import cycle.
package core

import (
	"context"
	"encoding/base64"
	"net/http"
)

// Authenticator mutates an outgoing HTTP request to satisfy Jira Cloud's
// authentication. Apply is called for every request (including each retry
// attempt) and must be safe for concurrent use.
type Authenticator interface {
	Apply(*http.Request) error
}

// AuthenticatorFunc adapts a plain function to the Authenticator interface.
type AuthenticatorFunc func(*http.Request) error

// Apply implements [Authenticator].
func (f AuthenticatorFunc) Apply(r *http.Request) error { return f(r) }

// BasicAuth authenticates with HTTP Basic auth using a Jira account email
// and an API token. This is the access mode for
// https://{site}.atlassian.net. The credential is encoded once at
// construction.
func BasicAuth(email, apiToken string) Authenticator {
	cred := "Basic " + base64.StdEncoding.EncodeToString([]byte(email+":"+apiToken))
	return AuthenticatorFunc(func(r *http.Request) error {
		r.Header.Set("Authorization", cred)
		return nil
	})
}

// BearerToken authenticates with an OAuth 2.0 (3LO) bearer access token.
// This is the access mode for https://api.atlassian.com/ex/jira/{cloudId}.
// The caller is responsible for obtaining and refreshing the token; the
// authenticator only attaches it.
func BearerToken(accessToken string) Authenticator {
	cred := "Bearer " + accessToken
	return AuthenticatorFunc(func(r *http.Request) error {
		r.Header.Set("Authorization", cred)
		return nil
	})
}

// TokenSource returns a currently-valid OAuth 2.0 access token, refreshing
// it as needed. It is called once per request (and per retry attempt) with
// the request's context, so it should cache the token and refresh only near
// expiry. It must be safe for concurrent use.
type TokenSource func(ctx context.Context) (string, error)

// BearerTokenSource authenticates with an OAuth 2.0 (3LO) bearer token
// pulled from src on every request, so a refreshing source keeps requests
// authenticated without rebuilding the client. A source error fails the
// request before it is sent.
func BearerTokenSource(src TokenSource) Authenticator {
	return AuthenticatorFunc(func(r *http.Request) error {
		tok, err := src(r.Context())
		if err != nil {
			return err
		}
		r.Header.Set("Authorization", "Bearer "+tok)
		return nil
	})
}

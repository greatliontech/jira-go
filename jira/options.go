package jira

import (
	"net/http"

	"github.com/greatliontech/jira-go/internal/transport"
)

// Option configures a [Client] built by New. Construct options with the
// helpers in this package (SiteBaseURL, CloudBaseURL, BasicAuth, OAuth2,
// WithHTTPClient, ...); a Client needs exactly one base-URL option and
// exactly one auth option.
type Option func(*transport.Config)

// SiteBaseURL targets https://{site}.atlassian.net, the base URL for API
// token (Basic auth) access. site is the subdomain only, e.g.
// "your-domain" for https://your-domain.atlassian.net.
func SiteBaseURL(site string) Option {
	return func(c *transport.Config) { c.BaseURL = "https://" + site + ".atlassian.net" }
}

// CloudBaseURL targets https://api.atlassian.com/ex/jira/{cloudID}, the
// base URL for OAuth 2.0 (3LO) access. The cloud id identifies the Jira
// site and is resolved out of band (e.g. via
// https://api.atlassian.com/oauth/token/accessible-resources).
func CloudBaseURL(cloudID string) Option {
	return func(c *transport.Config) { c.BaseURL = "https://api.atlassian.com/ex/jira/" + cloudID }
}

// BaseURL sets the base URL verbatim — an escape hatch for proxies,
// Jira Data Center, or test servers. Generated request paths
// ("/rest/api/3/...") are appended to it, preserving any path prefix.
func BaseURL(raw string) Option {
	return func(c *transport.Config) { c.BaseURL = raw }
}

// WithHTTPClient sets the *http.Client used for requests. The default is
// a client with a 30s timeout.
func WithHTTPClient(h *http.Client) Option {
	return func(c *transport.Config) { c.HTTPClient = h }
}

// WithUserAgent overrides the User-Agent header (default "jira-go").
func WithUserAgent(ua string) Option {
	return func(c *transport.Config) { c.UserAgent = ua }
}

// WithMaxResponseBytes caps the bytes buffered from a JSON or buffered-raw
// response. Zero uses the default (16 MiB); a negative value disables the
// cap. Streaming downloads are never capped.
func WithMaxResponseBytes(n int64) Option {
	return func(c *transport.Config) { c.MaxResponseBytes = n }
}

// WithRetryPolicy installs a retry policy (see [RetryPolicy]). With no
// policy (the default), requests are never retried.
func WithRetryPolicy(p RetryPolicy) Option {
	return func(c *transport.Config) { c.RetryPolicy = p }
}

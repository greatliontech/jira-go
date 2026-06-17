// Package transport implements the HTTP transport the generated Jira
// client uses. It applies an Authenticator to outgoing requests, encodes
// JSON bodies, decodes JSON responses, and turns non-2xx responses into
// [core.APIError].
package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/greatliontech/jira-go/internal/core"
)

const defaultUserAgent = "jira-go"

// DefaultMaxResponseBytes caps the response body the transport buffers on
// the JSON and buffered-raw paths. Large enough for the biggest
// legitimate Jira JSON response (max-page list endpoints) while
// preventing a broken or hostile server from forcing the caller to OOM.
// Streaming downloads ([Transport.DoStream]) are not subject to this cap.
const DefaultMaxResponseBytes int64 = 16 << 20 // 16 MiB

// DefaultHTTPTimeout is the per-request timeout applied when the caller
// supplies no *http.Client. http.DefaultClient has no timeout, which is
// hostile to anything past a small script.
const DefaultHTTPTimeout = 30 * time.Second

// Transport carries the per-client HTTP configuration: base URL, the auth
// scheme to apply, and the *http.Client to dispatch on. A zero Transport
// is not usable; construct via [New].
type Transport struct {
	baseURL          string // validated, trailing slash trimmed
	httpc            *http.Client
	auth             core.Authenticator
	userAgent        string
	maxResponseBytes int64
	retry            core.RetryPolicy
}

// Config configures a [Transport]. BaseURL and Auth are required.
type Config struct {
	// BaseURL is the origin (Basic auth: https://{site}.atlassian.net) or
	// origin plus cloud-id prefix (OAuth2: https://api.atlassian.com/ex/jira/{cloudId}).
	// Generated request paths ("/rest/api/3/...") are appended to it; any
	// path prefix BaseURL carries is preserved (see [Transport.resolve]).
	BaseURL    string
	HTTPClient *http.Client
	Auth       core.Authenticator
	UserAgent  string

	// MaxResponseBytes caps the bytes buffered from a response body on the
	// JSON and DoRaw paths. Zero uses DefaultMaxResponseBytes. A negative
	// value disables the cap.
	MaxResponseBytes int64

	// RetryPolicy, when non-nil, drives transport-level retries. It is
	// consulted after every transport error and every non-2xx response;
	// ctx cancellation overrides any requested delay. Request bodies are
	// buffered in memory before the first attempt so retries can replay
	// them.
	RetryPolicy core.RetryPolicy
}

// New builds a Transport from cfg.
func New(cfg Config) (*Transport, error) {
	if cfg.BaseURL == "" {
		return nil, errors.New("transport: BaseURL is required")
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("transport: parse BaseURL: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("transport: BaseURL %q must be an absolute URL", cfg.BaseURL)
	}
	if cfg.Auth == nil {
		return nil, errors.New("transport: Auth is required")
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: DefaultHTTPTimeout}
	}
	// Don't auto-follow redirects: a REST API legitimately redirects only on
	// async 303s (surfaced via DoLocation), and silently following one can
	// replay the Authorization header to another origin. Respect a policy the
	// caller set on their own client.
	if hc.CheckRedirect == nil {
		hc.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	ua := cfg.UserAgent
	if ua == "" {
		ua = defaultUserAgent
	}
	maxBytes := cfg.MaxResponseBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	return &Transport{
		baseURL:          strings.TrimRight(cfg.BaseURL, "/"),
		httpc:            hc,
		auth:             cfg.Auth,
		userAgent:        ua,
		maxResponseBytes: maxBytes,
		retry:            cfg.RetryPolicy,
	}, nil
}

// resolve joins an API path onto the base URL.
//
// Generated paths are absolute ("/rest/api/3/..."). The base URL may
// itself carry a path prefix — the OAuth2 cloud base is
// https://api.atlassian.com/ex/jira/{cloudId} — which MUST be preserved.
// url.ResolveReference would drop it (an absolute-path reference replaces
// the whole base path), so the join is a string concatenation of the
// trimmed base and the path. path already carries any query string.
func (t *Transport) resolve(path string) string {
	if path == "" {
		return t.baseURL
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return t.baseURL + path
}

// Do performs a JSON request against path (joined onto the base URL).
//
//   - body, when non-nil, is JSON-encoded as the request body.
//   - dst, when non-nil, receives the JSON-decoded response.
//   - On a 2xx response with a nil dst, or an empty body (204), the body
//     is drained and discarded.
//   - On a non-2xx response, the returned error is *[core.APIError].
func (t *Transport) Do(ctx context.Context, method, path string, body, dst any) error {
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("jira: encode %s %s body: %w", method, path, err)
		}
	}
	resp, err := t.dispatch(ctx, func() (*http.Request, error) {
		var reader io.Reader
		var contentType string
		if encoded != nil {
			reader = bytes.NewReader(encoded)
			contentType = "application/json"
		}
		return t.newRequest(ctx, method, path, reader, contentType, "application/json", nil)
	})
	if err != nil {
		return fmt.Errorf("jira: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return t.decodeError(resp)
	}
	if dst == nil {
		_, _ = io.Copy(io.Discard, t.limit(resp.Body))
		return nil
	}
	raw, err := io.ReadAll(t.limit(resp.Body))
	if err != nil {
		return fmt.Errorf("jira: read %s %s: %w", method, path, err)
	}
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("jira: decode %s %s: %w", method, path, err)
	}
	return nil
}

// RawRequest describes a request whose body is not plain application/json
// and/or whose response is not JSON. At most one of JSONBody and RawBody
// may be set.
//
//   - JSONBody is JSON-encoded; ContentType overrides the default
//     application/json (e.g. application/json-patch+json).
//   - RawBody is sent verbatim and requires ContentType (multipart bodies,
//     text/plain, etc.).
//   - Accept overrides the default application/json.
//   - Headers are merged into the request after auth/UA but cannot
//     override Content-Type, Accept, Authorization, or User-Agent.
type RawRequest struct {
	JSONBody    any
	RawBody     io.Reader
	ContentType string
	Accept      string
	Headers     http.Header
}

// DoRaw performs a request that may carry a non-JSON body and returns the
// 2xx response body buffered as []byte (capped at MaxResponseBytes) along
// with the response headers. Callers that expect a JSON response decode
// the bytes themselves. Non-2xx responses are *[core.APIError].
func (t *Transport) DoRaw(ctx context.Context, method, path string, r RawRequest) ([]byte, http.Header, error) {
	build, err := t.rawBuilder(ctx, method, path, r)
	if err != nil {
		return nil, nil, err
	}
	resp, err := t.dispatch(ctx, build)
	if err != nil {
		return nil, nil, fmt.Errorf("jira: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, t.decodeError(resp)
	}
	out, err := io.ReadAll(t.limit(resp.Body))
	if err != nil {
		return nil, nil, fmt.Errorf("jira: read %s %s: %w", method, path, err)
	}
	return out, resp.Header, nil
}

// DoStream is like DoRaw but returns the 2xx response body as an
// io.ReadCloser instead of buffering it, and applies no size cap. Used
// for binary downloads (avatars, attachment content) that may exceed
// MaxResponseBytes. The caller must Close the returned reader. Non-2xx
// responses are *[core.APIError] (and the body is closed before return).
func (t *Transport) DoStream(ctx context.Context, method, path string, r RawRequest) (io.ReadCloser, http.Header, error) {
	build, err := t.rawBuilder(ctx, method, path, r)
	if err != nil {
		return nil, nil, err
	}
	resp, err := t.dispatch(ctx, build)
	if err != nil {
		return nil, nil, fmt.Errorf("jira: %s %s: %w", method, path, err)
	}
	// Attachment/avatar downloads default to redirect=true: Jira answers 303
	// with a Location pointing at a pre-signed media-CDN URL that carries the
	// bytes. Since the client does not auto-follow redirects, follow it here
	// with an auth-less GET — the URL is self-authorizing and our
	// Authorization must not be replayed to the media host.
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := resp.Header.Get("Location")
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if loc == "" {
			return nil, nil, fmt.Errorf("jira: %s %s: redirect with no Location", method, path)
		}
		return t.followStream(ctx, loc)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, nil, t.decodeError(resp)
	}
	return resp.Body, resp.Header, nil
}

// followStream issues an auth-less GET to a redirect target (a pre-signed
// media URL) and returns its body as a stream. Redirects from the media host
// are followed normally; no Authorization is attached.
func (t *Transport) followStream(ctx context.Context, loc string) (io.ReadCloser, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, loc, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("jira: build redirect request: %w", err)
	}
	req.Header.Set("User-Agent", t.userAgent)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("jira: follow download redirect: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, nil, t.decodeError(resp)
	}
	return resp.Body, resp.Header, nil
}

// DoLocation performs a request whose success is a 3xx redirect (Jira's
// async-task pattern) and returns the Location header rather than following
// it. A 2xx or 3xx status is success; 4xx/5xx are *[core.APIError]. The
// response body is drained and discarded.
func (t *Transport) DoLocation(ctx context.Context, method, path string, r RawRequest) (string, http.Header, error) {
	build, err := t.rawBuilder(ctx, method, path, r)
	if err != nil {
		return "", nil, err
	}
	resp, err := t.dispatch(ctx, build)
	if err != nil {
		return "", nil, fmt.Errorf("jira: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", nil, t.decodeError(resp)
	}
	_, _ = io.Copy(io.Discard, t.limit(resp.Body))
	return resp.Header.Get("Location"), resp.Header, nil
}

// rawBuilder validates r, materialises any io.Reader body into memory (so
// retries can replay it), and returns a closure dispatch calls once per
// attempt.
func (t *Transport) rawBuilder(ctx context.Context, method, path string, r RawRequest) (func() (*http.Request, error), error) {
	if r.JSONBody != nil && r.RawBody != nil {
		return nil, errors.New("jira: RawRequest has both JSONBody and RawBody set")
	}
	contentType := r.ContentType
	// newBody yields the request body for a single attempt (nil when there
	// is no body). JSON bodies — always small — and raw bodies under a
	// retry policy are buffered so a retry can replay them. A raw body with
	// no retry policy is streamed straight through: dispatch issues exactly
	// one attempt, so a large attachment upload is never held in memory.
	var newBody func() io.Reader
	switch {
	case r.JSONBody != nil:
		buf, err := json.Marshal(r.JSONBody)
		if err != nil {
			return nil, fmt.Errorf("jira: encode %s %s body: %w", method, path, err)
		}
		if contentType == "" {
			contentType = "application/json"
		}
		newBody = func() io.Reader { return bytes.NewReader(buf) }
	case r.RawBody != nil:
		if contentType == "" {
			return nil, errors.New("jira: RawBody set without ContentType")
		}
		if t.retry != nil {
			buf, err := io.ReadAll(r.RawBody)
			if err != nil {
				return nil, fmt.Errorf("jira: buffer raw body: %w", err)
			}
			newBody = func() io.Reader { return bytes.NewReader(buf) }
		} else {
			body := r.RawBody
			newBody = func() io.Reader { return body }
		}
	}
	accept := r.Accept
	if accept == "" {
		accept = "application/json"
	}
	// Defensive copy of caller headers; drop the ones the transport owns.
	var headers http.Header
	if len(r.Headers) > 0 {
		headers = make(http.Header, len(r.Headers))
		for k, vs := range r.Headers {
			switch http.CanonicalHeaderKey(k) {
			case "Content-Type", "Accept", "Authorization", "User-Agent":
				continue
			}
			headers[http.CanonicalHeaderKey(k)] = append([]string(nil), vs...)
		}
	}
	return func() (*http.Request, error) {
		var reader io.Reader
		if newBody != nil {
			reader = newBody()
		}
		return t.newRequest(ctx, method, path, reader, contentType, accept, headers)
	}, nil
}

func (t *Transport) newRequest(ctx context.Context, method, path string, body io.Reader, contentType, accept string, headers http.Header) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, t.resolve(path), body)
	if err != nil {
		return nil, fmt.Errorf("jira: build request: %w", err)
	}
	for k, vs := range headers {
		req.Header[k] = append([]string(nil), vs...)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("User-Agent", t.userAgent)
	if err := t.auth.Apply(req); err != nil {
		return nil, fmt.Errorf("jira: apply auth: %w", err)
	}
	return req, nil
}

// dispatch issues a single HTTP request, optionally replaying it via the
// configured RetryPolicy. build recreates the request on every attempt —
// required because request bodies are single-use readers and because the
// Authenticator may refresh credentials between tries. The caller closes
// the returned response's body.
func (t *Transport) dispatch(ctx context.Context, build func() (*http.Request, error)) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		// Bail before each attempt if the caller cancelled — covers the
		// zero-delay retry path, which loops without sleeping.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := build()
		if err != nil {
			return nil, err
		}
		resp, err := t.httpc.Do(req)
		if t.retry == nil {
			return resp, err
		}
		delay, retry := t.retry.Next(attempt+1, resp, err)
		if !retry {
			return resp, err
		}
		if resp != nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if delay == 0 {
				if hint := parseRetryAfter(resp.Header.Get("Retry-After")); hint > 0 {
					delay = hint
				}
			}
		}
		if delay <= 0 {
			continue
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func (t *Transport) limit(r io.Reader) io.Reader {
	if t.maxResponseBytes <= 0 {
		return r
	}
	return &io.LimitedReader{R: r, N: t.maxResponseBytes}
}

func (t *Transport) decodeError(resp *http.Response) error {
	body, _ := io.ReadAll(t.limit(resp.Body))
	apiErr := &core.APIError{
		StatusCode: resp.StatusCode,
		Body:       body,
		RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After")),
	}
	if resp.Request != nil {
		apiErr.Method = resp.Request.Method
		if resp.Request.URL != nil {
			apiErr.URL = resp.Request.URL.String()
		}
	}
	if len(body) > 0 {
		var ec struct {
			ErrorMessages []string          `json:"errorMessages"`
			Errors        map[string]string `json:"errors"`
		}
		if err := json.Unmarshal(body, &ec); err == nil {
			apiErr.ErrorMessages = ec.ErrorMessages
			apiErr.Errors = ec.Errors
		}
	}
	return apiErr
}

// parseRetryAfter interprets RFC 7231's Retry-After header, which may be
// a delta-seconds integer or an HTTP-date. Jira documents the value in
// seconds. Returns zero on empty or malformed input.
func parseRetryAfter(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if when, err := http.ParseTime(raw); err == nil {
		if d := time.Until(when); d > 0 {
			return d
		}
	}
	return 0
}

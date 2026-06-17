package transport

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/greatliontech/jira-go/internal/core"
)

type countingRoundTripper struct {
	n   atomic.Int32
	err error
}

func (c *countingRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	c.n.Add(1)
	return nil, c.err
}

func stubAuth() core.Authenticator {
	return core.AuthenticatorFunc(func(r *http.Request) error {
		r.Header.Set("Authorization", "Bearer test")
		return nil
	})
}

func newTestTransport(t *testing.T, baseURL string, cfg ...func(*Config)) *Transport {
	t.Helper()
	c := Config{BaseURL: baseURL, Auth: stubAuth()}
	for _, f := range cfg {
		f(&c)
	}
	tr, err := New(c)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return tr
}

func TestNewValidation(t *testing.T) {
	if _, err := New(Config{Auth: stubAuth()}); err == nil {
		t.Error("New without BaseURL should error")
	}
	if _, err := New(Config{BaseURL: "https://x.atlassian.net"}); err == nil {
		t.Error("New without Auth should error")
	}
	if _, err := New(Config{BaseURL: "not-absolute", Auth: stubAuth()}); err == nil {
		t.Error("New with a non-absolute BaseURL should error")
	}
}

func TestResolvePreservesBasePathPrefix(t *testing.T) {
	// The OAuth2 cloud base carries a path prefix that must survive the
	// join — url.ResolveReference would drop it.
	cloud := newTestTransport(t, "https://api.atlassian.com/ex/jira/cloud123")
	if got := cloud.resolve("/rest/api/3/myself"); got != "https://api.atlassian.com/ex/jira/cloud123/rest/api/3/myself" {
		t.Errorf("cloud resolve = %q", got)
	}
	// A trailing slash on the base must not double up.
	cloud2 := newTestTransport(t, "https://api.atlassian.com/ex/jira/cloud123/")
	if got := cloud2.resolve("/rest/api/3/myself"); got != "https://api.atlassian.com/ex/jira/cloud123/rest/api/3/myself" {
		t.Errorf("cloud (trailing slash) resolve = %q", got)
	}
	site := newTestTransport(t, "https://your-domain.atlassian.net")
	if got := site.resolve("/rest/api/3/myself"); got != "https://your-domain.atlassian.net/rest/api/3/myself" {
		t.Errorf("site resolve = %q", got)
	}
	// A path with a query string is preserved verbatim.
	if got := site.resolve("/rest/api/3/search?jql=x&maxResults=1"); got != "https://your-domain.atlassian.net/rest/api/3/search?jql=x&maxResults=1" {
		t.Errorf("query resolve = %q", got)
	}
}

func TestDoJSONRoundTrip(t *testing.T) {
	var gotPath, gotAuth, gotUA, gotAccept, gotCT string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotUA = r.Header.Get("User-Agent")
		gotAccept = r.Header.Get("Accept")
		gotCT = r.Header.Get("Content-Type")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"key":"PROJ-1"}`)
	}))
	defer ts.Close()

	// Cloud-style base with a path prefix, exercised end-to-end.
	tr := newTestTransport(t, ts.URL+"/ex/jira/abc")
	var out struct {
		Key string `json:"key"`
	}
	body := map[string]string{"summary": "hi"}
	if err := tr.Do(context.Background(), http.MethodPost, "/rest/api/3/issue", body, &out); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if out.Key != "PROJ-1" {
		t.Errorf("decoded key = %q", out.Key)
	}
	if gotPath != "/ex/jira/abc/rest/api/3/issue" {
		t.Errorf("server saw path %q, want the base prefix preserved", gotPath)
	}
	if gotAuth != "Bearer test" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotUA != "jira-go" {
		t.Errorf("User-Agent = %q", gotUA)
	}
	if gotAccept != "application/json" || gotCT != "application/json" {
		t.Errorf("Accept=%q Content-Type=%q", gotAccept, gotCT)
	}
}

func TestDoNoContent(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ts.Close()
	tr := newTestTransport(t, ts.URL)
	// nil dst, 204: no error, nothing decoded.
	if err := tr.Do(context.Background(), http.MethodDelete, "/rest/api/3/issue/X", nil, nil); err != nil {
		t.Fatalf("Do 204: %v", err)
	}
}

func TestDoErrorDecodesErrorCollection(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"errorMessages":["Bad request"],"errors":{"summary":"required"}}`)
	}))
	defer ts.Close()
	tr := newTestTransport(t, ts.URL)
	err := tr.Do(context.Background(), http.MethodPost, "/rest/api/3/issue", map[string]int{"a": 1}, nil)
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error is not *APIError: %v", err)
	}
	if apiErr.StatusCode != 400 {
		t.Errorf("StatusCode = %d", apiErr.StatusCode)
	}
	if len(apiErr.ErrorMessages) != 1 || apiErr.ErrorMessages[0] != "Bad request" {
		t.Errorf("ErrorMessages = %v", apiErr.ErrorMessages)
	}
	if apiErr.Errors["summary"] != "required" {
		t.Errorf("Errors = %v", apiErr.Errors)
	}
	if apiErr.RetryAfter != 5*time.Second {
		t.Errorf("RetryAfter = %v, want 5s", apiErr.RetryAfter)
	}
	if apiErr.Method != http.MethodPost || !strings.HasSuffix(apiErr.URL, "/rest/api/3/issue") {
		t.Errorf("Method/URL = %q %q", apiErr.Method, apiErr.URL)
	}
}

func TestDoRaw(t *testing.T) {
	var gotCT, gotXSRF string
	var gotBody []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
		gotXSRF = r.Header.Get("X-Atlassian-Token")
		gotBody, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `[{"id":"10000"}]`)
	}))
	defer ts.Close()
	tr := newTestTransport(t, ts.URL)
	out, _, err := tr.DoRaw(context.Background(), http.MethodPost, "/rest/api/3/issue/X/attachments", RawRequest{
		RawBody:     strings.NewReader("filedata"),
		ContentType: "multipart/form-data; boundary=zzz",
		Headers:     http.Header{"X-Atlassian-Token": {"no-check"}},
	})
	if err != nil {
		t.Fatalf("DoRaw: %v", err)
	}
	if string(out) != `[{"id":"10000"}]` {
		t.Errorf("response = %s", out)
	}
	if gotCT != "multipart/form-data; boundary=zzz" {
		t.Errorf("Content-Type = %q", gotCT)
	}
	if gotXSRF != "no-check" {
		t.Errorf("X-Atlassian-Token = %q", gotXSRF)
	}
	if string(gotBody) != "filedata" {
		t.Errorf("body = %q", gotBody)
	}
}

func TestDoRawRejectsHeaderOverrides(t *testing.T) {
	var gotCT string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
	}))
	defer ts.Close()
	tr := newTestTransport(t, ts.URL)
	// A caller header trying to override Content-Type must be ignored.
	_, _, err := tr.DoRaw(context.Background(), http.MethodPost, "/x", RawRequest{
		JSONBody: map[string]int{"a": 1},
		Headers:  http.Header{"Content-Type": {"text/evil"}},
	})
	if err != nil {
		t.Fatalf("DoRaw: %v", err)
	}
	if gotCT != "application/json" {
		t.Errorf("Content-Type = %q, want application/json (override ignored)", gotCT)
	}
}

func TestDoStreamUncapped(t *testing.T) {
	const n = 1 << 20 // 1 MiB
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(make([]byte, n))
	}))
	defer ts.Close()
	// Cap buffered reads at 100 bytes; the stream must NOT be capped.
	tr := newTestTransport(t, ts.URL, func(c *Config) { c.MaxResponseBytes = 100 })
	rc, hdr, err := tr.DoStream(context.Background(), http.MethodGet, "/rest/api/3/avatar", RawRequest{Accept: "image/png"})
	if err != nil {
		t.Fatalf("DoStream: %v", err)
	}
	defer rc.Close()
	if ct := hdr.Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q", ct)
	}
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != n {
		t.Errorf("streamed %d bytes, want %d (stream must not be capped)", len(got), n)
	}
}

func TestRetryPolicyRetries(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer ts.Close()
	policy := core.RetryPolicyFunc(func(attempt int, resp *http.Response, err error) (time.Duration, bool) {
		return 0, resp != nil && resp.StatusCode == http.StatusServiceUnavailable && attempt < 3
	})
	tr := newTestTransport(t, ts.URL, func(c *Config) { c.RetryPolicy = policy })
	var out struct {
		OK bool `json:"ok"`
	}
	if err := tr.Do(context.Background(), http.MethodGet, "/rest/api/3/myself", nil, &out); err != nil {
		t.Fatalf("Do with retry: %v", err)
	}
	if !out.OK {
		t.Error("expected ok:true after retry")
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("server hit %d times, want 2 (one 503 + one success)", n)
	}
}

func TestDoRawReplaysBodyOnRetry(t *testing.T) {
	// With a retry policy installed, a RawBody must be buffered so the
	// retried attempt re-sends it (it would otherwise be a drained reader).
	var calls atomic.Int32
	var lastBody []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastBody, _ = io.ReadAll(r.Body)
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer ts.Close()
	policy := core.RetryPolicyFunc(func(attempt int, resp *http.Response, err error) (time.Duration, bool) {
		return 0, resp != nil && resp.StatusCode == http.StatusServiceUnavailable && attempt < 3
	})
	tr := newTestTransport(t, ts.URL, func(c *Config) { c.RetryPolicy = policy })
	out, _, err := tr.DoRaw(context.Background(), http.MethodPut, "/x", RawRequest{
		RawBody:     strings.NewReader("payload"),
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("DoRaw with retry: %v", err)
	}
	if string(out) != "ok" {
		t.Errorf("response = %q", out)
	}
	if calls.Load() != 2 {
		t.Errorf("server hit %d times, want 2", calls.Load())
	}
	if string(lastBody) != "payload" {
		t.Errorf("retried body = %q, want payload (must be replayed)", lastBody)
	}
}

func TestParseRetryAfterHTTPDate(t *testing.T) {
	// Delta-seconds form.
	if got := parseRetryAfter("3"); got != 3*time.Second {
		t.Errorf("parseRetryAfter(\"3\") = %v, want 3s", got)
	}
	// HTTP-date form, ~2 minutes out.
	future := time.Now().Add(2 * time.Minute).UTC().Format(http.TimeFormat)
	got := parseRetryAfter(future)
	if got <= 0 || got > 2*time.Minute+time.Second {
		t.Errorf("parseRetryAfter(date) = %v, want ~2m", got)
	}
	// Malformed and empty → zero.
	if parseRetryAfter("garbage") != 0 || parseRetryAfter("") != 0 {
		t.Error("malformed/empty Retry-After should be 0")
	}
}

func TestDispatchHonorsCancelledContext(t *testing.T) {
	// A retry policy that would retry many times, paired with a cancelled
	// context, must bail before issuing any request (the zero-delay retry
	// path loops without sleeping).
	rt := &countingRoundTripper{err: errors.New("boom")}
	always := core.RetryPolicyFunc(func(attempt int, resp *http.Response, err error) (time.Duration, bool) {
		return 0, attempt < 50
	})
	tr := newTestTransport(t, "https://x.atlassian.net", func(c *Config) {
		c.HTTPClient = &http.Client{Transport: rt}
		c.RetryPolicy = always
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := tr.Do(ctx, http.MethodGet, "/rest/api/3/myself", nil, nil); err == nil {
		t.Fatal("want an error for a cancelled context")
	}
	if n := rt.n.Load(); n != 0 {
		t.Errorf("RoundTripper called %d times; cancelled ctx must short-circuit before any request", n)
	}
}

func TestDoRawBothBodiesError(t *testing.T) {
	tr := newTestTransport(t, "https://x.atlassian.net")
	_, _, err := tr.DoRaw(context.Background(), http.MethodPost, "/x", RawRequest{
		JSONBody: 1,
		RawBody:  strings.NewReader("y"),
	})
	if err == nil {
		t.Fatal("DoRaw with both JSONBody and RawBody should error")
	}
}

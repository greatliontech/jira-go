package jira

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/greatliontech/jira-go/internal/transport"
)

func apply(opts ...Option) transport.Config {
	var c transport.Config
	for _, o := range opts {
		o(&c)
	}
	return c
}

func TestBaseURLOptions(t *testing.T) {
	if c := apply(SiteBaseURL("your-domain")); c.BaseURL != "https://your-domain.atlassian.net" {
		t.Errorf("SiteBaseURL → %q", c.BaseURL)
	}
	if c := apply(CloudBaseURL("cloud-123")); c.BaseURL != "https://api.atlassian.com/ex/jira/cloud-123" {
		t.Errorf("CloudBaseURL → %q", c.BaseURL)
	}
	if c := apply(BaseURL("http://localhost:8080")); c.BaseURL != "http://localhost:8080" {
		t.Errorf("BaseURL → %q", c.BaseURL)
	}
}

func TestMiscOptions(t *testing.T) {
	hc := &http.Client{}
	c := apply(WithHTTPClient(hc), WithUserAgent("my-app/1.0"), WithMaxResponseBytes(42))
	if c.HTTPClient != hc {
		t.Error("WithHTTPClient not applied")
	}
	if c.UserAgent != "my-app/1.0" {
		t.Errorf("WithUserAgent → %q", c.UserAgent)
	}
	if c.MaxResponseBytes != 42 {
		t.Errorf("WithMaxResponseBytes → %d", c.MaxResponseBytes)
	}
}

func TestAuthOptions(t *testing.T) {
	cases := []struct {
		name string
		opt  Option
		want string
	}{
		{"basic", BasicAuth("you@example.com", "tok"), "Basic " + base64.StdEncoding.EncodeToString([]byte("you@example.com:tok"))},
		{"oauth2", OAuth2("access-tok"), "Bearer access-tok"},
		{"custom", WithAuth(Authenticator(stubAuth{})), "Custom xyz"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := apply(tc.opt)
			if c.Auth == nil {
				t.Fatal("auth option did not set Auth")
			}
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if err := c.Auth.Apply(req); err != nil {
				t.Fatal(err)
			}
			if got := req.Header.Get("Authorization"); got != tc.want {
				t.Errorf("Authorization = %q, want %q", got, tc.want)
			}
		})
	}
}

type stubAuth struct{}

func (stubAuth) Apply(r *http.Request) error {
	r.Header.Set("Authorization", "Custom xyz")
	return nil
}

func TestRetryPolicyOption(t *testing.T) {
	var p RetryPolicy = RetryPolicyFunc(func(int, *http.Response, error) (time.Duration, bool) {
		return 0, false
	})
	c := apply(WithRetryPolicy(p))
	if c.RetryPolicy == nil {
		t.Error("WithRetryPolicy not applied")
	}
}

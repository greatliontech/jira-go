package jira

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// TestOAuth2SourceRefresh verifies the token source is consulted per request,
// so a rotating (refreshing) source keeps each request current.
func TestOAuth2SourceRefresh(t *testing.T) {
	var seen []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"key":"K-1"}`)
	}))
	defer ts.Close()

	var n int
	src := func(ctx context.Context) (string, error) {
		n++
		return "tok" + strconv.Itoa(n), nil
	}
	c, _ := New(BaseURL(ts.URL), OAuth2Source(src))
	for i := 0; i < 2; i++ {
		if _, err := c.Issues.GetIssue(context.Background(), "K-1", nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 2 || seen[0] != "Bearer tok1" || seen[1] != "Bearer tok2" {
		t.Errorf("authorization headers = %v, want rotating Bearer tokens", seen)
	}
}

// TestOAuth2SourceError verifies a token-source error fails the request
// before it is sent.
func TestOAuth2SourceError(t *testing.T) {
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer ts.Close()

	sentinel := errors.New("refresh failed")
	src := func(ctx context.Context) (string, error) { return "", sentinel }
	c, _ := New(BaseURL(ts.URL), OAuth2Source(src))
	_, err := c.Issues.GetIssue(context.Background(), "K-1", nil)
	if !errors.Is(err, sentinel) {
		t.Errorf("err = %v, want wrapped %v", err, sentinel)
	}
	if hits != 0 {
		t.Errorf("request was sent despite token-source failure (%d hits)", hits)
	}
}

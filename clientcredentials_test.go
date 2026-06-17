package jira

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestClientCredentials exercises the 2LO grant end-to-end: the token endpoint
// receives a client_credentials POST with the id/secret, the minted bearer
// token is attached to the API call, and the token is cached across requests.
func TestClientCredentials(t *testing.T) {
	var tokenHits int
	var gotGrant, gotID, gotSecret string
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenHits++
		_ = r.ParseForm()
		gotGrant = r.Form.Get("grant_type")
		gotID = r.Form.Get("client_id")
		gotSecret = r.Form.Get("client_secret")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"sa-token","expires_in":3600,"token_type":"Bearer"}`)
	}))
	defer tokenSrv.Close()

	var gotAuth string
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"key":"K-1"}`)
	}))
	defer apiSrv.Close()

	c, err := New(
		BaseURL(apiSrv.URL),
		ClientCredentials("my-id", "my-secret", ClientCredentialsTokenURL(tokenSrv.URL)),
	)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := c.Issues.GetIssue(context.Background(), "K-1", nil); err != nil {
			t.Fatalf("GetIssue: %v", err)
		}
	}
	if gotAuth != "Bearer sa-token" {
		t.Errorf("API Authorization = %q, want Bearer sa-token", gotAuth)
	}
	if gotGrant != "client_credentials" || gotID != "my-id" || gotSecret != "my-secret" {
		t.Errorf("token request: grant=%q id=%q secret=%q", gotGrant, gotID, gotSecret)
	}
	if tokenHits != 1 {
		t.Errorf("token endpoint hit %d times, want 1 (token should be cached)", tokenHits)
	}
}

// TestClientCredentialsTokenError verifies a token-endpoint failure surfaces
// as a request error without sending the API call.
func TestClientCredentialsTokenError(t *testing.T) {
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
	}))
	defer tokenSrv.Close()
	var apiHits int
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiHits++
	}))
	defer apiSrv.Close()

	c, _ := New(BaseURL(apiSrv.URL), ClientCredentials("id", "bad", ClientCredentialsTokenURL(tokenSrv.URL)))
	if _, err := c.Issues.GetIssue(context.Background(), "K-1", nil); err == nil {
		t.Error("expected an error when the token endpoint rejects the grant")
	}
	if apiHits != 0 {
		t.Errorf("API was called despite token failure (%d hits)", apiHits)
	}
}

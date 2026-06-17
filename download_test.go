package jira

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestAttachmentDownloadFollowsRedirect verifies that a binary download whose
// success is a 303 to a pre-signed media URL is followed (so the caller gets
// the bytes) but WITHOUT replaying Authorization to the media host.
func TestAttachmentDownloadFollowsRedirect(t *testing.T) {
	var cdnAuth string
	var cdnHit bool
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnHit = true
		cdnAuth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, "FILEBYTES")
	}))
	defer cdn.Close()

	jiraSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", cdn.URL+"/media/abc")
		w.WriteHeader(http.StatusSeeOther)
	}))
	defer jiraSrv.Close()

	c, _ := New(BaseURL(jiraSrv.URL), BasicAuth("you@example.com", "tok"))
	rc, err := c.IssueAttachments.GetAttachmentContent(context.Background(), "10000", nil)
	if err != nil {
		t.Fatalf("GetAttachmentContent: %v", err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	if string(b) != "FILEBYTES" {
		t.Errorf("downloaded %q, want FILEBYTES", b)
	}
	if !cdnHit {
		t.Error("the 303 redirect to the media host was not followed")
	}
	if cdnAuth != "" {
		t.Errorf("Authorization leaked to the media host: %q", cdnAuth)
	}
}

// TestAttachmentDownloadDirect verifies the redirect=false path (Jira streams
// the bytes inline with 200) still works.
func TestAttachmentDownloadDirect(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "INLINEBYTES")
	}))
	defer ts.Close()
	c, _ := New(BaseURL(ts.URL), BasicAuth("e", "t"))
	rc, err := c.IssueAttachments.GetAttachmentContent(context.Background(), "10000", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	if string(b) != "INLINEBYTES" {
		t.Errorf("downloaded %q", b)
	}
}

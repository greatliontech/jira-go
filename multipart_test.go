package jira

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestMultipartFileUpload verifies a file-part multipart body: the "file"
// part name, filename, content, and the XSRF opt-out header.
func TestMultipartFileUpload(t *testing.T) {
	var gotName, gotContent, gotToken, gotCT string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("X-Atlassian-Token")
		gotCT = r.Header.Get("Content-Type")
		f, fh, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile(file): %v", err)
		} else {
			gotName = fh.Filename
			b, _ := io.ReadAll(f)
			gotContent = string(b)
		}
		_, _ = io.WriteString(w, `[{"id":"10000","filename":"report.txt"}]`)
	}))
	defer ts.Close()

	c, _ := New(BaseURL(ts.URL), BasicAuth("e", "t"))
	atts, err := c.IssueAttachments.AddAttachment(context.Background(), "PROJ-1",
		FileUpload{Name: "report.txt", Content: strings.NewReader("hello world")})
	if err != nil {
		t.Fatalf("AddAttachment: %v", err)
	}
	if len(atts) != 1 || atts[0].ID != "10000" {
		t.Errorf("attachments = %+v", atts)
	}
	if gotName != "report.txt" || gotContent != "hello world" {
		t.Errorf("file part name=%q content=%q", gotName, gotContent)
	}
	if gotToken != "no-check" {
		t.Errorf("X-Atlassian-Token = %q", gotToken)
	}
	if !strings.HasPrefix(gotCT, "multipart/form-data; boundary=") {
		t.Errorf("Content-Type = %q", gotCT)
	}
}

// TestMultipartFormFields verifies a field-part multipart body: repeated
// "columns" form values.
func TestMultipartFormFields(t *testing.T) {
	var gotColumns []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("ParseMultipartForm: %v", err)
		}
		gotColumns = r.MultipartForm.Value["columns"]
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ts.Close()

	c, _ := New(BaseURL(ts.URL), BasicAuth("e", "t"))
	if err := c.IssueNavigatorSettings.SetIssueNavigatorDefaultColumns(context.Background(), "summary", "status", "assignee"); err != nil {
		t.Fatalf("SetIssueNavigatorDefaultColumns: %v", err)
	}
	want := []string{"summary", "status", "assignee"}
	if len(gotColumns) != len(want) {
		t.Fatalf("columns = %v, want %v", gotColumns, want)
	}
	for i := range want {
		if gotColumns[i] != want[i] {
			t.Errorf("columns[%d] = %q, want %q", i, gotColumns[i], want[i])
		}
	}
}

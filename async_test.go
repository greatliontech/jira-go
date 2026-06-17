package jira

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAsyncTaskID(t *testing.T) {
	cases := map[string]string{
		"https://x.atlassian.net/rest/api/3/task/10010": "10010",
		"/rest/api/3/task/42/":                          "42",
		"https://x/task/7?foo=bar":                      "7",
		"":                                              "",
		"abc":                                           "abc",
	}
	for loc, want := range cases {
		if got := (AsyncTask{Location: loc}).TaskID(); got != want {
			t.Errorf("TaskID(%q) = %q, want %q", loc, got, want)
		}
	}
}

// TestAsyncOperation verifies a 3xx async op returns the Location as a
// pollable *AsyncTask and that the client does NOT follow the redirect.
func TestAsyncOperation(t *testing.T) {
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Location", "https://other.example/rest/api/3/task/10010")
		w.WriteHeader(http.StatusSeeOther)
	}))
	defer ts.Close()

	c, _ := New(BaseURL(ts.URL), BasicAuth("e", "t"))
	task, err := c.IssueFields.DeleteCustomField(context.Background(), "customfield_10000")
	if err != nil {
		t.Fatalf("DeleteCustomField: %v", err)
	}
	if task.Location != "https://other.example/rest/api/3/task/10010" {
		t.Errorf("Location = %q", task.Location)
	}
	if task.TaskID() != "10010" {
		t.Errorf("TaskID = %q", task.TaskID())
	}
	if hits != 1 {
		t.Errorf("server hit %d times — the 303 redirect was followed", hits)
	}
}

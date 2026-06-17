package jira

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestFieldValue(t *testing.T) {
	// Decode a realistic issue the way the transport does (into map[string]any).
	const raw = `{"key":"PROJ-1","fields":{
		"summary":"Hello",
		"status":{"id":"3","name":"In Progress"},
		"assignee":{"accountId":"5b10","displayName":"Jane"},
		"labels":["a","b"],
		"customfield_10016":5,
		"duedate":null
	}}`
	var issue IssueBean
	if err := json.Unmarshal([]byte(raw), &issue); err != nil {
		t.Fatal(err)
	}

	if s, err := FieldValue[string](issue.Fields, "summary"); err != nil || s != "Hello" {
		t.Errorf("summary = %q, %v", s, err)
	}
	st, err := FieldValue[StatusDetails](issue.Fields, "status")
	if err != nil || st.ID != "3" || st.Name != "In Progress" {
		t.Errorf("status = %+v, %v", st, err)
	}
	who, err := FieldValue[UserDetails](issue.Fields, "assignee")
	if err != nil || who.AccountID != "5b10" || who.DisplayName != "Jane" {
		t.Errorf("assignee = %+v, %v", who, err)
	}
	labels, err := FieldValue[[]string](issue.Fields, "labels")
	if err != nil || len(labels) != 2 || labels[0] != "a" {
		t.Errorf("labels = %v, %v", labels, err)
	}
	pts, err := FieldValue[float64](issue.Fields, "customfield_10016")
	if err != nil || pts != 5 {
		t.Errorf("points = %v, %v", pts, err)
	}

	// Absent key.
	if _, err := FieldValue[string](issue.Fields, "nope"); !errors.Is(err, ErrFieldAbsent) {
		t.Errorf("absent: want ErrFieldAbsent, got %v", err)
	}
	// JSON null is treated as absent.
	if _, err := FieldValue[Date](issue.Fields, "duedate"); !errors.Is(err, ErrFieldAbsent) {
		t.Errorf("null: want ErrFieldAbsent, got %v", err)
	}
	// Type mismatch is a decode error, not ErrFieldAbsent.
	if _, err := FieldValue[string](issue.Fields, "status"); err == nil || errors.Is(err, ErrFieldAbsent) {
		t.Errorf("type mismatch: want decode error, got %v", err)
	}
	// Nil map is safe.
	if _, err := FieldValue[string](nil, "x"); !errors.Is(err, ErrFieldAbsent) {
		t.Errorf("nil map: want ErrFieldAbsent, got %v", err)
	}
}

func TestFieldRefs(t *testing.T) {
	cases := []struct {
		got  map[string]any
		want string
	}{
		{ByID("3"), `{"id":"3"}`},
		{ByKey("PROJ"), `{"key":"PROJ"}`},
		{ByName("Task"), `{"name":"Task"}`},
		{ByAccountID("5b10"), `{"accountId":"5b10"}`},
	}
	for _, c := range cases {
		b, _ := json.Marshal(c.got)
		if string(b) != c.want {
			t.Errorf("got %s, want %s", b, c.want)
		}
	}

	// They drop into a Fields map and marshal as a request would.
	body, _ := json.Marshal(IssueUpdateDetails{Fields: map[string]any{
		"project":  ByKey("PROJ"),
		"assignee": ByAccountID("5b10"),
	}})
	if !contains(string(body), `"key":"PROJ"`) || !contains(string(body), `"accountId":"5b10"`) {
		t.Errorf("request body = %s", body)
	}
}

func TestPtr(t *testing.T) {
	if b := Ptr(false); b == nil || *b != false {
		t.Error("Ptr(false)")
	}
	if s := Ptr("x"); s == nil || *s != "x" {
		t.Error(`Ptr("x")`)
	}
	// Usable directly for an optional *bool param.
	p := &GetIssueParams{FailFast: Ptr(true)}
	if p.FailFast == nil || *p.FailFast != true {
		t.Error("Ptr as optional param")
	}
}

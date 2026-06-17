package fields

import (
	"encoding/json"
	"reflect"
	"testing"
)

type timeTracking struct {
	Original  string `jira:"originalEstimate,omitempty"`
	Remaining string `jira:"remainingEstimate,omitempty"`
}

type issue struct {
	Summary   string         `jira:"summary"`
	Project   string         `jira:"project,key"`
	IssueType string         `jira:"issuetype,name"`
	Assignee  string         `jira:"assignee,accountId"`
	Labels    []string       `jira:"labels"`
	FixVers   []string       `jira:"fixVersions,name"`
	Points    float64        `jira:"customfield_10016"`
	Time      timeTracking   `jira:"timetracking"`
	Raw       map[string]any `jira:"description"` // whole-value passthrough (e.g. ADF)
	Ignored   string         // untagged → skipped
	Skip      string         `jira:"-"`
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMarshal(t *testing.T) {
	got, err := Marshal(issue{
		Summary: "Hi", Project: "PROJ", IssueType: "Task", Assignee: "5b10",
		Labels: []string{"a", "b"}, FixVers: []string{"1.0", "1.1"}, Points: 5,
		Time:    timeTracking{Original: "2d"}, // Remaining omitempty → dropped
		Raw:     map[string]any{"type": "doc"},
		Ignored: "x", Skip: "y",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"assignee":{"accountId":"5b10"},"customfield_10016":5,` +
		`"description":{"type":"doc"},"fixVersions":[{"name":"1.0"},{"name":"1.1"}],` +
		`"issuetype":{"name":"Task"},"labels":["a","b"],"project":{"key":"PROJ"},` +
		`"summary":"Hi","timetracking":{"originalEstimate":"2d"}}`
	if g := mustJSON(t, got); g != want {
		t.Errorf("\n got: %s\nwant: %s", g, want)
	}
}

func TestUnmarshalReadShapes(t *testing.T) {
	const raw = `{
		"summary":"Hi",
		"project":{"id":"10000","key":"PROJ","name":"Proj"},
		"issuetype":{"id":"3","name":"Task"},
		"assignee":{"accountId":"5b10","displayName":"Jane"},
		"labels":["a","b"],
		"fixVersions":[{"id":"1","name":"1.0"},{"id":"2","name":"1.1"}],
		"customfield_10016":5,
		"timetracking":{"originalEstimate":"2d","remainingEstimate":"1d"},
		"description":{"type":"doc","version":1}
	}`
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	var iss issue
	if err := Unmarshal(m, &iss); err != nil {
		t.Fatal(err)
	}
	want := issue{
		Summary: "Hi", Project: "PROJ", IssueType: "Task", Assignee: "5b10",
		Labels: []string{"a", "b"}, FixVers: []string{"1.0", "1.1"}, Points: 5,
		Time: timeTracking{Original: "2d", Remaining: "1d"},
		Raw:  map[string]any{"type": "doc", "version": float64(1)},
	}
	if !reflect.DeepEqual(iss, want) {
		t.Errorf("\n got: %+v\nwant: %+v", iss, want)
	}
}

func TestRoundTrip(t *testing.T) {
	in := issue{
		Summary: "Hi", Project: "PROJ", IssueType: "Task", Assignee: "5b10",
		Labels: []string{"a"}, FixVers: []string{"1.0"}, Points: 8,
		Time: timeTracking{Original: "2d", Remaining: "1d"},
		Raw:  map[string]any{"k": "v"},
	}
	m, err := Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out issue
	if err := Unmarshal(m, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round-trip mismatch:\n in: %+v\nout: %+v", in, out)
	}
}

type update struct {
	Summary  Optional[string] `jira:"summary"`
	Assignee Optional[string] `jira:"assignee,accountId"`
	Priority Optional[string] `jira:"priority,id"`
}

func TestOptionalMarshal(t *testing.T) {
	got, err := Marshal(update{
		Summary:  Value("New title"),
		Assignee: Null[string](), // clear
		// Priority unset → omitted
	})
	if err != nil {
		t.Fatal(err)
	}
	if g := mustJSON(t, got); g != `{"assignee":null,"summary":"New title"}` {
		t.Errorf("got %s", g)
	}
	if _, ok := got["priority"]; ok {
		t.Error("unset Optional should be omitted")
	}
}

func TestOptionalUnmarshal(t *testing.T) {
	var u update
	if err := Unmarshal(map[string]any{
		"summary":  "X",
		"assignee": map[string]any{"accountId": "5b10"},
		// priority absent
	}, &u); err != nil {
		t.Fatal(err)
	}
	if v, ok := u.Summary.Get(); !ok || v != "X" {
		t.Errorf("summary = %q, %v", v, ok)
	}
	if v, ok := u.Assignee.Get(); !ok || v != "5b10" { // unwrapped from {accountId}
		t.Errorf("assignee = %q, %v", v, ok)
	}
	if u.Priority.IsSet() {
		t.Error("absent priority should be unset")
	}

	// Explicit null is recorded distinctly from unset.
	var u2 update
	if err := Unmarshal(map[string]any{"assignee": nil}, &u2); err != nil {
		t.Fatal(err)
	}
	if !u2.Assignee.IsNull() {
		t.Error("assignee should be null")
	}
	if _, ok := u2.Assignee.Get(); ok {
		t.Error("null Get() should be (zero,false)")
	}
}

type worklogEntry struct {
	Comment string `jira:"comment"`
	Seconds int    `jira:"timeSpentSeconds"`
}

type withSlice struct {
	Items []worklogEntry `jira:"items"`
}

func TestSliceOfNestedStruct(t *testing.T) {
	in := withSlice{Items: []worklogEntry{
		{Comment: "a", Seconds: 60},
		{Comment: "b", Seconds: 120},
	}}
	m, err := Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"items":[{"comment":"a","timeSpentSeconds":60},{"comment":"b","timeSpentSeconds":120}]}`
	if g := mustJSON(t, m); g != want {
		t.Errorf("\n got: %s\nwant: %s", g, want)
	}
	var out withSlice
	if err := Unmarshal(m, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round-trip:\n in: %+v\nout: %+v", in, out)
	}
}

type withRemain struct {
	Summary string         `jira:"summary"`
	Points  float64        `jira:"customfield_10016,omitempty"`
	Rest    map[string]any `jira:",remain"`
}

func TestRemainUnmarshal(t *testing.T) {
	m := map[string]any{
		"summary":           "Hi",
		"customfield_10016": float64(5),
		"customfield_99999": "extra",
		"labels":            []any{"a", "b"},
	}
	var w withRemain
	if err := Unmarshal(m, &w); err != nil {
		t.Fatal(err)
	}
	if w.Summary != "Hi" || w.Points != 5 {
		t.Errorf("declared = %q, %v", w.Summary, w.Points)
	}
	if len(w.Rest) != 2 || w.Rest["customfield_99999"] != "extra" {
		t.Errorf("remain = %v", w.Rest)
	}
	if _, ok := w.Rest["summary"]; ok {
		t.Error("declared field leaked into remain")
	}
}

func TestRemainMarshal(t *testing.T) {
	out, err := Marshal(withRemain{
		Summary: "Hi",
		Rest:    map[string]any{"customfield_99999": "x", "summary": "should-not-win"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out["summary"] != "Hi" { // declared wins over the remain entry
		t.Errorf("summary = %v, want declared to win", out["summary"])
	}
	if out["customfield_99999"] != "x" {
		t.Errorf("remain entry missing: %v", out)
	}
}

func TestRemainRoundTrip(t *testing.T) {
	m := map[string]any{"summary": "Hi", "customfield_99999": "x", "other": float64(3)}
	var w withRemain
	if err := Unmarshal(m, &w); err != nil {
		t.Fatal(err)
	}
	out, err := Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, m) {
		t.Errorf("round-trip:\n got: %v\nwant: %v", out, m)
	}
}

func TestRemainRawMessageElem(t *testing.T) {
	type s struct {
		Summary string                     `jira:"summary"`
		Rest    map[string]json.RawMessage `jira:",remain"`
	}
	var v s
	if err := Unmarshal(map[string]any{
		"summary":           "Hi",
		"customfield_10001": map[string]any{"value": "Opt"},
	}, &v); err != nil {
		t.Fatal(err)
	}
	if string(v.Rest["customfield_10001"]) != `{"value":"Opt"}` {
		t.Errorf("raw remain = %s", v.Rest["customfield_10001"])
	}
}

func TestRemainMultipleError(t *testing.T) {
	type bad struct {
		A map[string]any `jira:",remain"`
		B map[string]any `jira:",remain"`
	}
	if _, err := Marshal(bad{}); err == nil {
		t.Error("Marshal: multiple ,remain should error")
	}
	var b bad
	if err := Unmarshal(map[string]any{}, &b); err == nil {
		t.Error("Unmarshal: multiple ,remain should error")
	}
}

func TestErrors(t *testing.T) {
	if _, err := Marshal(42); err == nil {
		t.Error("Marshal(non-struct) should error")
	}
	var iss issue
	if err := Unmarshal(nil, iss); err == nil { // non-pointer
		t.Error("Unmarshal(non-pointer) should error")
	}
	if err := Unmarshal(nil, &iss); err != nil { // nil map is a no-op
		t.Errorf("Unmarshal(nil map) = %v, want nil", err)
	}
}

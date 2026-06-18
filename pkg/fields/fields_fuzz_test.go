package fields

import (
	"encoding/json"
	"math"
	"testing"
	"unicode/utf8"
)

type fuzzView struct {
	Summary string  `jira:"summary"`
	Points  float64 `jira:"customfield_10016"`
	Project string  `jira:"project,key"`    // wrap key ⇄ {"key": ...}
	Type    string  `jira:"issuetype,name"` // wrap key ⇄ {"name": ...}
}

// FuzzMarshalRoundTrip asserts Marshal→Unmarshal is the identity over scalar
// and wrap-key fields: whatever goes in comes back out unchanged.
func FuzzMarshalRoundTrip(f *testing.F) {
	f.Add("summary", 3.5, "PROJ", "Task")
	f.Add("", 0.0, "", "")
	f.Add("unicode 🚀", -1.5, "KEY", "Bug")
	f.Fuzz(func(t *testing.T, summary string, points float64, project, typ string) {
		for _, s := range []string{summary, project, typ} {
			if !utf8.ValidString(s) {
				t.Skip()
			}
		}
		if math.IsNaN(points) || math.IsInf(points, 0) {
			t.Skip() // not JSON-representable
		}
		in := fuzzView{Summary: summary, Points: points, Project: project, Type: typ}
		m, err := Marshal(in)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var out fuzzView
		if err := Unmarshal(m, &out); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if out != in {
			t.Errorf("round-trip: in=%+v out=%+v (map=%v)", in, out, m)
		}
	})
}

type fuzzRich struct {
	Summary  string           `jira:"summary"`
	Assignee Optional[string] `jira:"assignee,accountId"`
	Rest     map[string]any   `jira:",remain"`
}

// FuzzUnmarshalNoPanic asserts the codec handles any well-formed JSON object
// (right or wrong-typed values, nesting, nulls) with an error or success,
// never a panic.
func FuzzUnmarshalNoPanic(f *testing.F) {
	for _, s := range []string{
		`{"summary":"x"}`, `{"assignee":{"accountId":"a"}}`, `{}`,
		`{"x":[1,2,{"y":null}]}`, `{"summary":123}`, `{"assignee":"wrong"}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil || m == nil {
			t.Skip() // only well-formed JSON objects reach Unmarshal
		}
		var v fuzzRich
		_ = Unmarshal(m, &v) // must not panic; an error is acceptable
	})
}

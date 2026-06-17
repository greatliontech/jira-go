package fields_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	jira "github.com/greatliontech/jira-go"
	"github.com/greatliontech/jira-go/pkg/fields"
)

// TestDatesThroughCodec proves Jira's date/datetime types round-trip through
// the field codec: the per-field JSON round-trip honors jira.DateTime's and
// jira.Date's own wire-format codecs (Jira's no-colon offset, date-only form).
func TestDatesThroughCodec(t *testing.T) {
	type issue struct {
		Created jira.DateTime `jira:"created"`
		Due     jira.Date     `jira:"duedate"`
	}

	// Read: the Jira wire strings in the field map decode into the typed dates.
	const raw = `{"created":"2023-10-15T10:30:00.000+0000","duedate":"2023-12-01"}`
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	var iss issue
	if err := fields.Unmarshal(m, &iss); err != nil {
		t.Fatal(err)
	}
	if got := iss.Created.UTC().Format(time.RFC3339); got != "2023-10-15T10:30:00Z" {
		t.Errorf("created = %s", got)
	}
	if y, mo, d := iss.Due.Date(); y != 2023 || mo != time.December || d != 1 {
		t.Errorf("due = %04d-%02d-%02d", y, mo, d)
	}

	// FieldValue reaches the same result.
	if dt, err := jira.FieldValue[jira.DateTime](m, "created"); err != nil || !dt.Equal(iss.Created.Time) {
		t.Errorf("FieldValue[DateTime] = %v, %v", dt, err)
	}

	// Write: the typed dates marshal back to Jira's wire format.
	out, err := fields.Marshal(iss)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if !strings.Contains(string(b), `"created":"2023-10-15T10:30:00.000+0000"`) ||
		!strings.Contains(string(b), `"duedate":"2023-12-01"`) {
		t.Errorf("marshal = %s", b)
	}
}

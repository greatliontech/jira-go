package jira

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ErrFieldAbsent is returned by [FieldValue] when the key is not present in
// the field map (not requested, or JSON null on the issue).
var ErrFieldAbsent = errors.New("jira: field absent")

// FieldValue decodes a single value out of a dynamic field map —
// IssueBean.Fields, IssueBean.RenderedFields, an entity Properties map, etc. —
// into T. Issue fields are an open object in the API (the set depends on the
// instance's custom fields), so the map is genuinely dynamic; FieldValue gives
// typed access to one value at a time. It works for system and custom fields
// alike — you name the type the field holds:
//
//	summary, _ := jira.FieldValue[string](issue.Fields, "summary")
//	status, _  := jira.FieldValue[jira.StatusDetails](issue.Fields, "status")
//	points, _  := jira.FieldValue[float64](issue.Fields, "customfield_10016")
//
// It returns [ErrFieldAbsent] when key is missing or null, or a decode error
// when the value does not fit T. (The plain name Field is the generated
// field-metadata type, hence FieldValue.)
func FieldValue[T any](fields map[string]any, key string) (T, error) {
	var out T
	v, ok := fields[key]
	if !ok || v == nil {
		return out, ErrFieldAbsent
	}
	// The value arrived as a generic any (map/slice/scalar) from decoding the
	// response; round-trip it through JSON to land it in the concrete T.
	raw, err := json.Marshal(v)
	if err != nil {
		return out, fmt.Errorf("jira: encode field %q: %w", key, err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("jira: decode field %q: %w", key, err)
	}
	return out, nil
}

// ByID is a field reference by id, e.g. {"id":"3"} — the shape Jira expects
// when setting priority, issue type, resolution, and similar fields.
func ByID(id string) map[string]any { return map[string]any{"id": id} }

// ByKey is a field reference by key, e.g. {"key":"PROJ"} — used for project.
func ByKey(key string) map[string]any { return map[string]any{"key": key} }

// ByName is a field reference by name, e.g. {"name":"Task"} — accepted for
// issue type, priority, and similar fields that allow name references.
func ByName(name string) map[string]any { return map[string]any{"name": name} }

// ByAccountID is a user reference by accountId, e.g. {"accountId":"5b10…"} —
// the shape Jira Cloud expects when setting assignee or reporter.
func ByAccountID(accountID string) map[string]any { return map[string]any{"accountId": accountID} }

// Package fields is a struct codec for Jira's dynamic issue-field map
// (IssueBean.Fields, IssueUpdateDetails.Fields, …), which the API types as an
// open map[string]any because the field set is instance-specific. Define a
// struct describing the fields you care about and codec the whole map at once,
// json-style:
//
//	type Issue struct {
//		Summary   string             `jira:"summary"`
//		Project   string             `jira:"project,key"`        // ⇄ {"key":"PROJ"}
//		IssueType string             `jira:"issuetype,name"`     // ⇄ {"name":"Task"}
//		Assignee  string             `jira:"assignee,accountId"` // ⇄ {"accountId":"…"}
//		FixVers   []string           `jira:"fixVersions,name"`   // ⇄ [{"name":"1.0"}, …]
//		Time      TimeTracking       `jira:"timetracking"`       // recurses into nested struct
//		Status    jira.StatusDetails `jira:"status"`             // whole-object passthrough
//		Points    float64            `jira:"customfield_10016"`
//	}
//
//	var iss Issue
//	fields.Unmarshal(issue.Fields, &iss)                  // map → struct
//	m, _ := fields.Marshal(Issue{Summary: "Hi", Project: "PROJ"}) // struct → map
//
// The `jira:"<id>[,<wrapKey>][,omitempty]"` tag mirrors encoding/json. The
// optional wrap key is the sub-field used to reference a value: it wraps the
// scalar (or each slice element) as {wrapKey: v} on Marshal and extracts it on
// Unmarshal. A field whose type is itself a jira-tagged struct recurses; any
// other type is round-tripped whole (so a field's own json codec — DateTime,
// ADF, unions — is honored). Use [Optional] for three-state update values.
//
// A single map field tagged `jira:",remain"` is a catch-all: on Unmarshal it
// receives every key no declared field claimed; on Marshal its entries are
// merged into the output, with declared fields winning any collision. It is a
// capture-all-on-read / set-extra-on-write tool — re-marshaling a struct that
// captured a full issue would send every captured field back, including
// read-only ones, so don't blindly round-trip a read into an update.
//
// Scope: the codec targets the `fields` (set-value) shape. Clearing a field to
// null uses [Optional] (or a raw fields["x"]=nil); incremental edits use the
// separate IssueUpdateDetails.Update map. Deeply irregular shapes fall back to
// a map[string]any field.
package fields

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// tagName is the struct tag key. The package is "fields" but the tag is
// "jira" — it names a Jira field id (e.g. customfield_10016).
const tagName = "jira"

// Marshal converts a struct with `jira:` tags into a field map suitable for
// IssueUpdateDetails.Fields. Untagged and unexported fields are ignored; a
// zero value with the omitempty option is omitted; an [Optional] is omitted
// when unset and written as JSON null when explicitly null.
func Marshal(src any) (map[string]any, error) {
	rv := reflect.ValueOf(src)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return map[string]any{}, nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("fields: Marshal requires a struct, got %s", rv.Kind())
	}
	rt := rv.Type()
	out := map[string]any{}
	var remain reflect.Value
	haveRemain := false
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		if sf.PkgPath != "" { // unexported
			continue
		}
		key, wrapKey, omitempty, isRemain, ok := parseTag(sf)
		if !ok {
			continue
		}
		if isRemain {
			if haveRemain {
				return nil, errors.New("fields: multiple ,remain fields")
			}
			haveRemain, remain = true, rv.Field(i)
			continue
		}
		fv := rv.Field(i)
		if m, ok := fv.Interface().(fieldMarshaler); ok { // Optional[T]
			emit, val := m.marshalState()
			if !emit {
				continue
			}
			if val == nil {
				out[key] = nil
				continue
			}
			enc, err := encodeValue(val, wrapKey)
			if err != nil {
				return nil, fmt.Errorf("fields: %q: %w", key, err)
			}
			out[key] = enc
			continue
		}
		if omitempty && fv.IsZero() {
			continue
		}
		enc, err := encodeValue(fv.Interface(), wrapKey)
		if err != nil {
			return nil, fmt.Errorf("fields: %q: %w", key, err)
		}
		out[key] = enc
	}
	if haveRemain {
		if err := mergeRemain(out, remain); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// mergeRemain merges a ,remain map's entries into out, leaving keys already
// set by a declared field untouched (declared wins).
func mergeRemain(out map[string]any, remain reflect.Value) error {
	if remain.Kind() != reflect.Map || remain.Type().Key().Kind() != reflect.String {
		return fmt.Errorf("fields: ,remain field must be a map[string]T, got %s", remain.Type())
	}
	iter := remain.MapRange()
	for iter.Next() {
		k := iter.Key().String()
		if _, exists := out[k]; exists {
			continue
		}
		out[k] = iter.Value().Interface()
	}
	return nil
}

// Unmarshal decodes a field map into the `jira:`-tagged fields of the struct
// dst points to. A key that is absent or JSON null leaves its field unchanged
// (an [Optional] field records null distinctly).
func Unmarshal(m map[string]any, dst any) error {
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("fields: Unmarshal requires a non-nil pointer to a struct")
	}
	rv = rv.Elem()
	if rv.Kind() != reflect.Struct {
		return fmt.Errorf("fields: Unmarshal requires a pointer to a struct, got pointer to %s", rv.Kind())
	}
	rt := rv.Type()
	claimed := map[string]bool{}
	var remain reflect.Value
	haveRemain := false
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		if sf.PkgPath != "" {
			continue
		}
		key, wrapKey, _, isRemain, ok := parseTag(sf)
		if !ok {
			continue
		}
		if isRemain {
			if haveRemain {
				return errors.New("fields: multiple ,remain fields")
			}
			haveRemain, remain = true, rv.Field(i)
			continue
		}
		claimed[key] = true
		raw, present := m[key]
		fp := rv.Field(i).Addr()
		if u, ok := fp.Interface().(fieldUnmarshaler); ok { // Optional[T]
			if !present {
				continue // leave unset
			}
			isNull := raw == nil
			var b json.RawMessage
			if !isNull {
				val := raw
				if wrapKey != "" {
					val = unwrap(raw, wrapKey)
				}
				bb, err := json.Marshal(val)
				if err != nil {
					return fmt.Errorf("fields: %q: %w", key, err)
				}
				b = bb
			}
			if err := u.unmarshalState(b, isNull); err != nil {
				return fmt.Errorf("fields: %q: %w", key, err)
			}
			continue
		}
		if !present || raw == nil {
			continue
		}
		if err := decodeInto(raw, wrapKey, rv.Field(i)); err != nil {
			return fmt.Errorf("fields: %q: %w", key, err)
		}
	}
	if haveRemain {
		if err := fillRemain(remain, m, claimed); err != nil {
			return err
		}
	}
	return nil
}

// fillRemain collects every map key not claimed by a declared field into the
// ,remain map, decoding each value into the map's element type (a map[string]
// any element is assigned directly).
func fillRemain(remain reflect.Value, m map[string]any, claimed map[string]bool) error {
	rt := remain.Type()
	if rt.Kind() != reflect.Map || rt.Key().Kind() != reflect.String {
		return fmt.Errorf("fields: ,remain field must be a map[string]T, got %s", rt)
	}
	elem := rt.Elem()
	out := reflect.MakeMap(rt)
	for k, v := range m {
		if claimed[k] {
			continue
		}
		if elem.Kind() == reflect.Interface {
			if v == nil {
				out.SetMapIndex(reflect.ValueOf(k), reflect.Zero(elem))
			} else {
				out.SetMapIndex(reflect.ValueOf(k), reflect.ValueOf(v))
			}
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("fields: remain %q: %w", k, err)
		}
		ev := reflect.New(elem)
		if err := json.Unmarshal(b, ev.Interface()); err != nil {
			return fmt.Errorf("fields: remain %q: %w", k, err)
		}
		out.SetMapIndex(reflect.ValueOf(k), ev.Elem())
	}
	remain.Set(out)
	return nil
}

// encodeValue applies the wrap key (or recursion) to a value for Marshal.
func encodeValue(val any, wrapKey string) (any, error) {
	rv := reflect.ValueOf(val)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil, nil
		}
		rv = rv.Elem()
	}
	if wrapKey != "" {
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			arr := make([]any, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				arr[i] = map[string]any{wrapKey: rv.Index(i).Interface()}
			}
			return arr, nil
		}
		return map[string]any{wrapKey: rv.Interface()}, nil
	}
	if rv.Kind() == reflect.Struct && hasTags(rv.Type()) {
		return Marshal(rv.Interface())
	}
	if rv.Kind() == reflect.Slice {
		if et := rv.Type().Elem(); et.Kind() == reflect.Struct && hasTags(et) {
			arr := make([]any, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				sub, err := Marshal(rv.Index(i).Interface())
				if err != nil {
					return nil, err
				}
				arr[i] = sub
			}
			return arr, nil
		}
	}
	return rv.Interface(), nil
}

// decodeInto applies unwrapping or recursion, then round-trips into dst.
func decodeInto(raw any, wrapKey string, dst reflect.Value) error {
	dt := dst.Type()
	for dt.Kind() == reflect.Pointer {
		dt = dt.Elem()
	}
	if wrapKey == "" && dt.Kind() == reflect.Struct && hasTags(dt) {
		obj, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("expected an object for a nested struct, got %T", raw)
		}
		if dst.Kind() == reflect.Pointer {
			if dst.IsNil() {
				dst.Set(reflect.New(dst.Type().Elem()))
			}
			return Unmarshal(obj, dst.Interface())
		}
		return Unmarshal(obj, dst.Addr().Interface())
	}
	if wrapKey == "" && dst.Kind() == reflect.Slice {
		if et := dst.Type().Elem(); et.Kind() == reflect.Struct && hasTags(et) {
			rawArr, ok := raw.([]any)
			if !ok {
				return fmt.Errorf("expected an array for a nested struct slice, got %T", raw)
			}
			out := reflect.MakeSlice(dst.Type(), len(rawArr), len(rawArr))
			for i, e := range rawArr {
				em, ok := e.(map[string]any)
				if !ok {
					return fmt.Errorf("expected an object element, got %T", e)
				}
				if err := Unmarshal(em, out.Index(i).Addr().Interface()); err != nil {
					return err
				}
			}
			dst.Set(out)
			return nil
		}
	}
	val := raw
	if wrapKey != "" {
		val = unwrap(raw, wrapKey)
	}
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst.Addr().Interface())
}

// unwrap extracts wrapKey from an object value, or from each element of an
// array value, leaving anything else untouched.
func unwrap(raw any, wrapKey string) any {
	switch v := raw.(type) {
	case map[string]any:
		return v[wrapKey]
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			if em, ok := e.(map[string]any); ok {
				out[i] = em[wrapKey]
			} else {
				out[i] = e
			}
		}
		return out
	}
	return raw
}

// hasTags reports whether a struct type declares any `jira:` tag, which
// marks it for recursion rather than whole-value round-tripping.
func hasTags(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := 0; i < t.NumField(); i++ {
		if _, ok := t.Field(i).Tag.Lookup(tagName); ok {
			return true
		}
	}
	return false
}

// parseTag splits a `jira:"id[,wrapKey][,omitempty]"` tag. The first option
// that is neither "omitempty" nor "remain" is the wrap key. The "remain"
// option marks a catch-all map field; its id and wrap key are irrelevant.
func parseTag(sf reflect.StructField) (key, wrapKey string, omitempty, remain, ok bool) {
	tag, found := sf.Tag.Lookup(tagName)
	if !found || tag == "-" {
		return "", "", false, false, false
	}
	parts := strings.Split(tag, ",")
	key = parts[0]
	for _, p := range parts[1:] {
		switch {
		case p == "omitempty":
			omitempty = true
		case p == "remain":
			remain = true
		case p == "":
			// ignore
		case wrapKey == "":
			wrapKey = p
		}
	}
	if remain {
		return "", "", false, true, true
	}
	if key == "" {
		return "", "", false, false, false
	}
	return key, wrapKey, omitempty, false, true
}

package fields

import "encoding/json"

// Optional is a three-state value for the field map: unset (the zero value —
// omitted on Marshal), set to a value, or explicitly set to null (clears the
// field on the Jira side). Use it for update structs where you need to tell
// "leave this field alone" apart from "clear this field":
//
//	type Update struct {
//		Summary  fields.Optional[string] `jira:"summary"`
//		Assignee fields.Optional[string] `jira:"assignee,accountId"`
//	}
//	fields.Marshal(Update{
//		Summary:  fields.Value("New title"), // sets summary
//		Assignee: fields.Null[string](),     // clears assignee (unassign)
//		// a zero Optional field is omitted entirely
//	})
type Optional[T any] struct {
	set   bool
	null  bool
	value T
}

// Value returns an Optional set to v.
func Value[T any](v T) Optional[T] { return Optional[T]{set: true, value: v} }

// Null returns an Optional explicitly set to JSON null (clears the field).
func Null[T any]() Optional[T] { return Optional[T]{set: true, null: true} }

// Get returns the value and true when the Optional is set to a (non-null)
// value, or the zero value and false when it is unset or null.
func (o Optional[T]) Get() (T, bool) {
	if !o.set || o.null {
		var zero T
		return zero, false
	}
	return o.value, true
}

// IsSet reports whether the Optional was set at all (to a value or to null).
func (o Optional[T]) IsSet() bool { return o.set }

// IsNull reports whether the Optional was explicitly set to null.
func (o Optional[T]) IsNull() bool { return o.set && o.null }

// marshalState implements fieldMarshaler: emit reports whether to write the
// field at all; a nil val with emit true means an explicit JSON null.
func (o Optional[T]) marshalState() (emit bool, val any) {
	switch {
	case !o.set:
		return false, nil
	case o.null:
		return true, nil
	default:
		return true, o.value
	}
}

// unmarshalState implements fieldUnmarshaler.
func (o *Optional[T]) unmarshalState(raw json.RawMessage, isNull bool) error {
	o.set = true
	if isNull {
		o.null = true
		var zero T
		o.value = zero
		return nil
	}
	o.null = false
	return json.Unmarshal(raw, &o.value)
}

// fieldMarshaler / fieldUnmarshaler are the hooks the codec uses to drive
// three-state values; only Optional implements them (unexported methods).
type fieldMarshaler interface {
	marshalState() (emit bool, val any)
}

type fieldUnmarshaler interface {
	unmarshalState(raw json.RawMessage, isNull bool) error
}

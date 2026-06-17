package ir

import (
	"reflect"
	"testing"
)

func TestGoExpr(t *testing.T) {
	tests := []struct {
		name string
		typ  *Type
		want string
	}{
		{"nil", nil, ""},
		{"named", Named("IssueBean"), "IssueBean"},
		{"prim", Prim("string"), "string"},
		{"pointer", Pointer(Named("IssueBean")), "*IssueBean"},
		{"slice", Slice(Prim("string")), "[]string"},
		{"slice of pointer", Slice(Pointer(Named("Comment"))), "[]*Comment"},
		{"map", Map(Prim("string"), Prim("any")), "map[string]any"},
		{"map to slice", Map(Prim("string"), Slice(Named("Field"))), "map[string][]Field"},
		{"raw", Raw("json.RawMessage", "encoding/json"), "json.RawMessage"},
		{"pointer to slice", Pointer(Slice(Prim("int64"))), "*[]int64"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.typ.GoExpr(); got != tc.want {
				t.Fatalf("GoExpr() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCollectImports(t *testing.T) {
	tests := []struct {
		name string
		typ  *Type
		want []string
	}{
		{"nil", nil, nil},
		{"prim no import", Prim("string"), nil},
		{"prim with import", Prim("time.Time", "time"), []string{"time"}},
		{"raw with import", Raw("json.RawMessage", "encoding/json"), []string{"encoding/json"}},
		{
			"map of time to reader",
			Map(Prim("time.Time", "time"), Prim("io.Reader", "io")),
			[]string{"io", "time"},
		},
		{
			"slice of pointer to prim with import",
			Slice(Pointer(Prim("json.Number", "encoding/json"))),
			[]string{"encoding/json"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			set := map[string]struct{}{}
			tc.typ.CollectImports(set)
			got := SortedImports(set)
			if len(got) == 0 {
				got = nil
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("CollectImports() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestShape(t *testing.T) {
	tests := []struct {
		name string
		typ  *Type
		want Shape
	}{
		{"nil", nil, ShapeOther},
		{"string", Prim("string"), ShapeString},
		{"json.Number", Prim("json.Number", "encoding/json"), ShapeJSONNumber},
		{"int64", Prim("int64"), ShapeInt},
		{"int32", Prim("int32"), ShapeInt},
		{"float64", Prim("float64"), ShapeFloat},
		{"bool", Prim("bool"), ShapeBool},
		{"time", Prim("time.Time", "time"), ShapeTime},
		{"io.Reader", Prim("io.Reader", "io"), ShapeIOReader},
		{"named", Named("Status"), ShapeNamedString},
		{"pointer", Pointer(Prim("string")), ShapePointer},
		{"slice", Slice(Prim("string")), ShapeSlice},
		{"map", Map(Prim("string"), Prim("string")), ShapeMap},
		{"any", Prim("any"), ShapeOther},
		// A byte blob is represented as the single prim "[]byte" (not
		// Slice(byte)); it is ShapeOther and handled specially by emit.
		// Pin the convention so build/emit stay consistent.
		{"byte slice prim", Prim("[]byte"), ShapeOther},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.typ.Shape(); got != tc.want {
				t.Fatalf("Shape() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestClassifiers(t *testing.T) {
	if !Prim("string").IsStringLike() {
		t.Error("string should be string-like")
	}
	if !Named("Status").IsStringLike() {
		t.Error("named should be string-like")
	}
	if !Prim("json.Number", "encoding/json").IsStringLike() {
		t.Error("json.Number should be string-like")
	}
	if Prim("int64").IsStringLike() {
		t.Error("int64 should not be string-like")
	}
	if !Prim("int64").IsNumeric() {
		t.Error("int64 should be numeric")
	}
	if !Prim("json.Number", "encoding/json").IsNumeric() {
		t.Error("json.Number should be numeric")
	}
	if Prim("string").IsNumeric() {
		t.Error("string should not be numeric")
	}
	if !Pointer(Prim("string")).IsPointer() {
		t.Error("pointer should be pointer")
	}
	if got := Pointer(Named("X")).Deref(); !got.IsNamed() || got.Name != "X" {
		t.Errorf("Deref() = %+v, want Named(X)", got)
	}
	if got := Named("X").Deref(); got.Name != "X" {
		t.Errorf("Deref() on non-pointer should be identity, got %+v", got)
	}
}

func TestIsStdlib(t *testing.T) {
	for _, p := range []string{"time", "encoding/json", "net/http", "io"} {
		if !IsStdlib(p) {
			t.Errorf("%q should be stdlib", p)
		}
	}
	for _, p := range []string{
		"github.com/greatliontech/jira-go/internal/transport",
		"github.com/getkin/kin-openapi/openapi3",
	} {
		if IsStdlib(p) {
			t.Errorf("%q should not be stdlib", p)
		}
	}
}

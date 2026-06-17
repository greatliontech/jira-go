package build

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
)

func strSchema(format string) *openapi3.Schema {
	return &openapi3.Schema{Type: &openapi3.Types{"string"}, Format: format}
}

func TestResolveStringType(t *testing.T) {
	cases := []struct {
		format string
		want   string
	}{
		{"", "string"},
		{"date-time", "core.DateTime"},
		{"date", "core.Date"},
		{"binary", "io.Reader"},
		{"byte", "string"},
		{"uuid", "string"},
		{"uri", "string"},
	}
	for _, c := range cases {
		if got := resolveStringType(strSchema(c.format)).GoExpr(); got != c.want {
			t.Errorf("resolveStringType(format=%q) = %q, want %q", c.format, got, c.want)
		}
	}
}

func TestResolveIntegerType(t *testing.T) {
	cases := map[string]string{"": "int", "int32": "int32", "int64": "int64"}
	for format, want := range cases {
		s := &openapi3.Schema{Type: &openapi3.Types{"integer"}, Format: format}
		if got := resolveIntegerType(s).GoExpr(); got != want {
			t.Errorf("resolveIntegerType(format=%q) = %q, want %q", format, got, want)
		}
	}
}

func TestResolveNumberType(t *testing.T) {
	cases := map[string]string{"": "float64", "double": "float64", "float": "float32", "int32": "int32", "int64": "int64"}
	for format, want := range cases {
		s := &openapi3.Schema{Type: &openapi3.Types{"number"}, Format: format}
		if got := resolveNumberType(s).GoExpr(); got != want {
			t.Errorf("resolveNumberType(format=%q) = %q, want %q", format, got, want)
		}
	}
}

func TestWrapNullable(t *testing.T) {
	// any, slice, map, pointer already admit nil; others get a pointer.
	if got := wrapNullable(ir.Prim("any")).GoExpr(); got != "any" {
		t.Errorf("wrapNullable(any) = %q, want any", got)
	}
	if got := wrapNullable(ir.Slice(ir.Prim("string"))).GoExpr(); got != "[]string" {
		t.Errorf("wrapNullable(slice) = %q", got)
	}
	if got := wrapNullable(ir.Prim("string")).GoExpr(); got != "*string" {
		t.Errorf("wrapNullable(string) = %q, want *string", got)
	}
	if got := wrapNullable(ir.Named("X")).GoExpr(); got != "*X" {
		t.Errorf("wrapNullable(named) = %q, want *X", got)
	}
}

func TestMergeAllOf(t *testing.T) {
	a := openapi3.NewSchemaRef("", &openapi3.Schema{
		Type:       &openapi3.Types{"object"},
		Properties: openapi3.Schemas{"a": openapi3.NewSchemaRef("", strSchema(""))},
		Required:   []string{"a"},
	})
	b := openapi3.NewSchemaRef("", &openapi3.Schema{
		Type:       &openapi3.Types{"object"},
		Properties: openapi3.Schemas{"b": openapi3.NewSchemaRef("", strSchema(""))},
		Required:   []string{"b"},
	})
	merged := mergeAllOf(&openapi3.Schema{AllOf: openapi3.SchemaRefs{a, b}})
	if merged == nil {
		t.Fatal("mergeAllOf returned nil")
	}
	if len(merged.Properties) != 2 || merged.Properties["a"] == nil || merged.Properties["b"] == nil {
		t.Errorf("merged properties = %v, want a+b", merged.Properties)
	}
	if len(merged.Required) != 2 {
		t.Errorf("merged required = %v, want [a b]", merged.Required)
	}
}

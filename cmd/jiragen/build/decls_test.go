package build

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
)

func buildSchemas(t *testing.T, schemas openapi3.Schemas) *ir.Spec {
	t.Helper()
	doc := &openapi3.T{
		OpenAPI:    "3.0.1",
		Info:       &openapi3.Info{Title: "t", Version: "1"},
		Components: &openapi3.Components{Schemas: schemas},
	}
	spec, err := FromOpenAPI(doc, Config{Package: "jira"})
	if err != nil {
		t.Fatalf("FromOpenAPI: %v", err)
	}
	return spec
}

func ref(name string) *openapi3.SchemaRef {
	return openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{name}})
}

func TestDeclEnum(t *testing.T) {
	spec := buildSchemas(t, openapi3.Schemas{
		"Status": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type: &openapi3.Types{"string"},
			Enum: []any{"open", "closed"},
		}),
	})
	d := declByName(spec, "Status")
	if d == nil || d.Kind != ir.DeclEnum {
		t.Fatalf("Status = %v", d)
	}
	if len(d.EnumValues) != 2 || d.EnumValues[0].GoName != "StatusOpen" || d.EnumValues[0].Value != "open" {
		t.Errorf("enum values = %+v", d.EnumValues)
	}
}

func TestEnumSymbolicValues(t *testing.T) {
	// JQL-operator style enum: purely symbolic values must yield non-empty,
	// unique const names distinct from the type name (H-1 regression).
	spec := buildSchemas(t, openapi3.Schemas{
		"Op": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type: &openapi3.Types{"string"},
			Enum: []any{"=", "!=", ">", "<", ">=", "<=", "~", "~=", "in"},
		}),
	})
	d := declByName(spec, "Op")
	if d == nil || d.Kind != ir.DeclEnum {
		t.Fatalf("Op = %v", d)
	}
	seen := map[string]bool{}
	for _, ev := range d.EnumValues {
		if ev.GoName == "" {
			t.Errorf("empty const name for value %q", ev.Value)
		}
		if ev.GoName == "Op" {
			t.Errorf("const name collides with type name for value %q", ev.Value)
		}
		if seen[ev.GoName] {
			t.Errorf("duplicate const name %q", ev.GoName)
		}
		seen[ev.GoName] = true
	}
	// Spot-check a couple of mappings.
	want := map[string]string{"=": "OpEq", "!=": "OpNotEq", ">=": "OpGtEq"}
	for _, ev := range d.EnumValues {
		if exp, ok := want[ev.Value.(string)]; ok && ev.GoName != exp {
			t.Errorf("value %q → %q, want %q", ev.Value, ev.GoName, exp)
		}
	}
}

func TestEnumNegativeInt(t *testing.T) {
	spec := buildSchemas(t, openapi3.Schemas{
		"Code": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type: &openapi3.Types{"integer"},
			Enum: []any{int64(-1), int64(0), int64(2)},
		}),
	})
	d := declByName(spec, "Code")
	if d == nil {
		t.Fatal("Code missing")
	}
	if d.EnumValues[0].GoName != "CodeNeg1" {
		t.Errorf("negative int const = %q, want CodeNeg1", d.EnumValues[0].GoName)
	}
}

func TestDeclStructFieldsAndConstraints(t *testing.T) {
	spec := buildSchemas(t, openapi3.Schemas{
		"Thing": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type:     &openapi3.Types{"object"},
			Required: []string{"id"},
			Properties: openapi3.Schemas{
				"id":   ref("string"),
				"name": openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"string"}, ReadOnly: true}),
			},
		}),
	})
	d := declByName(spec, "Thing")
	if d == nil || d.Kind != ir.DeclStruct {
		t.Fatalf("Thing = %v", d)
	}
	id := fieldByJSON(d, "id")
	if id == nil || !id.Required || id.GoName != "ID" {
		t.Errorf("id field = %+v", id)
	}
	name := fieldByJSON(d, "name")
	if name == nil || name.Required || !name.ReadOnly {
		t.Errorf("name field = %+v", name)
	}
}

func TestNilFieldBecomesAnyNotDropped(t *testing.T) {
	// A property the resolver can't type (here an array with no items) must
	// be carried as any, never silently dropped (I-COVER, M-1 regression).
	spec := buildSchemas(t, openapi3.Schemas{
		"Holder": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type: &openapi3.Types{"object"},
			Properties: openapi3.Schemas{
				"tags": openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"array"}}),
			},
		}),
	})
	d := declByName(spec, "Holder")
	f := fieldByJSON(d, "tags")
	if f == nil {
		t.Fatal("tags field was dropped")
	}
	if f.Type.GoExpr() != "any" {
		t.Errorf("tags type = %q, want any", f.Type.GoExpr())
	}
}

func TestDeclPrimitiveAlias(t *testing.T) {
	// A bare-primitive top-level schema → type alias (the path real Jira
	// schemas never hit).
	spec := buildSchemas(t, openapi3.Schemas{
		"Tag": openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"string"}, Pattern: "^[a-z]+$"}),
	})
	d := declByName(spec, "Tag")
	if d == nil || d.Kind != ir.DeclAlias || d.AliasTarget.GoExpr() != "string" {
		t.Fatalf("Tag alias = %v", d)
	}
}

func TestDeclMapAlias(t *testing.T) {
	tru := true
	spec := buildSchemas(t, openapi3.Schemas{
		"Labels": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type:                 &openapi3.Types{"object"},
			AdditionalProperties: openapi3.AdditionalProperties{Has: &tru},
		}),
	})
	d := declByName(spec, "Labels")
	if d == nil || d.Kind != ir.DeclAlias || d.AliasTarget.GoExpr() != "map[string]any" {
		t.Fatalf("Labels alias = %v", d)
	}
}

func TestDeclFreeFormAny(t *testing.T) {
	// A typeless schema → alias to any (ADF-style free-form).
	spec := buildSchemas(t, openapi3.Schemas{
		"AnyValue": openapi3.NewSchemaRef("", &openapi3.Schema{Description: "free form"}),
	})
	d := declByName(spec, "AnyValue")
	if d == nil || d.Kind != ir.DeclAlias || d.AliasTarget.GoExpr() != "any" {
		t.Fatalf("AnyValue alias = %v", d)
	}
}

func TestExtraMapCatchAll(t *testing.T) {
	// properties + additionalProperties → struct with an ExtraMap value type.
	spec := buildSchemas(t, openapi3.Schemas{
		"Mixed": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type:                 &openapi3.Types{"object"},
			Properties:           openapi3.Schemas{"a": ref("string")},
			AdditionalProperties: openapi3.AdditionalProperties{Schema: ref("string")},
		}),
	})
	d := declByName(spec, "Mixed")
	if d == nil || d.Kind != ir.DeclStruct {
		t.Fatalf("Mixed = %v", d)
	}
	if fieldByJSON(d, "a") == nil {
		t.Error("fixed property 'a' missing")
	}
	if d.ExtraMap == nil || d.ExtraMap.GoExpr() != "string" {
		t.Errorf("ExtraMap = %v, want string value type", d.ExtraMap)
	}
}

func TestConditionalRequiredAnyOf(t *testing.T) {
	mk := func(req ...string) *openapi3.SchemaRef {
		return openapi3.NewSchemaRef("", &openapi3.Schema{Required: req})
	}
	spec := buildSchemas(t, openapi3.Schemas{
		"Cond": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type:       &openapi3.Types{"object"},
			Properties: openapi3.Schemas{"a": ref("string"), "b": ref("string")},
			AnyOf:      openapi3.SchemaRefs{mk("a"), mk("b")},
		}),
	})
	d := declByName(spec, "Cond")
	if d == nil || len(d.AnyOfRequiredGroups) != 2 {
		t.Fatalf("Cond AnyOfRequiredGroups = %v", d.AnyOfRequiredGroups)
	}
	if d.AnyOfRequiredGroups[0][0] != "a" || d.AnyOfRequiredGroups[1][0] != "b" {
		t.Errorf("groups = %v, want [[a] [b]]", d.AnyOfRequiredGroups)
	}
}

func TestSelfReferenceViaAllOfRef(t *testing.T) {
	// Reproduces the NotificationEvent shape: a property that is
	// allOf:[{$ref: self}] must become *Self, not recurse forever.
	spec := buildSchemas(t, openapi3.Schemas{
		"Node": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type: &openapi3.Types{"object"},
			Properties: openapi3.Schemas{
				"child": openapi3.NewSchemaRef("", &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{openapi3.NewSchemaRef("#/components/schemas/Node", nil)},
				}),
			},
		}),
	})
	d := declByName(spec, "Node")
	if d == nil {
		t.Fatal("Node missing")
	}
	child := fieldByJSON(d, "child")
	if child == nil || child.Type.GoExpr() != "*Node" {
		t.Fatalf("child field = %v, want *Node", child)
	}
}

func TestSingleAllOfRefIsReference(t *testing.T) {
	// allOf:[{$ref: Other}] with no own content resolves to the named
	// reference, not a flattened copy.
	spec := buildSchemas(t, openapi3.Schemas{
		"Other": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type:       &openapi3.Types{"object"},
			Properties: openapi3.Schemas{"x": ref("string")},
		}),
		"Wrapper": openapi3.NewSchemaRef("", &openapi3.Schema{
			Type: &openapi3.Types{"object"},
			Properties: openapi3.Schemas{
				"o": openapi3.NewSchemaRef("", &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{openapi3.NewSchemaRef("#/components/schemas/Other", nil)},
				}),
			},
		}),
	})
	d := declByName(spec, "Wrapper")
	o := fieldByJSON(d, "o")
	// A reference to a different schema resolves to the named type; the
	// optional-struct pointer wrapping is a later (lower) pass.
	if o == nil || o.Type.GoExpr() != "Other" {
		t.Fatalf("o field = %v, want Other", o)
	}
}

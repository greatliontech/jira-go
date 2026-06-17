package build

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
)

func TestWireTaggedUnionReal(t *testing.T) {
	spec := buildVendored(t)
	d := declByName(spec, "CustomFieldContextDefaultValue")
	if d == nil || d.Kind != ir.DeclInterface {
		t.Fatalf("CustomFieldContextDefaultValue = %v", d)
	}
	if d.Discriminator == nil || d.Discriminator.PropertyName != "type" {
		t.Errorf("discriminator = %v, want propertyName=type", d.Discriminator)
	}
	if d.MarkerMethod != "isCustomFieldContextDefaultValue" {
		t.Errorf("marker = %q", d.MarkerMethod)
	}
	if len(d.Variants) < 2 {
		t.Errorf("variants = %d", len(d.Variants))
	}
	for _, v := range d.Variants {
		if v.Tag == "" || v.GoName == "" {
			t.Errorf("bad variant %+v", v)
		}
	}
}

func TestUntaggedUnionReal(t *testing.T) {
	spec := buildVendored(t)
	d := declByName(spec, "JQLQueryClauseOperand")
	if d == nil || d.Kind != ir.DeclInterface {
		t.Fatalf("JQLQueryClauseOperand = %v", d)
	}
	if d.Discriminator != nil {
		t.Errorf("untagged union should have no discriminator")
	}
	// Untagged variants must carry a required-field probe.
	for _, v := range d.Variants {
		if len(v.RequiredProbe) == 0 {
			t.Errorf("variant %s has no required probe", v.GoName)
		}
	}
}

func TestUnionInterfacesExist(t *testing.T) {
	spec := buildVendored(t)
	n := 0
	for _, d := range spec.Decls {
		if d.Kind == ir.DeclInterface {
			n++
		}
	}
	if n < 3 {
		t.Errorf("only %d union interfaces", n)
	}
}

// --- synthetic classification ---

func obj(props openapi3.Schemas, required ...string) *openapi3.SchemaRef {
	return openapi3.NewSchemaRef("", &openapi3.Schema{
		Type:       &openapi3.Types{"object"},
		Properties: props,
		Required:   required,
	})
}

func TestWireTaggedDiscriminator(t *testing.T) {
	disc := openapi3.NewSchemaRef("", &openapi3.Schema{
		Discriminator: &openapi3.Discriminator{
			PropertyName: "type",
			Mapping: openapi3.StringMap[openapi3.MappingRef]{
				"cat": {Ref: "#/components/schemas/Cat"},
				"dog": {Ref: "#/components/schemas/Dog"},
			},
		},
	})
	spec := buildSchemas(t, openapi3.Schemas{
		"Animal": disc,
		"Cat":    obj(openapi3.Schemas{"meow": ref("string")}),
		"Dog":    obj(openapi3.Schemas{"bark": ref("string")}),
	})
	d := declByName(spec, "Animal")
	if d == nil || d.Kind != ir.DeclInterface || d.Discriminator == nil {
		t.Fatalf("Animal = %v", d)
	}
	if len(d.Variants) != 2 {
		t.Errorf("variants = %d", len(d.Variants))
	}
}

func TestEditorialDiscriminatorFlattens(t *testing.T) {
	// A discriminator with a mapping but no propertyName is an editorial
	// grouping → flattened struct, every field optional.
	disc := openapi3.NewSchemaRef("", &openapi3.Schema{
		Discriminator: &openapi3.Discriminator{
			Mapping: openapi3.StringMap[openapi3.MappingRef]{
				"a": {Ref: "#/components/schemas/A"},
				"b": {Ref: "#/components/schemas/B"},
			},
		},
	})
	spec := buildSchemas(t, openapi3.Schemas{
		"Grp": disc,
		"A":   obj(openapi3.Schemas{"x": ref("string")}, "x"),
		"B":   obj(openapi3.Schemas{"y": ref("string")}, "y"),
	})
	d := declByName(spec, "Grp")
	if d == nil || d.Kind != ir.DeclStruct {
		t.Fatalf("Grp = %v, want flattened struct", d)
	}
	if fieldByJSON(d, "x") == nil || fieldByJSON(d, "y") == nil {
		t.Errorf("flattened struct missing merged fields: %+v", d.Fields)
	}
	for _, f := range d.Fields {
		if f.Required {
			t.Errorf("flattened field %s should be optional", f.JSONName)
		}
	}
}

func TestUntaggedDisjointProbes(t *testing.T) {
	oneOf := openapi3.NewSchemaRef("", &openapi3.Schema{
		OneOf: openapi3.SchemaRefs{
			openapi3.NewSchemaRef("#/components/schemas/A", nil),
			openapi3.NewSchemaRef("#/components/schemas/B", nil),
		},
	})
	spec := buildSchemas(t, openapi3.Schemas{
		"U": oneOf,
		"A": obj(openapi3.Schemas{"x": ref("string")}, "x"),
		"B": obj(openapi3.Schemas{"y": ref("string")}, "y"),
	})
	d := declByName(spec, "U")
	if d == nil || d.Kind != ir.DeclInterface {
		t.Fatalf("U = %v, want interface", d)
	}
	for _, v := range d.Variants {
		if len(v.RequiredProbe) == 0 {
			t.Errorf("variant %s missing probe", v.GoName)
		}
	}
}

func TestUntaggedNonDisjointFlattens(t *testing.T) {
	// Both variants share the same required field → no disjoint probe →
	// flatten to a struct.
	oneOf := openapi3.NewSchemaRef("", &openapi3.Schema{
		OneOf: openapi3.SchemaRefs{
			openapi3.NewSchemaRef("#/components/schemas/A", nil),
			openapi3.NewSchemaRef("#/components/schemas/B", nil),
		},
	})
	spec := buildSchemas(t, openapi3.Schemas{
		"U": oneOf,
		"A": obj(openapi3.Schemas{"id": ref("string")}, "id"),
		"B": obj(openapi3.Schemas{"id": ref("string")}, "id"),
	})
	d := declByName(spec, "U")
	if d == nil || d.Kind != ir.DeclStruct {
		t.Fatalf("U = %v, want flattened struct (non-disjoint probes)", d)
	}
}

package loader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// vendoredSpec is the repo-root vendored document relative to this
// package directory (cmd/jiragen/loader).
const vendoredSpec = "../../../specs/jira-platform.json"

func TestLoadVendoredSpec(t *testing.T) {
	doc, err := Load(vendoredSpec)
	if err != nil {
		t.Fatalf("Load(%s): %v", vendoredSpec, err)
	}
	if doc.OpenAPI == "" {
		t.Error("empty openapi version")
	}
	if doc.Paths == nil || doc.Paths.Len() == 0 {
		t.Fatal("no paths loaded")
	}
	if doc.Components == nil || len(doc.Components.Schemas) == 0 {
		t.Fatal("no component schemas loaded")
	}
	// Every $ref in the vendored document must resolve (I-REF).
	if missing := findUnresolvedRefs(doc); len(missing) > 0 {
		t.Fatalf("vendored spec has unresolved refs: %v", missing)
	}
}

func TestFindUnresolvedRefs(t *testing.T) {
	doc := &openapi3.T{
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Bad":     &openapi3.SchemaRef{Ref: "#/components/schemas/Missing", Value: nil},
				"AlsoBad": &openapi3.SchemaRef{Ref: "#/components/schemas/Gone", Value: nil},
				"Good":    openapi3.NewSchemaRef("", &openapi3.Schema{}),
			},
		},
	}
	// A dangling parameter ref on an operation must also be caught.
	doc.Paths = openapi3.NewPaths()
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Parameters: openapi3.Parameters{
				&openapi3.ParameterRef{Ref: "#/components/parameters/NoSuchParam", Value: nil},
			},
		},
	})

	got := findUnresolvedRefs(doc)
	want := map[string]bool{
		"#/components/schemas/Missing":        true,
		"#/components/schemas/Gone":           true,
		"#/components/parameters/NoSuchParam": true,
	}
	if len(got) != len(want) {
		t.Fatalf("findUnresolvedRefs() = %v, want keys %v", got, want)
	}
	for _, g := range got {
		if !want[g] {
			t.Errorf("unexpected unresolved ref reported: %q", g)
		}
	}
	// Result must be sorted (determinism).
	for i := 1; i < len(got); i++ {
		if got[i-1] > got[i] {
			t.Errorf("findUnresolvedRefs() not sorted: %v", got)
		}
	}
}

func TestFindUnresolvedRefsDiscriminatorMapping(t *testing.T) {
	// kin-openapi leaves discriminator mapping targets unresolved
	// (MappingRef.Value stays nil), so a mapping pointing at a missing
	// schema must be caught by the guard rather than slipping through.
	doc := &openapi3.T{
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Animal": openapi3.NewSchemaRef("", &openapi3.Schema{
					Discriminator: &openapi3.Discriminator{
						PropertyName: "type",
						Mapping: openapi3.StringMap[openapi3.MappingRef]{
							"cat": {Ref: "#/components/schemas/Cat"},          // missing
							"dog": {Ref: "#/components/schemas/Dog"},          // present
							"ext": {Ref: "https://example.com/x.json#/Thing"}, // external, ignored
						},
					},
				}),
				"Dog": openapi3.NewSchemaRef("", &openapi3.Schema{}),
			},
		},
	}
	got := findUnresolvedRefs(doc)
	if len(got) != 1 || got[0] != "#/components/schemas/Cat" {
		t.Fatalf("findUnresolvedRefs() = %v, want [#/components/schemas/Cat]", got)
	}
}

func TestLoadRejectsDanglingRef(t *testing.T) {
	const doc = `{
  "openapi": "3.0.1",
  "info": {"title": "t", "version": "1"},
  "paths": {
    "/x": {
      "get": {
        "operationId": "getX",
        "responses": {
          "200": {
            "description": "ok",
            "content": {"application/json": {"schema": {"$ref": "#/components/schemas/DoesNotExist"}}}
          }
        }
      }
    }
  },
  "components": {"schemas": {}}
}`
	dir := t.TempDir()
	path := filepath.Join(dir, "dangling.json")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load accepted a spec with a dangling $ref; want error")
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("Load accepted a missing file; want error")
	}
}

package build

import (
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/loader"
)

const vendoredSpec = "../../../specs/jira-platform.json"

// loadVendored caches the parsed document across the package's tests:
// parsing the 2.4 MB spec dominates, while FromOpenAPI is sub-second and
// must run fresh per test. FromOpenAPI does not mutate the document.
var loadVendored = sync.OnceValues(func() (*openapi3.T, error) {
	return loader.Load(vendoredSpec)
})

func buildVendored(t *testing.T) *ir.Spec {
	t.Helper()
	doc, err := loadVendored()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	spec, err := FromOpenAPI(doc, Config{Package: "jira", ErrPrefix: "jira"})
	if err != nil {
		t.Fatalf("FromOpenAPI: %v", err)
	}
	return spec
}

func declByName(spec *ir.Spec, name string) *ir.Decl {
	for _, d := range spec.Decls {
		if d.Name == name {
			return d
		}
	}
	return nil
}

func fieldByJSON(d *ir.Decl, jsonName string) *ir.Field {
	for _, f := range d.Fields {
		if f.JSONName == jsonName {
			return f
		}
	}
	return nil
}

func TestFromOpenAPIVendored(t *testing.T) {
	spec := buildVendored(t)
	if spec.Package != "jira" {
		t.Errorf("Package = %q", spec.Package)
	}
	if spec.APIVersion == "" {
		t.Error("APIVersion empty")
	}
	// Most of the 968 schemas resolve to a Decl (unions ~13 and pure array
	// wrappers are skipped until later chunks).
	if len(spec.Decls) < 500 {
		t.Fatalf("only %d decls; expected most of the 968 schemas", len(spec.Decls))
	}
	for _, d := range spec.Decls {
		if d.Name == "" {
			t.Error("decl with empty name")
		}
	}
	// Jira's component schemas are all objects, enums, or unions (no
	// top-level bare-primitive/map/free-form schemas), so there are many
	// structs and enums and zero aliases — the alias path is exercised by
	// the synthetic decls test instead.
	var enums, structs int
	for _, d := range spec.Decls {
		switch d.Kind {
		case ir.DeclEnum:
			enums++
		case ir.DeclStruct:
			structs++
		}
	}
	if enums == 0 || structs < 500 {
		t.Errorf("decl kinds: enums=%d structs=%d; want enums>0 and structs>=500", enums, structs)
	}
}

func TestErrorCollectionShape(t *testing.T) {
	spec := buildVendored(t)
	d := declByName(spec, "ErrorCollection")
	if d == nil || d.Kind != ir.DeclStruct {
		t.Fatalf("ErrorCollection decl = %v", d)
	}
	if f := fieldByJSON(d, "errorMessages"); f == nil || f.Type.GoExpr() != "[]string" {
		t.Errorf("errorMessages field = %v", f)
	}
	if f := fieldByJSON(d, "errors"); f == nil || f.Type.GoExpr() != "map[string]string" {
		t.Errorf("errors field = %v", f)
	}
	if f := fieldByJSON(d, "status"); f == nil || f.Type.GoExpr() != "int32" {
		t.Errorf("status field = %v", f)
	}
}

func TestFreeFormFieldNotDropped(t *testing.T) {
	// IssueBean.fields is a free-form object (custom fields) — it must
	// resolve to something, never be silently dropped (I-COVER).
	spec := buildVendored(t)
	d := declByName(spec, "IssueBean")
	if d == nil {
		t.Fatal("IssueBean decl missing")
	}
	if f := fieldByJSON(d, "fields"); f == nil {
		t.Error("IssueBean.fields was dropped; free-form objects must map to any/map")
	}
}

func TestPageBeanShape(t *testing.T) {
	spec := buildVendored(t)
	d := declByName(spec, "PageBeanComment")
	if d == nil || d.Kind != ir.DeclStruct {
		t.Fatalf("PageBeanComment decl = %v", d)
	}
	values := fieldByJSON(d, "values")
	if values == nil || !values.Type.IsSlice() {
		t.Errorf("PageBeanComment.values = %v, want a slice", values)
	}
	if fieldByJSON(d, "startAt") == nil || fieldByJSON(d, "maxResults") == nil {
		t.Error("PageBeanComment missing startAt/maxResults")
	}
}

func TestDateTimeMappingFires(t *testing.T) {
	// Some field somewhere must map to the Jira date type, proving the
	// date-time → core.DateTime mapping is exercised on real schemas.
	spec := buildVendored(t)
	found := false
	for _, d := range spec.Decls {
		for _, f := range d.Fields {
			expr := f.Type.GoExpr()
			if expr == "core.DateTime" || expr == "*core.DateTime" {
				found = true
			}
		}
	}
	if !found {
		t.Error("no field mapped to core.DateTime; date-time mapping not exercised")
	}
}

func TestSchemaNameCollisionResolved(t *testing.T) {
	spec := buildVendored(t)
	// No two decls may share a Go name (build-stage I-NAME).
	seen := map[string]bool{}
	for _, d := range spec.Decls {
		if seen[d.Name] {
			t.Errorf("duplicate decl name %q (schema→Go-name collision not resolved)", d.Name)
		}
		seen[d.Name] = true
	}
	// The lowercase "fields" union and the "Fields" struct both normalise to
	// "Fields"; both must survive under distinct names (the union was
	// previously dropped, re-pointing its referencer at the wrong struct).
	if declByName(spec, "Fields") == nil || declByName(spec, "Fields2") == nil {
		t.Error("fields/Fields collision did not resolve into two distinct decls")
	}
}

func TestEnumConstNamesUniqueAndNonEmpty(t *testing.T) {
	// Across every enum the real spec produces, const names must be
	// non-empty, unique within the enum, and distinct from the type name
	// (guards I-NAME against the symbolic-value collapse).
	spec := buildVendored(t)
	for _, d := range spec.Decls {
		if d.Kind != ir.DeclEnum {
			continue
		}
		seen := map[string]bool{}
		for _, ev := range d.EnumValues {
			if ev.GoName == "" {
				t.Errorf("%s: empty const name for value %v", d.Name, ev.Value)
			}
			if ev.GoName == d.Name {
				t.Errorf("%s: const name equals type name for value %v", d.Name, ev.Value)
			}
			if seen[ev.GoName] {
				t.Errorf("%s: duplicate const name %q", d.Name, ev.GoName)
			}
			seen[ev.GoName] = true
		}
	}
}

func TestBuildDeterministic(t *testing.T) {
	a := buildVendored(t)
	b := buildVendored(t)
	if len(a.Decls) != len(b.Decls) {
		t.Fatalf("decl counts differ: %d vs %d", len(a.Decls), len(b.Decls))
	}
	for i := range a.Decls {
		if a.Decls[i].Name != b.Decls[i].Name {
			t.Fatalf("decl order differs at %d: %q vs %q", i, a.Decls[i].Name, b.Decls[i].Name)
		}
	}
	if len(a.Resources) != len(b.Resources) {
		t.Fatalf("resource counts differ: %d vs %d", len(a.Resources), len(b.Resources))
	}
	for i := range a.Resources {
		ra, rb := a.Resources[i], b.Resources[i]
		if ra.Name != rb.Name {
			t.Fatalf("resource order differs at %d: %q vs %q", i, ra.Name, rb.Name)
		}
		if len(ra.Methods) != len(rb.Methods) {
			t.Fatalf("%s method counts differ: %d vs %d", ra.Name, len(ra.Methods), len(rb.Methods))
		}
		for j := range ra.Methods {
			if ra.Methods[j].Name != rb.Methods[j].Name {
				t.Fatalf("%s method order differs at %d: %q vs %q", ra.Name, j, ra.Methods[j].Name, rb.Methods[j].Name)
			}
		}
	}
}

package lower

import (
	"strings"
	"testing"

	"github.com/greatliontech/jira-go/cmd/jiragen/build"
	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/loader"
)

const vendoredSpec = "../../../specs/jira-platform.json"

func vendoredSpecLowered(t *testing.T) *ir.Spec {
	t.Helper()
	doc, err := loader.Load(vendoredSpec)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := build.FromOpenAPI(doc, build.Config{Package: "jira", ErrPrefix: "jira"})
	if err != nil {
		t.Fatal(err)
	}
	RunAll(spec)
	return spec
}

func declOf(spec *ir.Spec, name string) *ir.Decl {
	for _, d := range spec.Decls {
		if d.Name == name {
			return d
		}
	}
	return nil
}

func TestRunAllVendored(t *testing.T) {
	// Count *Input schemas the spec already ships (independent of ReadOnly).
	preBuilt := buildVendoredCount(t)

	spec := vendoredSpecLowered(t)
	// Names unique after ResolveNames.
	seen := map[string]bool{}
	for _, d := range spec.Decls {
		if seen[d.Name] {
			t.Errorf("duplicate decl name after lowering: %q", d.Name)
		}
		seen[d.Name] = true
	}
	var inputs, dispatched, validators int
	for _, d := range spec.Decls {
		if strings.HasSuffix(d.Name, "Input") {
			inputs++
		}
		if d.UnionDispatch != nil {
			dispatched++
		}
	}
	for _, r := range spec.Resources {
		for _, m := range r.Methods {
			validators += len(m.Validators)
		}
	}
	// ReadOnly must have produced NEW Input clones beyond the pre-built ones.
	if inputs <= preBuilt {
		t.Errorf("ReadOnly produced no clones: %d Input decls, %d pre-built", inputs, preBuilt)
	}
	if dispatched == 0 || validators == 0 {
		t.Errorf("lowering ran thin: dispatched=%d validators=%d", dispatched, validators)
	}
}

// buildVendoredCount returns the number of *Input-named decls present BEFORE
// any lowering, so the clone count can be measured as a delta.
func buildVendoredCount(t *testing.T) int {
	t.Helper()
	doc, err := loader.Load(vendoredSpec)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := build.FromOpenAPI(doc, build.Config{Package: "jira", ErrPrefix: "jira"})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range spec.Decls {
		if strings.HasSuffix(d.Name, "Input") {
			n++
		}
	}
	return n
}

// --- Unions ---

func TestUnionsWiring(t *testing.T) {
	spec := &ir.Spec{Decls: []*ir.Decl{
		{
			Name: "Shape", Kind: ir.DeclInterface, MarkerMethod: "isShape",
			Discriminator: &ir.Discriminator{PropertyName: "kind"},
			Variants: []ir.Variant{
				{GoName: "Circle", Tag: "circle"},
				{GoName: "Square", Tag: "square"},
			},
		},
		{Name: "Circle", Kind: ir.DeclStruct, Fields: []*ir.Field{
			{JSONName: "kind", GoName: "Kind", Type: ir.Prim("string")},
			{JSONName: "radius", GoName: "Radius", Type: ir.Prim("float64")},
		}},
		{Name: "Square", Kind: ir.DeclStruct, Fields: []*ir.Field{
			{JSONName: "kind", GoName: "Kind", Type: ir.Prim("string")},
		}},
	}}
	Unions(spec)
	circle := declOf(spec, "Circle")
	if len(circle.ImplementsUnions) != 1 || circle.ImplementsUnions[0] != "Shape" {
		t.Errorf("Circle.ImplementsUnions = %v", circle.ImplementsUnions)
	}
	if circle.UnionDispatch == nil || circle.UnionDispatch.Value != "circle" || circle.UnionDispatch.PropertyName != "kind" {
		t.Errorf("Circle.UnionDispatch = %+v", circle.UnionDispatch)
	}
	// The discriminator field is dropped (MarshalJSON injects it).
	for _, f := range circle.Fields {
		if f.JSONName == "kind" {
			t.Error("discriminator field 'kind' should be dropped from variant")
		}
	}
}

// --- ReadOnly ---

func TestReadOnlySplit(t *testing.T) {
	shared := &ir.Decl{Name: "Thing", Kind: ir.DeclStruct, Fields: []*ir.Field{
		{JSONName: "id", GoName: "ID", Type: ir.Prim("string"), ReadOnly: true},
		{JSONName: "name", GoName: "Name", Type: ir.Prim("string")},
	}}
	spec := &ir.Spec{
		Decls: []*ir.Decl{shared},
		Resources: []*ir.Resource{{Name: "Things", Methods: []*ir.Method{
			{Name: "Create", BodyParam: &ir.Param{Name: "req", Type: ir.Named("Thing")}},
			{Name: "Get", Returns: ir.Named("Thing")},
		}}},
	}
	ReadOnly(spec)
	input := declOf(spec, "ThingInput")
	if input == nil {
		t.Fatal("no ThingInput clone created")
	}
	for _, f := range input.Fields {
		if f.ReadOnly {
			t.Errorf("ThingInput retains readOnly field %s", f.JSONName)
		}
	}
	if len(input.Fields) != 1 || input.Fields[0].JSONName != "name" {
		t.Errorf("ThingInput fields = %+v", input.Fields)
	}
	body := spec.Resources[0].Methods[0].BodyParam
	if body.Type.GoExpr() != "ThingInput" {
		t.Errorf("body re-point = %q, want ThingInput", body.Type.GoExpr())
	}
	// Response keeps the original (readOnly-bearing) type.
	if spec.Resources[0].Methods[1].Returns.GoExpr() != "Thing" {
		t.Errorf("response type changed: %q", spec.Resources[0].Methods[1].Returns.GoExpr())
	}
}

// --- PromoteOptionalStructs ---

func TestPromoteOptionalStructs(t *testing.T) {
	spec := &ir.Spec{Decls: []*ir.Decl{
		{Name: "Sub", Kind: ir.DeclStruct},
		{Name: "Outer", Kind: ir.DeclStruct, Fields: []*ir.Field{
			{JSONName: "a", GoName: "A", Type: ir.Named("Sub"), Required: false},
			{JSONName: "b", GoName: "B", Type: ir.Named("Sub"), Required: true},
			{JSONName: "c", GoName: "C", Type: ir.Prim("string"), Required: false},
			{JSONName: "d", GoName: "D", Type: ir.Slice(ir.Named("Sub")), Required: false},
		}},
	}}
	PromoteOptionalStructs(spec)
	f := declOf(spec, "Outer").Fields
	if f[0].Type.GoExpr() != "*Sub" {
		t.Errorf("optional struct A = %q, want *Sub", f[0].Type.GoExpr())
	}
	if f[1].Type.GoExpr() != "Sub" {
		t.Errorf("required struct B = %q, want Sub (not promoted)", f[1].Type.GoExpr())
	}
	if f[2].Type.GoExpr() != "string" || f[3].Type.GoExpr() != "[]Sub" {
		t.Errorf("non-struct fields wrongly promoted: %q %q", f[2].Type.GoExpr(), f[3].Type.GoExpr())
	}
}

// --- Validators ---

func TestValidatorsRequiredAndPattern(t *testing.T) {
	body := &ir.Decl{Name: "Req", Kind: ir.DeclStruct, Fields: []*ir.Field{
		{JSONName: "name", GoName: "Name", Type: ir.Prim("string"), Required: true, Pattern: "^[A-Z]+$"},
		{JSONName: "note", GoName: "Note", Type: ir.Prim("string")},
	}}
	spec := &ir.Spec{
		ErrPrefix: "jira",
		Decls:     []*ir.Decl{body},
		Resources: []*ir.Resource{{Name: "R", Methods: []*ir.Method{
			{Name: "Do", BodyParam: &ir.Param{Name: "req", Type: ir.Named("Req")}},
		}}},
	}
	Validators(spec)
	vs := spec.Resources[0].Methods[0].Validators
	var sawRequired, sawPattern bool
	for _, v := range vs {
		if v.Cond == `req.Name == ""` {
			sawRequired = true
		}
		if strings.Contains(v.Cond, "validate.MatchPattern") && v.Uses.Has(ir.UsesPattern) {
			sawPattern = true
		}
	}
	if !sawRequired {
		t.Errorf("missing required check; got %+v", vs)
	}
	if !sawPattern {
		t.Errorf("missing pattern check; got %+v", vs)
	}
}

func TestUnsetCond(t *testing.T) {
	declByName := map[string]*ir.Decl{
		"En":    {Name: "En", Kind: ir.DeclEnum, EnumBase: ir.Prim("string")},
		"St":    {Name: "St", Kind: ir.DeclStruct},
		"Iface": {Name: "Iface", Kind: ir.DeclInterface},
	}
	cases := []struct {
		t    *ir.Type
		want string
	}{
		{ir.Prim("string"), `x == ""`},
		{ir.Prim("int64"), "x == 0"},
		{ir.Prim("bool"), ""},
		{ir.Prim("core.DateTime"), "x.IsZero()"},
		{ir.Prim("any"), "x == nil"},
		{ir.Pointer(ir.Prim("string")), "x == nil"},
		{ir.Slice(ir.Prim("string")), "len(x) == 0"},
		{ir.Map(ir.Prim("string"), ir.Prim("string")), "len(x) == 0"},
		{ir.Named("En"), `x == ""`},
		{ir.Named("St"), ""},
		{ir.Named("Iface"), "x == nil"},
	}
	for _, c := range cases {
		if got := unsetCond(c.t, "x", declByName); got != c.want {
			t.Errorf("unsetCond(%s) = %q, want %q", c.t.GoExpr(), got, c.want)
		}
	}
}

// --- ResolveNames ---

func TestResolveMethodAndEnumCollisions(t *testing.T) {
	spec := &ir.Spec{
		Decls: []*ir.Decl{
			{Name: "E", Kind: ir.DeclEnum, EnumValues: []ir.EnumValue{{GoName: "EX"}, {GoName: "EX"}}},
		},
		Resources: []*ir.Resource{{Name: "R", Methods: []*ir.Method{
			{Name: "Do"}, {Name: "Do"},
		}}},
	}
	ResolveNames(spec)
	ms := spec.Resources[0].Methods
	if ms[0].Name != "Do" || ms[1].Name != "DoV2" {
		t.Errorf("method names = %q, %q", ms[0].Name, ms[1].Name)
	}
	ev := spec.Decls[0].EnumValues
	if ev[0].GoName != "EX" || ev[1].GoName != "EXV2" {
		t.Errorf("enum const names = %q, %q", ev[0].GoName, ev[1].GoName)
	}
}

func TestEnumConstVsDeclCollision(t *testing.T) {
	// A type named "FooBar" and an enum "Foo" whose value yields const
	// "FooBar" share the package namespace; the const must be suffixed.
	spec := &ir.Spec{
		Decls: []*ir.Decl{
			{Name: "FooBar", Kind: ir.DeclStruct},
			{Name: "Foo", Kind: ir.DeclEnum, EnumBase: ir.Prim("string"), EnumValues: []ir.EnumValue{{GoName: "FooBar", Value: "bar"}}},
		},
	}
	ResolveNames(spec)
	if got := spec.Decls[1].EnumValues[0].GoName; got != "FooBarV2" {
		t.Errorf("colliding enum const = %q, want FooBarV2 (must not shadow the type)", got)
	}
}

func TestReadOnlyNestedRepoint(t *testing.T) {
	// Outer (a request body) references Inner; both are shared and carry
	// readOnly fields. OuterInput.inner must point at InnerInput, so the
	// request body omits readOnly fields all the way down (H1).
	spec := &ir.Spec{
		Decls: []*ir.Decl{
			{Name: "Outer", Kind: ir.DeclStruct, Fields: []*ir.Field{
				{JSONName: "id", GoName: "ID", Type: ir.Prim("string"), ReadOnly: true},
				{JSONName: "inner", GoName: "Inner", Type: ir.Named("Inner")},
			}},
			{Name: "Inner", Kind: ir.DeclStruct, Fields: []*ir.Field{
				{JSONName: "ro", GoName: "RO", Type: ir.Prim("string"), ReadOnly: true},
				{JSONName: "v", GoName: "V", Type: ir.Prim("string")},
			}},
		},
		Resources: []*ir.Resource{{Name: "R", Methods: []*ir.Method{
			{Name: "Create", BodyParam: &ir.Param{Name: "req", Type: ir.Named("Outer")}},
			{Name: "GetOuter", Returns: ir.Named("Outer")},
			{Name: "GetInner", Returns: ir.Named("Inner")},
		}}},
	}
	ReadOnly(spec)
	oi := declOf(spec, "OuterInput")
	if oi == nil || declOf(spec, "InnerInput") == nil {
		t.Fatal("expected OuterInput and InnerInput clones")
	}
	for _, f := range oi.Fields {
		if f.JSONName == "inner" {
			if f.Type.GoExpr() != "InnerInput" {
				t.Errorf("OuterInput.inner = %q, want InnerInput (nested re-point)", f.Type.GoExpr())
			}
		}
	}
}

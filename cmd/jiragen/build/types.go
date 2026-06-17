package build

import (
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/names"
)

// Context carries naming hints for inline type synthesis. When resolveType
// encounters an inline object or enum, it names the generated type
// <Parent><Field>.
type Context struct {
	Parent string
	Field  string
}

// resolveType converts an OpenAPI schema reference into an IR Type. It is
// the single dispatch point for every type the generator emits.
//
//   - $ref to a component schema → Named(<resolved-go-name>); array-typed
//     component schemas flatten to []Element.
//   - primitives dispatch on (type, format); unknown formats fall back to
//     the base type.
//   - arrays → Slice(element).
//   - inline objects / enums are promoted to named Decls.
//   - allOf is merged in place before resolution.
//   - a typeless, composition-less schema is free-form "any JSON value".
//   - nullable wraps the result in a pointer (except types that already
//     admit nil).
func (b *Builder) resolveType(ref *openapi3.SchemaRef, ctx Context) *ir.Type {
	if ref == nil {
		return nil
	}
	if name := schemaRefName(ref); name != "" {
		return b.resolveNamedRef(name)
	}
	s := ref.Value
	if s == nil {
		return nil
	}
	t := b.resolveInlineSchema(s, ctx)
	if t != nil && s.Nullable {
		t = wrapNullable(t)
	}
	return t
}

// resolveNamedRef resolves a $ref into components/schemas. An array-typed
// target unwraps so the caller sees []Element rather than a Named slice.
func (b *Builder) resolveNamedRef(specName string) *ir.Type {
	target := b.doc.Components.Schemas[specName]
	if target == nil || target.Value == nil {
		return b.maybePointerForSelfRef(specName, ir.Named(b.resolvedName(specName)))
	}
	v := target.Value
	if isArray(v) {
		elem := b.resolveType(v.Items, Context{Parent: specName, Field: "item"})
		if elem != nil && elem.IsSlice() {
			return elem
		}
		return ir.Slice(elem)
	}
	t := b.maybePointerForSelfRef(specName, ir.Named(b.resolvedName(specName)))
	if v.Nullable && t != nil && !t.IsPointer() && t.Kind != ir.KindSlice && t.Kind != ir.KindMap {
		t = ir.Pointer(t)
	}
	return t
}

// maybePointerForSelfRef wraps t in a pointer when specName is the schema
// whose Decl is currently under construction, breaking direct recursive
// types (`type X struct { Field X }` is invalid Go). Slice/map references
// are already indirect.
func (b *Builder) maybePointerForSelfRef(specName string, t *ir.Type) *ir.Type {
	if b.currentBuildSpec == "" || specName != b.currentBuildSpec {
		return t
	}
	if t.IsPointer() || t.IsSlice() || t.Kind == ir.KindMap {
		return t
	}
	return ir.Pointer(t)
}

// resolveInlineSchema handles every non-$ref shape. allOf is merged first
// so the caller sees a flat object.
func (b *Builder) resolveInlineSchema(s *openapi3.Schema, ctx Context) *ir.Type {
	// A schema that is just `allOf: [{$ref: X}]` (optionally with a
	// description/type but no object content of its own) is the idiomatic
	// "reference plus annotation" pattern — it IS X. Resolve it as the
	// named reference rather than flattening X's properties inline.
	// Flattening a self-reference (e.g. NotificationEvent.templateEvent,
	// which is allOf:[$ref: NotificationEvent]) would recurse without end;
	// resolving as a reference instead yields *NotificationEvent via the
	// self-ref pointer guard.
	if ref := soleAllOfRef(s); ref != "" {
		return b.resolveNamedRef(ref)
	}
	if len(s.AllOf) > 0 {
		if merged := mergeAllOf(s); merged != nil {
			s = merged
		}
	}

	switch {
	case schemaTypeIs(s, "string"):
		if len(s.Enum) > 0 {
			return ir.Named(b.promoteInlineEnum(s, ctx))
		}
		return resolveStringType(s)
	case schemaTypeIs(s, "integer"):
		return resolveIntegerType(s)
	case schemaTypeIs(s, "number"):
		return resolveNumberType(s)
	case schemaTypeIs(s, "boolean"):
		return ir.Prim("bool")
	case schemaTypeIs(s, "array"):
		if s.Items == nil {
			return nil
		}
		inner := b.resolveType(s.Items, Context{Parent: ctx.Parent, Field: ctx.Field + "_item"})
		if inner == nil {
			return nil
		}
		if inner.IsSlice() {
			return inner
		}
		return ir.Slice(inner)
	case isObjectLike(s):
		return b.resolveObjectType(s, ctx)
	}

	// Real unions (oneOf/anyOf of named branches, or a discriminator) are
	// owned by the union classifier; returning nil hands them off.
	if len(s.OneOf) > 0 || len(s.AnyOf) > 0 || s.Discriminator != nil {
		return nil
	}
	// A typeless, composition-less schema is free-form "any JSON value".
	// Jira uses this for ADF document bodies, custom field values, and the
	// issue field map. Map it to any rather than dropping the field.
	return ir.Prim("any")
}

func resolveStringType(s *openapi3.Schema) *ir.Type {
	switch strings.ToLower(s.Format) {
	case "date-time":
		return ir.Prim("core.DateTime", internalCoreImport)
	case "date":
		return ir.Prim("core.Date", internalCoreImport)
	case "binary":
		return ir.Prim("io.Reader", "io")
	}
	// byte (base64), uuid, uri, url and any other string format are JSON
	// strings on the wire.
	return ir.Prim("string")
}

func resolveIntegerType(s *openapi3.Schema) *ir.Type {
	switch strings.ToLower(s.Format) {
	case "int32":
		return ir.Prim("int32")
	case "int64":
		return ir.Prim("int64")
	}
	return ir.Prim("int")
}

func resolveNumberType(s *openapi3.Schema) *ir.Type {
	switch strings.ToLower(s.Format) {
	case "int32":
		return ir.Prim("int32")
	case "int64":
		return ir.Prim("int64")
	case "float":
		return ir.Prim("float32")
	}
	// Jira numbers are IEEE doubles, not arbitrary-precision decimals;
	// float64 is the idiomatic mapping.
	return ir.Prim("float64")
}

// resolveObjectType dispatches on the three inline-object shapes: map-only
// (additionalProperties without properties), fixed-properties (promoted to
// a named Decl), and mixed (properties + additionalProperties → catch-all
// Extra field).
func (b *Builder) resolveObjectType(s *openapi3.Schema, ctx Context) *ir.Type {
	hasProps := len(s.Properties) > 0
	hasAdd := hasAdditionalProperties(s)
	switch {
	case !hasProps && hasAdd:
		return ir.Map(ir.Prim("string"), b.additionalValueType(s, ctx))
	case !hasProps:
		return ir.Map(ir.Prim("string"), ir.Prim("any"))
	default:
		return ir.Pointer(ir.Named(b.promoteInline(s, ctx)))
	}
}

func (b *Builder) additionalValueType(s *openapi3.Schema, ctx Context) *ir.Type {
	if sub := s.AdditionalProperties.Schema; sub != nil {
		if t := b.resolveType(sub, Context{Parent: ctx.Parent, Field: ctx.Field + "_value"}); t != nil {
			return t
		}
	}
	return ir.Prim("any")
}

// promoteInlineEnum synthesizes an enum Decl from an inline string enum,
// returning the derived Go name (<Parent><Field>). Idempotent.
func (b *Builder) promoteInlineEnum(s *openapi3.Schema, ctx Context) string {
	derived := b.inlineName(ctx)
	if _, ok := b.declByName[derived]; ok {
		return derived
	}
	values := make([]ir.EnumValue, 0, len(s.Enum))
	seen := map[string]bool{}
	used := map[string]bool{}
	for _, v := range s.Enum {
		sv, ok := v.(string)
		if !ok || seen[sv] {
			continue
		}
		seen[sv] = true
		values = append(values, ir.EnumValue{
			GoName: uniqueName(used, derived+enumValueSuffix(sv)),
			Value:  sv,
		})
	}
	d := &ir.Decl{
		Name:       derived,
		Kind:       ir.DeclEnum,
		Doc:        s.Description,
		EnumBase:   ir.Prim("string"),
		EnumValues: values,
	}
	b.declByName[derived] = d
	b.declOrder = append(b.declOrder, derived)
	return derived
}

// promoteInline synthesizes a top-level struct Decl for an inline object,
// named <Parent><Field>. Idempotent; seeds a placeholder before recursing
// so a cycle doesn't infinite-loop.
func (b *Builder) promoteInline(s *openapi3.Schema, ctx Context) string {
	derived := b.inlineName(ctx)
	if _, ok := b.declByName[derived]; ok {
		return derived
	}
	placeholder := &ir.Decl{Name: derived, Kind: ir.DeclStruct}
	b.declByName[derived] = placeholder
	filled := b.structFromSchema(derived, s)
	*placeholder = *filled
	b.declOrder = append(b.declOrder, derived)
	return derived
}

func (b *Builder) inlineName(ctx Context) string {
	parent := ctx.Parent
	if parent == "" {
		parent = "Anonymous"
	}
	return names.TypeName(parent) + names.TypeName(ctx.Field)
}

// wrapNullable turns a bare type into its nullable form. Slices, maps,
// pointers, and any already admit nil; others get a pointer.
func wrapNullable(t *ir.Type) *ir.Type {
	switch t.Kind {
	case ir.KindPointer, ir.KindSlice, ir.KindMap:
		return t
	case ir.KindPrim:
		if t.Name == "any" {
			return t
		}
	}
	return ir.Pointer(t)
}

// -- helpers on *openapi3.Schema ----------------------------------------

func schemaTypeIs(s *openapi3.Schema, kind string) bool {
	if s == nil || s.Type == nil {
		return false
	}
	return s.Type.Is(kind)
}

func isArray(s *openapi3.Schema) bool { return schemaTypeIs(s, "array") }

// isObjectLike reports whether a schema should be resolved as an object,
// covering explicit `type: object` and the implicit case where properties
// or additionalProperties are set without a type tag.
func isObjectLike(s *openapi3.Schema) bool {
	if schemaTypeIs(s, "object") {
		return true
	}
	return len(s.Properties) > 0 || hasAdditionalProperties(s)
}

func hasAdditionalProperties(s *openapi3.Schema) bool {
	if s.AdditionalProperties.Schema != nil {
		return true
	}
	if s.AdditionalProperties.Has != nil && *s.AdditionalProperties.Has {
		return true
	}
	return false
}

// soleAllOfRef returns the component-schema name when s is an allOf with a
// single $ref branch and no object content of its own (the "reference plus
// annotation" pattern). Otherwise it returns "". Such a schema is
// semantically the referenced type, so it must be resolved as a reference
// rather than flattened — both for idiomatic output and to avoid
// unbounded recursion on self-referential refs.
func soleAllOfRef(s *openapi3.Schema) string {
	if len(s.AllOf) != 1 || len(s.Properties) > 0 || len(s.OneOf) > 0 || len(s.AnyOf) > 0 {
		return ""
	}
	if hasAdditionalProperties(s) {
		return ""
	}
	return schemaRefName(s.AllOf[0])
}

func schemaRefName(ref *openapi3.SchemaRef) string {
	if ref == nil || ref.Ref == "" {
		return ""
	}
	const prefix = "#/components/schemas/"
	if strings.HasPrefix(ref.Ref, prefix) {
		return strings.TrimPrefix(ref.Ref, prefix)
	}
	return ""
}

// mergeAllOf flattens an allOf composition into a single inline object by
// merging Properties and Required across branches. Branches that aren't
// object-like bail (return nil); the caller then falls back to the
// original schema, failing visibly rather than producing wrong output.
func mergeAllOf(s *openapi3.Schema) *openapi3.Schema {
	out := &openapi3.Schema{
		Type:       &openapi3.Types{"object"},
		Properties: openapi3.Schemas{},
	}
	requiredSet := map[string]bool{}
	var descriptions []string
	if s.Description != "" {
		descriptions = append(descriptions, s.Description)
	}
	for _, branch := range s.AllOf {
		if branch == nil {
			continue
		}
		target := branch.Value
		if target == nil {
			return nil
		}
		if len(target.AllOf) > 0 {
			target = mergeAllOf(target)
			if target == nil {
				return nil
			}
		}
		if len(target.Properties) == 0 && target.Type != nil && !target.Type.Is("object") {
			return nil
		}
		for name, propRef := range target.Properties {
			out.Properties[name] = propRef
		}
		for _, r := range target.Required {
			requiredSet[r] = true
		}
		if target.Description != "" {
			descriptions = append(descriptions, target.Description)
		}
	}
	for r := range requiredSet {
		out.Required = append(out.Required, r)
	}
	sort.Strings(out.Required)
	if len(descriptions) > 0 {
		out.Description = strings.Join(descriptions, "\n\n")
	}
	return out
}

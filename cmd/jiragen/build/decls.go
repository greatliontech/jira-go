package build

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/names"
)

// buildDecls walks components/schemas in sorted name order and produces
// one Decl per renderable entry. Resolution is recursive: resolveType may
// register additional Decls via inline promotion.
func (b *Builder) buildDecls() {
	if b.doc.Components == nil {
		return
	}
	for _, specName := range sortedSchemaNames(b.doc) {
		ref := b.doc.Components.Schemas[specName]
		if ref == nil || ref.Value == nil {
			continue
		}
		goName := b.resolvedName(specName)
		if _, exists := b.declByName[goName]; exists {
			continue
		}
		b.currentBuildSpec = specName
		decl := b.declFromSchema(goName, ref.Value)
		b.currentBuildSpec = ""
		if decl == nil {
			continue
		}
		b.registerDecl(goName, decl)
	}
}

// declFromSchema classifies a component schema into a Decl kind, or
// returns nil for schemas that don't map to a top-level Go declaration
// (inline array wrappers unwrapped at the reference site; real unions,
// which the union pass owns).
func (b *Builder) declFromSchema(goName string, s *openapi3.Schema) *ir.Decl {
	if len(s.AllOf) > 0 {
		if merged := mergeAllOf(s); merged != nil {
			s = merged
		}
	}

	// Unions classify before enum/object/alias so a schema carrying a
	// discriminator or oneOf/anyOf of named branches doesn't fall through
	// to the alias fallback. (Implemented in the unions chunk; a stub
	// until then.)
	if d := b.unionDeclFromSchema(goName, s); d != nil {
		return d
	}

	// Enum precedence: `type: string, enum: [...]` is a named enum, not a
	// string alias.
	if len(s.Enum) > 0 {
		return b.enumFromSchema(goName, s)
	}

	// Map-shaped objects (additionalProperties only) alias to map[string]T.
	if isObjectLike(s) && len(s.Properties) == 0 && hasAdditionalProperties(s) {
		return &ir.Decl{
			Name:        goName,
			Kind:        ir.DeclAlias,
			Doc:         s.Description,
			AliasTarget: ir.Map(ir.Prim("string"), b.additionalValueType(s, Context{Parent: goName})),
		}
	}
	if isObjectLike(s) {
		return b.structFromSchema(goName, s)
	}

	// Array-typed component schemas flatten at the reference site; no
	// top-level declaration here.
	if schemaTypeIs(s, "array") {
		return nil
	}

	// Remaining cases are primitive-alias schemas (a string with a
	// pattern, an integer, a free-form any, ...).
	return b.aliasFromSchema(goName, s)
}

func (b *Builder) enumFromSchema(goName string, s *openapi3.Schema) *ir.Decl {
	base := ir.Prim("string")
	if schemaTypeIs(s, "integer") {
		base = ir.Prim("int64")
	}
	values := make([]ir.EnumValue, 0, len(s.Enum))
	seen := map[string]bool{} // dedup by wire value
	used := map[string]bool{} // ensure unique Go const names
	for _, v := range s.Enum {
		var value any
		var key, suffix string
		switch x := v.(type) {
		case string:
			value, key, suffix = x, "s:"+x, enumValueSuffix(x)
		case int, int32, int64:
			value, key, suffix = x, fmt.Sprintf("i:%v", x), intEnumSuffix(x)
		case float64:
			// kin-openapi decodes numeric enums as float64; recover the
			// integer form and skip non-integer numeric enums.
			if x != float64(int64(x)) {
				continue
			}
			iv := int64(x)
			value, key, suffix = iv, fmt.Sprintf("i:%d", iv), intEnumSuffix(iv)
		default:
			continue
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		values = append(values, ir.EnumValue{
			GoName: uniqueName(used, goName+suffix),
			Value:  value,
		})
	}
	return &ir.Decl{
		Name:       goName,
		Kind:       ir.DeclEnum,
		Doc:        s.Description,
		EnumBase:   base,
		EnumValues: values,
	}
}

// symbolWords maps the symbolic characters that appear in enum values
// (JQL operators "=", "!=", "~", ...) to identifier words, so a purely
// symbolic value yields a non-empty, distinct Go const name instead of an
// empty suffix that collides with the type name.
var symbolWords = map[rune]string{
	'=': "Eq", '!': "Not", '>': "Gt", '<': "Lt", '~': "Like",
	'+': "Plus", '-': "Minus", '*': "Star", '/': "Slash", '\\': "Backslash",
	'#': "Hash", '@': "At", '&': "And", '|': "Or", '%': "Percent",
	'^': "Caret", '$': "Dollar", '?': "Question", '.': "Dot", ':': "Colon",
}

// enumValueSuffix returns a non-empty Go identifier suffix for a string
// enum value. names.TypeName drops non-letter/digit runes, so a symbolic
// value ("=", "!=") would yield ""; fall back to a symbol→word mapping,
// then to "Value".
func enumValueSuffix(value string) string {
	if s := names.TypeName(value); s != "" {
		return s
	}
	var b strings.Builder
	for _, r := range value {
		if w, ok := symbolWords[r]; ok {
			b.WriteString(w)
		}
	}
	if b.Len() == 0 {
		return "Value"
	}
	return b.String()
}

// intEnumSuffix renders an integer enum value as an identifier suffix,
// encoding a negative sign as "Neg" so the result is a valid identifier.
func intEnumSuffix(v any) string {
	var n int64
	switch x := v.(type) {
	case int:
		n = int64(x)
	case int32:
		n = int64(x)
	case int64:
		n = x
	}
	if n < 0 {
		return "Neg" + strconv.FormatInt(-n, 10)
	}
	return strconv.FormatInt(n, 10)
}

// uniqueName returns base, or base with a numeric suffix if base is
// already in used, recording the result in used.
func uniqueName(used map[string]bool, base string) string {
	name := base
	for i := 2; used[name]; i++ {
		name = base + strconv.Itoa(i)
	}
	used[name] = true
	return name
}

// aliasFromSchema produces a DeclAlias for primitive-shaped or free-form
// top-level schemas.
func (b *Builder) aliasFromSchema(goName string, s *openapi3.Schema) *ir.Decl {
	target := b.resolveInlineSchema(s, Context{Parent: goName})
	if target == nil {
		return nil
	}
	return &ir.Decl{
		Name:        goName,
		Kind:        ir.DeclAlias,
		Doc:         s.Description,
		AliasTarget: target,
	}
}

// structFromSchema builds a struct Decl. Used for top-level component
// schemas and inline object promotion. Idempotent on the name key:
// promoteInline seeds a placeholder before calling this to break cycles.
func (b *Builder) structFromSchema(goName string, s *openapi3.Schema) *ir.Decl {
	if len(s.AllOf) > 0 {
		if merged := mergeAllOf(s); merged != nil {
			s = merged
		}
	}
	decl := &ir.Decl{
		Name: goName,
		Kind: ir.DeclStruct,
		Doc:  s.Description,
	}

	// Conditional-required anyOf: every branch is only a `required:` list.
	// Lift each into AnyOfRequiredGroups for the validators pass.
	if isConditionalRequiredAnyOf(s) {
		for _, br := range s.AnyOf {
			group := append([]string(nil), br.Value.Required...)
			sort.Strings(group)
			decl.AnyOfRequiredGroups = append(decl.AnyOfRequiredGroups, group)
		}
	}

	requiredSet := stringSet(s.Required)
	for _, propName := range sortedKeys(s.Properties) {
		propRef := s.Properties[propName]
		if propRef == nil || propRef.Value == nil {
			continue
		}
		pv := propRef.Value
		isRequired := requiredSet[propName]
		fieldType := b.resolveType(propRef, Context{Parent: goName, Field: propName})
		if fieldType == nil {
			// A property the type resolver can't classify (today only an
			// inline union, of which the spec has none, or a malformed
			// array) must never be silently dropped — that would violate
			// I-COVER. Carry it as free-form rather than omitting it; a
			// later chunk types inline unions precisely.
			fieldType = ir.Prim("any")
		}
		// Optional value-typed time fields upgrade to a pointer so "unset"
		// is distinguishable from the zero value and omitempty can elide
		// them (omitempty does not elide a non-pointer struct).
		if !isRequired && isValueTimeType(fieldType) {
			fieldType = ir.Pointer(fieldType)
		}
		f := &ir.Field{
			JSONName:       propName,
			GoName:         names.FieldName(propName),
			Type:           fieldType,
			Required:       isRequired,
			ReadOnly:       pv.ReadOnly,
			WriteOnly:      pv.WriteOnly,
			Deprecated:     deprecationMessage(pv),
			Doc:            firstLine(pv.Description),
			DefaultDoc:     defaultDoc(pv),
			DefaultLiteral: defaultLiteral(pv, fieldType),
		}
		applySchemaConstraints(f, pv)
		decl.Fields = append(decl.Fields, f)
	}

	// additionalProperties alongside fixed properties: a catch-all map.
	if len(s.Properties) > 0 && hasAdditionalProperties(s) {
		decl.ExtraMap = b.additionalValueType(s, Context{Parent: goName, Field: "extra"})
	}
	return decl
}

func (b *Builder) registerDecl(goName string, decl *ir.Decl) {
	b.declByName[goName] = decl
	b.declOrder = append(b.declOrder, goName)
}

// -- helpers -----------------------------------------------------------

// isValueTimeType reports whether t is one of the value-typed time wrappers
// (core.DateTime, core.Date) that need pointer-wrapping when optional.
func isValueTimeType(t *ir.Type) bool {
	return t != nil && t.Kind == ir.KindPrim && (t.Name == "core.DateTime" || t.Name == "core.Date")
}

func sortedSchemaNames(doc *openapi3.T) []string {
	if doc.Components == nil {
		return nil
	}
	out := make([]string, 0, len(doc.Components.Schemas))
	for name := range doc.Components.Schemas {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func stringSet(values []string) map[string]bool {
	out := map[string]bool{}
	for _, v := range values {
		out[v] = true
	}
	return out
}

func firstLine(s string) string {
	if i := strings.Index(s, "\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// deprecationMessage returns the text for a field's `// Deprecated:` godoc
// line, or "" if not deprecated.
func deprecationMessage(s *openapi3.Schema) string {
	if !s.Deprecated {
		return ""
	}
	if s.Description != "" {
		return firstLine(s.Description)
	}
	return "retained for backwards compatibility; the API may remove it."
}

// applySchemaConstraints copies numeric bounds, string lengths, array
// lengths, and pattern from the schema onto the field for the validators
// pass.
func applySchemaConstraints(f *ir.Field, s *openapi3.Schema) {
	if s == nil {
		return
	}
	if s.Min != nil {
		v := *s.Min
		f.Minimum = &v
	}
	if s.Max != nil {
		v := *s.Max
		f.Maximum = &v
	}
	f.ExclusiveMin = s.ExclusiveMin
	f.ExclusiveMax = s.ExclusiveMax
	f.MinLength = s.MinLength
	if s.MaxLength != nil {
		f.MaxLength = *s.MaxLength
	}
	f.MinItems = s.MinItems
	if s.MaxItems != nil {
		f.MaxItems = *s.MaxItems
	}
	f.Pattern = s.Pattern
}

// defaultDoc formats the spec-level `default:` value for a field's godoc.
func defaultDoc(s *openapi3.Schema) string {
	if s.Default == nil {
		return ""
	}
	switch v := s.Default.(type) {
	case string:
		if v == "" {
			return ""
		}
		return fmt.Sprintf("Default: %q.", v)
	case bool, int, int32, int64, float32, float64:
		return fmt.Sprintf("Default: %v.", v)
	}
	return ""
}

// defaultLiteral returns a Go expression evaluating to the spec's declared
// default, type-appropriate for the field. Bool defaults are skipped
// (false is indistinguishable from unset without a pointer). Returns "" for
// prose / missing / unsafe defaults.
func defaultLiteral(s *openapi3.Schema, fieldType *ir.Type) string {
	if s.Default == nil {
		return ""
	}
	var raw string
	switch v := s.Default.(type) {
	case string:
		if v == "" {
			return ""
		}
		// Whitespace in a string default marks prose ("the current user"),
		// not a wire value; DefaultDoc still carries it for godoc.
		if strings.ContainsAny(v, " \t\n") {
			return ""
		}
		lit := fmt.Sprintf("%q", v)
		if fieldType != nil && fieldType.Kind == ir.KindNamed {
			return fieldType.GoExpr() + "(" + lit + ")"
		}
		return lit
	case int:
		raw = fmt.Sprintf("%d", v)
	case int32:
		raw = fmt.Sprintf("%d", v)
	case int64:
		raw = fmt.Sprintf("%d", v)
	case float64:
		if v == float64(int64(v)) {
			raw = fmt.Sprintf("%d", int64(v))
		} else {
			raw = fmt.Sprintf("%v", v)
		}
	default:
		return ""
	}
	if fieldType != nil && fieldType.Kind == ir.KindNamed {
		return fieldType.GoExpr() + "(" + raw + ")"
	}
	return raw
}

// isConditionalRequiredAnyOf detects OpenAPI's validation-only anyOf
// pattern: every branch is an inline schema whose only key is `required:`.
func isConditionalRequiredAnyOf(s *openapi3.Schema) bool {
	if len(s.AnyOf) == 0 {
		return false
	}
	for _, br := range s.AnyOf {
		if br == nil || br.Ref != "" || br.Value == nil {
			return false
		}
		v := br.Value
		if len(v.Required) == 0 {
			return false
		}
		if v.Type != nil || len(v.Properties) > 0 || len(v.AllOf) > 0 ||
			len(v.OneOf) > 0 || len(v.AnyOf) > 0 || v.Items != nil {
			return false
		}
	}
	return true
}

package build

import (
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/names"
)

// unionDeclFromSchema classifies a schema's union shape into an ir.Decl, or
// returns nil when the schema is not a union (callers then fall through to
// enum/object/alias). Outcomes:
//
//  1. discriminator.propertyName + mapping, with wire-compatible tags →
//     a wire-tagged sealed interface (DeclInterface + Discriminator).
//  2. discriminator with a mapping that can't appear on the wire (or no
//     propertyName) → an editorial grouping flattened into one struct.
//  3. oneOf / anyOf of pure $ref branches → an untagged sealed interface
//     with required-field probes; if the probes aren't disjoint, flatten.
//  4. conditional-required anyOf (every branch only lists `required:`) →
//     nil; the struct path lifts the groups.
func (b *Builder) unionDeclFromSchema(goName string, s *openapi3.Schema) *ir.Decl {
	if isConditionalRequiredAnyOf(s) {
		return nil
	}
	if s.Discriminator != nil && len(s.Discriminator.Mapping) > 0 {
		return b.unionFromDiscriminator(goName, s)
	}
	if len(s.OneOf) > 0 {
		if variants := b.unionFromRefBranches(s.OneOf); len(variants) > 0 {
			return b.untaggedUnion(goName, s, variants)
		}
	}
	if len(s.AnyOf) > 0 {
		if variants := b.unionFromRefBranches(s.AnyOf); len(variants) > 0 {
			return b.untaggedUnion(goName, s, variants)
		}
	}
	return nil
}

// mappedVariant carries the names a discriminator variant needs.
type mappedVariant struct {
	Tag      string // wire value
	SpecName string // source schema name
	GoName   string
}

func (b *Builder) unionFromDiscriminator(goName string, s *openapi3.Schema) *ir.Decl {
	mapping := make([]mappedVariant, 0, len(s.Discriminator.Mapping))
	for _, tag := range sortedMappingKeys(s.Discriminator.Mapping) {
		specName := schemaNameFromRef(s.Discriminator.Mapping[tag].Ref)
		if specName == "" {
			continue
		}
		mapping = append(mapping, mappedVariant{Tag: tag, SpecName: specName, GoName: b.resolvedName(specName)})
	}
	if len(mapping) == 0 {
		return nil
	}
	// A wire-tagged union requires a propertyName whose values can actually
	// carry the mapping tags. If the property is an enum disjoint from the
	// tags, the mapping is editorial labelling — flatten instead.
	if s.Discriminator.PropertyName != "" && b.discriminatorTagsAreWireCompatible(s) {
		variants := make([]ir.Variant, 0, len(mapping))
		for _, m := range mapping {
			variants = append(variants, ir.Variant{GoName: m.GoName, Tag: m.Tag})
		}
		return &ir.Decl{
			Name:          goName,
			Kind:          ir.DeclInterface,
			Doc:           s.Description,
			MarkerMethod:  "is" + goName,
			Variants:      variants,
			Discriminator: &ir.Discriminator{PropertyName: s.Discriminator.PropertyName},
		}
	}
	return b.flattenMappedVariants(goName, s, mapping)
}

// discriminatorTagsAreWireCompatible reports whether the mapping keys could
// appear as values of the discriminator property. Conservative: only
// rejects when the property is a string enum sharing no value with the
// mapping keys.
func (b *Builder) discriminatorTagsAreWireCompatible(s *openapi3.Schema) bool {
	if s == nil || s.Discriminator == nil {
		return true
	}
	prop := b.findDiscriminatorProperty(s)
	if prop == nil {
		return true
	}
	enumValues := b.collectEnumValues(prop)
	if len(enumValues) == 0 {
		return true
	}
	for tag := range s.Discriminator.Mapping {
		if enumValues[tag] {
			return true
		}
	}
	return false
}

func (b *Builder) findDiscriminatorProperty(s *openapi3.Schema) *openapi3.SchemaRef {
	name := s.Discriminator.PropertyName
	if prop, ok := s.Properties[name]; ok && prop != nil {
		return prop
	}
	if merged := mergeAllOf(s); merged != nil {
		if prop, ok := merged.Properties[name]; ok && prop != nil {
			return prop
		}
	}
	branches := s.OneOf
	if len(branches) == 0 {
		branches = s.AnyOf
	}
	for _, br := range branches {
		v := b.variantSchema(br)
		if v == nil {
			continue
		}
		if prop, ok := v.Properties[name]; ok && prop != nil {
			return prop
		}
		if merged := mergeAllOf(v); merged != nil {
			if prop, ok := merged.Properties[name]; ok && prop != nil {
				return prop
			}
		}
	}
	return nil
}

func (b *Builder) variantSchema(ref *openapi3.SchemaRef) *openapi3.Schema {
	if ref == nil {
		return nil
	}
	if name := schemaRefName(ref); name != "" {
		if target := b.doc.Components.Schemas[name]; target != nil {
			return target.Value
		}
	}
	return ref.Value
}

func (b *Builder) collectEnumValues(ref *openapi3.SchemaRef) map[string]bool {
	s := b.variantSchema(ref)
	if s == nil || !schemaTypeIs(s, "string") || len(s.Enum) == 0 {
		return nil
	}
	out := make(map[string]bool, len(s.Enum))
	for _, v := range s.Enum {
		if str, ok := v.(string); ok {
			out[str] = true
		}
	}
	return out
}

func (b *Builder) untaggedUnion(goName string, s *openapi3.Schema, variants []ir.Variant) *ir.Decl {
	probes, disjoint := b.probesForVariants(variants)
	if !disjoint {
		mapping := make([]mappedVariant, 0, len(variants))
		for _, v := range variants {
			mapping = append(mapping, mappedVariant{Tag: v.Tag, SpecName: v.Tag, GoName: v.GoName})
		}
		return b.flattenMappedVariants(goName, s, mapping)
	}
	for i := range variants {
		variants[i].RequiredProbe = probes[i]
	}
	return &ir.Decl{
		Name:         goName,
		Kind:         ir.DeclInterface,
		Doc:          s.Description,
		MarkerMethod: "is" + goName,
		Variants:     variants,
	}
}

// probesForVariants computes each variant's unique required-field set (JSON
// names required by this variant but no other). Required fields are read
// from the variant SCHEMAS, not the built Decls, so the interface-vs-flatten
// decision does not depend on schema build order. Reports disjoint=false if
// any variant has no uniquely-identifying required field.
//
// The probe decoder (emit) keys off the presence of these required fields.
// This is sound only while a variant's unique required field never appears
// as an OPTIONAL field on a sibling — verified true for Jira's untagged
// unions. A future union violating that would need a stronger discriminator.
func (b *Builder) probesForVariants(variants []ir.Variant) ([][]string, bool) {
	reqs := make([]map[string]bool, len(variants))
	for i, v := range variants {
		// v.Tag is the spec schema name for untagged-union variants.
		reqs[i] = b.requiredFields(v.Tag)
		if len(reqs[i]) == 0 {
			return nil, false
		}
	}
	perVariant := make([][]string, len(variants))
	for i, set := range reqs {
		var unique []string
		for name := range set {
			uniqueToI := true
			for j, other := range reqs {
				if j != i && other[name] {
					uniqueToI = false
					break
				}
			}
			if uniqueToI {
				unique = append(unique, name)
			}
		}
		if len(unique) == 0 {
			return nil, false
		}
		sort.Strings(unique)
		perVariant[i] = unique
	}
	return perVariant, true
}

// requiredFields returns the set of required JSON property names declared by
// a component schema (allOf merged), independent of decl build order.
func (b *Builder) requiredFields(specName string) map[string]bool {
	ref := b.doc.Components.Schemas[specName]
	if ref == nil || ref.Value == nil {
		return nil
	}
	v := ref.Value
	if len(v.AllOf) > 0 {
		if merged := mergeAllOf(v); merged != nil {
			v = merged
		}
	}
	if len(v.Required) == 0 {
		return nil
	}
	out := make(map[string]bool, len(v.Required))
	for _, r := range v.Required {
		out[r] = true
	}
	return out
}

// flattenMappedVariants merges every mapped variant's fields into a single
// struct with all fields optional — the representation for an editorial
// discriminator (no wire dispatch) or a non-disjoint untagged union.
func (b *Builder) flattenMappedVariants(goName string, s *openapi3.Schema, mapping []mappedVariant) *ir.Decl {
	doc := s.Description
	if doc != "" {
		doc += "\n\n"
	}
	doc += "The spec groups these shapes under a documentation-only discriminator " +
		"(no wire-level dispatch); set the fields that apply. Groupings:"
	for _, m := range mapping {
		doc += "\n  - " + m.Tag + ": " + m.SpecName
	}
	decl := &ir.Decl{Name: goName, Kind: ir.DeclStruct, Doc: doc}
	seen := map[string]bool{}
	for _, m := range mapping {
		ref := b.doc.Components.Schemas[m.SpecName]
		if ref == nil || ref.Value == nil {
			continue
		}
		v := ref.Value
		if len(v.AllOf) > 0 {
			if merged := mergeAllOf(v); merged != nil {
				v = merged
			}
		}
		for _, propName := range sortedKeys(v.Properties) {
			if seen[propName] {
				continue
			}
			seen[propName] = true
			prop := v.Properties[propName]
			if prop == nil || prop.Value == nil {
				continue
			}
			fieldType := b.resolveType(prop, Context{Parent: goName, Field: propName})
			if fieldType == nil {
				fieldType = ir.Prim("any")
			}
			if isValueTimeType(fieldType) {
				fieldType = ir.Pointer(fieldType)
			}
			decl.Fields = append(decl.Fields, &ir.Field{
				JSONName:       propName,
				GoName:         names.FieldName(propName),
				Type:           fieldType,
				Required:       false,
				ReadOnly:       prop.Value.ReadOnly,
				WriteOnly:      prop.Value.WriteOnly,
				Deprecated:     deprecationMessage(prop.Value),
				Doc:            firstLine(prop.Value.Description),
				DefaultDoc:     defaultDoc(prop.Value),
				DefaultLiteral: defaultLiteral(prop.Value, fieldType),
			})
		}
	}
	return decl
}

// unionFromRefBranches turns a oneOf/anyOf of $ref branches into ordered
// Variants (Tag = spec schema name). Returns nil if any branch is inline.
func (b *Builder) unionFromRefBranches(branches openapi3.SchemaRefs) []ir.Variant {
	if len(branches) == 0 {
		return nil
	}
	out := make([]ir.Variant, 0, len(branches))
	for _, br := range branches {
		specName := schemaRefName(br)
		if specName == "" {
			return nil
		}
		out = append(out, ir.Variant{GoName: b.resolvedName(specName), Tag: specName})
	}
	return out
}

func schemaNameFromRef(ref string) string {
	const prefix = "#/components/schemas/"
	if strings.HasPrefix(ref, prefix) {
		return strings.TrimPrefix(ref, prefix)
	}
	return ""
}

func sortedMappingKeys(m openapi3.StringMap[openapi3.MappingRef]) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

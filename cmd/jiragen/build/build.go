// Package build lowers an OpenAPI document into the generator's IR.
//
// The single, recursive type-resolution entry point is
// [*Builder.resolveType]; every path through the OpenAPI type system
// passes through it, so adding a feature (a new format, a new shape) is a
// single-site change. Inline-object and inline-enum promotion are done
// there too: an inline schema produces a synthesized top-level Decl and
// the resolver returns a Named reference to it.
package build

import (
	"strconv"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/names"
)

// internalCoreImport is the import path of the hand-written runtime types
// the generated code references (core.DateTime, core.Date).
const internalCoreImport = "github.com/greatliontech/jira-go/internal/core"

// Config forwards CLI knobs into the build stage.
type Config struct {
	Package           string
	ResourceAllow     []string // empty = allow all tags
	IncludeDeprecated bool
	ErrPrefix         string
}

// FromOpenAPI lowers an openapi3.T into an ir.Spec. Resource and Decl Go
// names are reserved up front so they don't collide; other collisions
// (method vs method, enum const vs enum const) are resolved by the
// lower/names pass that runs after build.
func FromOpenAPI(doc *openapi3.T, cfg Config) (*ir.Spec, error) {
	// Augment with response schemas the spec omits (see synthesize.go) before
	// any names are reserved or types walked, so they flow through unchanged.
	// The input document is not mutated.
	doc, err := withSynthesizedSchemas(doc)
	if err != nil {
		return nil, err
	}
	b := &Builder{
		doc:            doc,
		cfg:            cfg,
		declByName:     map[string]*ir.Decl{},
		resourceByName: map[string]*ir.Resource{},
		specNameToGo:   map[string]string{},
		reserved:       map[string]bool{},
	}
	if doc.Info != nil {
		b.apiVer = doc.Info.Version
	}
	b.reserveResourceNames()
	b.reserveSchemaNames()
	b.buildDecls()
	b.buildOperations()
	b.finalizePagination()
	b.buildErrorType()
	if b.buildErr != nil {
		return nil, b.buildErr
	}
	return b.finalize(), nil
}

// Builder holds the mutable state of a single build pass. Not reusable
// across documents.
type Builder struct {
	doc *openapi3.T
	cfg Config

	// declOrder preserves deterministic emission order (schema name,
	// sorted). declByName is the lookup index.
	declOrder  []string
	declByName map[string]*ir.Decl

	resourceOrder  []string
	resourceByName map[string]*ir.Resource

	// specNameToGo memoises the spec-name → Go-name mapping so collision
	// suffixes and initialism normalisation happen once.
	specNameToGo map[string]string

	// reserved captures Go identifiers claimed by resource structs so
	// schema resolution detours to a suffixed form rather than emit two
	// declarations with the same name.
	reserved map[string]bool

	errorType string
	apiVer    string

	// buildErr, when non-nil, aborts FromOpenAPI — set by passes that
	// fail-fast on an unrecognised spec shape rather than panicking.
	buildErr error

	// currentBuildSpec is the spec name of the component schema whose Decl
	// is under construction. resolveNamedRef consults it to break direct
	// self-references by wrapping the ref in a pointer.
	currentBuildSpec string
}

// reserveSchemaNames assigns a unique Go name to every component schema, in
// sorted spec-name order, suffixing on collision. Two distinct spec names
// that normalise to the same Go identifier (e.g. "fields" and "Fields", or
// a schema colliding with a resource struct) would otherwise collapse — the
// later one silently dropped at decl registration, and any reference to it
// re-pointed at the wrong type. Disambiguating here, deterministically,
// keeps schema Go names unique (the build-stage half of I-NAME).
func (b *Builder) reserveSchemaNames() {
	if b.doc.Components == nil {
		return
	}
	claimed := make(map[string]bool, len(b.reserved))
	for name := range b.reserved {
		claimed[name] = true
	}
	for _, specName := range sortedSchemaNames(b.doc) {
		base := names.TypeName(specName)
		if b.reserved[base] {
			base += "Value" // collides with a resource struct name
		}
		goName := base
		for i := 2; claimed[goName]; i++ {
			goName = base + strconv.Itoa(i)
		}
		claimed[goName] = true
		b.specNameToGo[specName] = goName
	}
}

// resolvedName returns the Go identifier a spec schema name resolves to.
// Component schema names are assigned up front by reserveSchemaNames; the
// fallback here is defensive for any name not seen there.
func (b *Builder) resolvedName(specName string) string {
	if cached, ok := b.specNameToGo[specName]; ok {
		return cached
	}
	goName := names.TypeName(specName)
	if b.reserved[goName] {
		goName += "Value"
	}
	b.specNameToGo[specName] = goName
	return goName
}

// reserveResourceNames walks operations once, before schema resolution,
// to claim the Go identifiers that become resource structs. Schemas whose
// natural Go name collides get a suffix at resolution time.
func (b *Builder) reserveResourceNames() {
	if b.doc.Paths == nil {
		return
	}
	allow := map[string]bool{}
	for _, t := range b.cfg.ResourceAllow {
		allow[t] = true
	}
	for _, item := range b.doc.Paths.Map() {
		if item == nil {
			continue
		}
		for _, op := range item.Operations() {
			if op == nil {
				continue
			}
			tag := "Untagged"
			if len(op.Tags) > 0 {
				tag = op.Tags[0]
			}
			if len(allow) > 0 && !allow[tag] {
				continue
			}
			b.reserved[names.TypeName(tag)] = true
		}
	}
}

// finalize assembles the Spec from accumulated state in deterministic
// order.
func (b *Builder) finalize() *ir.Spec {
	spec := &ir.Spec{
		Package:    b.cfg.Package,
		APIVersion: b.apiVer,
		ErrorType:  b.errorType,
		ErrPrefix:  b.cfg.ErrPrefix,
	}
	spec.Decls = make([]*ir.Decl, 0, len(b.declOrder))
	for _, name := range b.declOrder {
		spec.Decls = append(spec.Decls, b.declByName[name])
	}
	spec.Resources = make([]*ir.Resource, 0, len(b.resourceOrder))
	for _, name := range b.resourceOrder {
		spec.Resources = append(spec.Resources, b.resourceByName[name])
	}
	return spec
}

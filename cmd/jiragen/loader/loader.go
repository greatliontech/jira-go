// Package loader reads the vendored Jira OpenAPI document from disk and
// hands it to kin-openapi, returning an openapi3.T ready for the build
// stage.
//
// Unlike a multi-vendor generator, the Jira Cloud document parses
// cleanly: it declares no non-numeric bounds, no parameter-only
// keywords on schema objects, and no sibling keys that break the
// parser. So there is no byte-level "scrub" step here. If a future
// upstream refresh introduces such a violation, normalize it on the
// raw bytes between ReadFile and LoadFromData below, documenting the
// exact violation each patch fixes.
package loader

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// Load reads and parses the spec at path.
//
// openapi3.T.Validate is deliberately not called: it enforces editorial
// rules (e.g. every response needs a description) that are irrelevant to
// code generation and that the upstream document does not always honor.
// The one violation that *does* silently degrade into broken output is an
// unresolved $ref — it yields a nil Value pointer that walks the whole
// pipeline without ever failing, emitting a Go type that references an
// undefined name. Load scans for those after parsing and returns a real
// error (enforcing invariant I-REF), so regenerating against a typo'd or
// truncated spec fails the operator instead of emitting a half-wired
// package.
func Load(path string) (*openapi3.T, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = false
	doc, err := loader.LoadFromData(raw)
	if err != nil {
		return nil, err
	}
	if missing := findUnresolvedRefs(doc); len(missing) > 0 {
		return nil, fmt.Errorf("unresolved $ref(s) in spec: %s", strings.Join(missing, ", "))
	}
	return doc, nil
}

// findUnresolvedRefs walks the doc's component schemas and every
// operation's parameters / request bodies / responses looking for $refs
// whose Value is nil — i.e. the ref text is non-empty but the loader
// couldn't resolve it. Returns a deduplicated, sorted list of the bad
// ref strings.
func findUnresolvedRefs(doc *openapi3.T) []string {
	seen := map[string]bool{}
	add := func(ref string) {
		if ref != "" {
			seen[ref] = true
		}
	}
	if doc.Components != nil {
		for _, s := range doc.Components.Schemas {
			if s == nil {
				continue
			}
			if s.Ref != "" && s.Value == nil {
				add(s.Ref)
				continue
			}
			// Discriminator mapping targets are internal $refs that
			// kin-openapi deliberately does NOT resolve (it stores them
			// as plain strings with no SchemaRef.Value), so a mapping
			// pointing at a missing schema slips past both the loader's
			// own ref resolution and the nil-Value checks above. Left
			// unchecked it would emit, at the union stage, a Go type
			// referencing an undefined name — the I-REF failure mode.
			// Jira declares all its discriminators on top-level component
			// schemas, so checking them here covers the reachable class.
			if s.Value != nil && s.Value.Discriminator != nil {
				for _, target := range s.Value.Discriminator.Mapping {
					// MappingRef stores the target as a plain string in
					// .Ref with .Value left nil (it is never resolved).
					if !discriminatorTargetResolves(doc, target.Ref) {
						add(target.Ref)
					}
				}
			}
		}
	}
	if doc.Paths != nil {
		for _, item := range doc.Paths.Map() {
			if item == nil {
				continue
			}
			for _, op := range item.Operations() {
				if op == nil {
					continue
				}
				for _, p := range op.Parameters {
					if p != nil && p.Ref != "" && p.Value == nil {
						add(p.Ref)
					}
				}
				if op.RequestBody != nil && op.RequestBody.Ref != "" && op.RequestBody.Value == nil {
					add(op.RequestBody.Ref)
				}
				if op.Responses != nil {
					for _, r := range op.Responses.Map() {
						if r != nil && r.Ref != "" && r.Value == nil {
							add(r.Ref)
						}
					}
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// discriminatorTargetResolves reports whether a discriminator mapping
// target names a known component schema. Targets are either a bare
// schema name or an internal "#/components/schemas/Name" ref; the final
// path segment is the schema name in both forms. External refs (those
// containing "://") are out of scope — external refs are disabled — and
// are treated as resolving so they never false-positive.
func discriminatorTargetResolves(doc *openapi3.T, target string) bool {
	if target == "" || strings.Contains(target, "://") {
		return true
	}
	name := target
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if doc.Components == nil {
		return false
	}
	_, ok := doc.Components.Schemas[name]
	return ok
}

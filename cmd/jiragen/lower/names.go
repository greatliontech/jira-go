package lower

import (
	"fmt"
	"os"
	"strconv"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
)

// ResolveNames is the final collision-resolution pass. It walks every
// exported identifier the generator emits (Decl names, method names per
// resource, enum constants across the package) and renames duplicates with
// deterministic numeric suffixes (V2, V3, ...), propagating Decl renames
// through every type reference in the IR. Warnings go to stderr.
//
// Schema Go names are already deduped at build time (reserveSchemaNames), so
// this pass mainly catches collisions introduced by lowering (e.g. a
// readOnly Input clone whose name clashes) and method/enum-const collisions
// within their scopes.
func ResolveNames(spec *ir.Spec) {
	resolveDeclNames(spec)
	resolveMethodNames(spec)
	resolveEnumConstantNames(spec)
}

// resolveDeclNames asserts that Decl Go names are globally unique. They are
// made unique at build time (build.reserveSchemaNames, inline-promotion
// uniqueName) and by ReadOnly's clone uniqueName, so a duplicate here is a
// generator invariant violation — and a *name*-based reference rewrite
// cannot tell which of two same-named decls a Named reference meant. Fail
// loudly rather than silently corrupt references.
func resolveDeclNames(spec *ir.Spec) {
	seen := map[string]bool{}
	for _, d := range spec.Decls {
		if seen[d.Name] {
			panic("jiragen: duplicate decl name after build: " + d.Name +
				" — the schema/clone Go-name dedup invariant is broken")
		}
		seen[d.Name] = true
	}
}

func resolveMethodNames(spec *ir.Spec) {
	for _, r := range spec.Resources {
		used := map[string]bool{}
		for _, m := range r.Methods {
			if !used[m.Name] {
				used[m.Name] = true
				continue
			}
			newName := suffixed(m.Name, used)
			fmt.Fprintf(os.Stderr, "jiragen: method name collision on %s: %s renamed to %s\n", r.Name, m.Name, newName)
			m.Name = newName
			used[newName] = true
		}
	}
}

func resolveEnumConstantNames(spec *ir.Spec) {
	used := map[string]bool{}
	// Enum constants share the package namespace with type names, so seed
	// the used set with every Decl name to prevent a const shadowing a type.
	// Const names are not referenced by the IR (only by user code), so a
	// rename needs no reference rewrite.
	for _, d := range spec.Decls {
		used[d.Name] = true
	}
	for _, d := range spec.Decls {
		if d.Kind != ir.DeclEnum {
			continue
		}
		for i := range d.EnumValues {
			ev := &d.EnumValues[i]
			if !used[ev.GoName] {
				used[ev.GoName] = true
				continue
			}
			newName := suffixed(ev.GoName, used)
			fmt.Fprintf(os.Stderr, "jiragen: enum const collision: %s renamed to %s\n", ev.GoName, newName)
			ev.GoName = newName
			used[newName] = true
		}
	}
}

func suffixed(base string, used map[string]bool) string {
	for i := 2; ; i++ {
		candidate := base + "V" + strconv.Itoa(i)
		if !used[candidate] {
			return candidate
		}
	}
}

package lower

import "github.com/greatliontech/jira-go/cmd/jiragen/ir"

// PromoteOptionalStructs wraps optional fields whose type resolves to
// another struct Decl in pointers. Without this, the json:",omitempty" tag
// the emitter writes is a no-op for value-typed structs (encoding/json only
// suppresses empty pointers / slices / maps), so an unset optional
// sub-struct serialises as an empty object and the API rejects the payload.
//
// Rules: only Required=false fields; only bare named-struct types (already
// pointer/slice/map shapes are left alone). Idempotent.
func PromoteOptionalStructs(spec *ir.Spec) {
	by := indexDecls(spec.Decls)
	for _, d := range spec.Decls {
		if d.Kind != ir.DeclStruct {
			continue
		}
		for _, f := range d.Fields {
			if f.Required || f.Type == nil {
				continue
			}
			if shouldPromote(f.Type, by) {
				f.Type = ir.Pointer(f.Type)
			}
		}
	}
}

func shouldPromote(t *ir.Type, by map[string]*ir.Decl) bool {
	if t == nil || t.IsPointer() || t.IsSlice() || t.Kind == ir.KindMap {
		return false
	}
	if !t.IsNamed() {
		return false
	}
	d := by[t.Name]
	return d != nil && d.Kind == ir.DeclStruct
}

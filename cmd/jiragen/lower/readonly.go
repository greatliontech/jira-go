package lower

import (
	"strconv"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
)

// ReadOnly handles schemas used as both request bodies and responses where
// some fields are marked readOnly. For each shared struct with readOnly
// fields it clones the struct with those fields stripped, names the clone
// "<Original>Input", and re-points the affected Method.BodyParam at it.
// Schemas used only as request bodies keep their readOnly fields (the server
// ignores extras). This is the request/response split (invariant I-READONLY)
// and matters for Jira, where readOnly is pervasive on shared schemas.
func ReadOnly(spec *ir.Spec) {
	declByName := indexDecls(spec.Decls)
	requestUses := map[string]int{}
	responseUses := map[string]int{}

	collect := func(t *ir.Type, into map[string]int) {
		visited := map[string]bool{}
		var walk func(*ir.Type)
		walk = func(t *ir.Type) {
			if t == nil {
				return
			}
			switch t.Kind {
			case ir.KindNamed:
				if visited[t.Name] {
					return
				}
				visited[t.Name] = true
				into[t.Name]++
				if d, ok := declByName[t.Name]; ok && d.Kind == ir.DeclStruct {
					for _, f := range d.Fields {
						walk(f.Type)
					}
				}
			case ir.KindPointer, ir.KindSlice:
				walk(t.Elem)
			case ir.KindMap:
				walk(t.Key)
				walk(t.Val)
			}
		}
		walk(t)
	}

	for _, r := range spec.Resources {
		for _, m := range r.Methods {
			if m.BodyParam != nil {
				collect(m.BodyParam.Type, requestUses)
			}
			if m.Returns != nil {
				collect(m.Returns, responseUses)
			}
		}
	}

	clones := map[string]string{} // original Go name -> clone name
	// Walk decls in order for deterministic clone-name assignment.
	for _, d := range spec.Decls {
		name := d.Name
		if requestUses[name] == 0 || responseUses[name] == 0 {
			continue
		}
		if d.Kind != ir.DeclStruct || !hasReadOnly(d) {
			continue
		}
		cloneName := uniqueName(declByName, name+"Input")
		clone := cloneStripReadOnly(d, cloneName)
		spec.Decls = append(spec.Decls, clone)
		declByName[cloneName] = clone
		clones[name] = cloneName
	}
	if len(clones) == 0 {
		return
	}

	// Re-point nested references inside each clone to the cloned
	// (input-shaped) types, so an Input struct omits readOnly fields all the
	// way down — not just at the top level. (A nested struct that is
	// request-only, hence has no clone, keeps its readOnly fields; the
	// server ignores the extras.)
	var repoint func(*ir.Type) *ir.Type
	repoint = func(t *ir.Type) *ir.Type {
		if t == nil {
			return nil
		}
		switch t.Kind {
		case ir.KindNamed:
			if cn, ok := clones[t.Name]; ok {
				return ir.Named(cn)
			}
		case ir.KindPointer:
			if e := repoint(t.Elem); e != t.Elem {
				return ir.Pointer(e)
			}
		case ir.KindSlice:
			if e := repoint(t.Elem); e != t.Elem {
				return ir.Slice(e)
			}
		case ir.KindMap:
			if nk, nv := repoint(t.Key), repoint(t.Val); nk != t.Key || nv != t.Val {
				return ir.Map(nk, nv)
			}
		}
		return t
	}
	for _, cloneName := range clones {
		clone := declByName[cloneName]
		for _, f := range clone.Fields {
			f.Type = repoint(f.Type)
		}
		if clone.ExtraMap != nil {
			clone.ExtraMap = repoint(clone.ExtraMap)
		}
	}

	// Re-point every Method.BodyParam.Type that referenced a cloned Decl.
	// Only the top-level body type switches; nested references inside the
	// clone's own field types stay pointing at the response-shaped originals.
	for _, r := range spec.Resources {
		for _, m := range r.Methods {
			if m.BodyParam == nil {
				continue
			}
			if name := topNamed(m.BodyParam.Type); name != "" {
				if cloneName, ok := clones[name]; ok {
					m.BodyParam.Type = ir.Named(cloneName)
				}
			}
		}
	}
}

func hasReadOnly(d *ir.Decl) bool {
	for _, f := range d.Fields {
		if f.ReadOnly {
			return true
		}
	}
	return false
}

func cloneStripReadOnly(orig *ir.Decl, newName string) *ir.Decl {
	out := &ir.Decl{
		Name:                newName,
		Doc:                 orig.Doc,
		Kind:                ir.DeclStruct,
		AnyOfRequiredGroups: orig.AnyOfRequiredGroups,
		ImplementsUnions:    orig.ImplementsUnions,
		MultipartEncoder:    orig.MultipartEncoder,
		ExtraMap:            orig.ExtraMap,
	}
	for _, f := range orig.Fields {
		if f.ReadOnly {
			continue
		}
		fc := *f
		out.Fields = append(out.Fields, &fc)
	}
	return out
}

// topNamed returns the Decl name a top-level body type points at (named or
// pointer-to-named), or "".
func topNamed(t *ir.Type) string {
	if t == nil {
		return ""
	}
	if t.IsPointer() {
		if t.Elem != nil && t.Elem.IsNamed() {
			return t.Elem.Name
		}
		return ""
	}
	if t.IsNamed() {
		return t.Name
	}
	return ""
}

func uniqueName(declByName map[string]*ir.Decl, base string) string {
	if _, taken := declByName[base]; !taken {
		return base
	}
	for i := 2; ; i++ {
		c := base + strconv.Itoa(i)
		if _, taken := declByName[c]; !taken {
			return c
		}
	}
}

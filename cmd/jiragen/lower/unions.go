package lower

import "github.com/greatliontech/jira-go/cmd/jiragen/ir"

// Unions wires every union-variant struct back to the union(s) it belongs
// to: ImplementsUnions for the marker method, and (for wire-tagged unions)
// UnionDispatch so MarshalJSON injects the discriminator value.
//
// Pre-conditions (from build): DeclInterface entries carry MarkerMethod and
// Variants; wire-tagged interfaces carry Discriminator.PropertyName and each
// Variant.Tag is the wire value.
//
// Post-conditions: every variant struct's ImplementsUnions includes the
// interface name(s); wire-tagged variants have UnionDispatch set.
func Unions(spec *ir.Spec) {
	declByName := indexDecls(spec.Decls)

	markerImpls := map[string][]string{}
	dispatch := map[string]*ir.UnionLink{}

	var propagate func(unionName string, parentMarkers []string)
	propagate = func(unionName string, parentMarkers []string) {
		union := declByName[unionName]
		if union == nil || union.Kind != ir.DeclInterface {
			return
		}
		myMarkers := append([]string(nil), parentMarkers...)
		myMarkers = append(myMarkers, union.Name)
		for _, v := range union.Variants {
			variant := declByName[v.GoName]
			if variant == nil {
				continue
			}
			switch variant.Kind {
			case ir.DeclStruct:
				for _, m := range myMarkers {
					markerImpls[v.GoName] = appendUnique(markerImpls[v.GoName], m)
				}
				if union.Discriminator != nil {
					dispatch[v.GoName] = &ir.UnionLink{
						UnionName:    union.Name,
						PropertyName: union.Discriminator.PropertyName,
						Value:        v.Tag,
					}
				}
			case ir.DeclInterface:
				for _, m := range myMarkers {
					variant.ImplementsUnions = appendUnique(variant.ImplementsUnions, m)
				}
				propagate(v.GoName, myMarkers)
			}
		}
	}

	// Seed from every top-level interface (one not itself a variant).
	isVariant := map[string]bool{}
	for _, d := range spec.Decls {
		if d.Kind != ir.DeclInterface {
			continue
		}
		for _, v := range d.Variants {
			isVariant[v.GoName] = true
		}
	}
	for _, d := range spec.Decls {
		if d.Kind != ir.DeclInterface || isVariant[d.Name] {
			continue
		}
		propagate(d.Name, nil)
	}

	for name, markers := range markerImpls {
		decl := declByName[name]
		if decl == nil {
			continue
		}
		for _, m := range markers {
			decl.ImplementsUnions = appendUnique(decl.ImplementsUnions, m)
		}
	}
	for name, link := range dispatch {
		if d := declByName[name]; d != nil {
			d.UnionDispatch = link
			// Drop any explicit field whose JSON name is the discriminator
			// property: the emitter's MarshalJSON injects the tag, and a
			// same-named field would shadow-compete on decode.
			d.Fields = dropFieldByJSONName(d.Fields, link.PropertyName)
		}
	}
}

func dropFieldByJSONName(fields []*ir.Field, jsonName string) []*ir.Field {
	out := fields[:0]
	for _, f := range fields {
		if f.JSONName == jsonName {
			continue
		}
		out = append(out, f)
	}
	return out
}

func indexDecls(decls []*ir.Decl) map[string]*ir.Decl {
	out := make(map[string]*ir.Decl, len(decls))
	for _, d := range decls {
		out[d.Name] = d
	}
	return out
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

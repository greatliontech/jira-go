package emit

import (
	"fmt"
	"strings"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
)

// writeTypesFile emits gen_types.go: the APIVersion const plus every Decl
// and the union codecs they need.
func writeTypesFile(spec *ir.Spec) string {
	w := newFileWriter(spec.Package, nil)
	if spec.APIVersion != "" {
		w.printf("// APIVersion is the OpenAPI info.version this client was generated against.\nconst APIVersion = %q\n\n", spec.APIVersion)
	}
	unionNames := map[string]bool{}
	for _, d := range spec.Decls {
		if d.Kind == ir.DeclInterface {
			unionNames[d.Name] = true
		}
	}
	for _, d := range spec.Decls {
		writeDecl(w, d, unionNames)
	}
	return w.buf.String()
}

func writeDecl(w *fileWriter, d *ir.Decl, unionNames map[string]bool) {
	switch d.Kind {
	case ir.DeclAlias:
		writeAlias(w, d)
	case ir.DeclEnum:
		writeEnum(w, d)
	case ir.DeclStruct:
		writeStruct(w, d, unionNames)
	case ir.DeclInterface:
		writeInterface(w, d)
	}
}

func writeAlias(w *fileWriter, d *ir.Decl) {
	w.docComment(d.Name, d.Doc)
	w.printf("type %s = %s\n\n", d.Name, d.AliasTarget.GoExpr())
}

func writeEnum(w *fileWriter, d *ir.Decl) {
	w.docComment(d.Name, d.Doc)
	w.printf("type %s %s\n\n", d.Name, d.EnumBase.GoExpr())
	if len(d.EnumValues) == 0 {
		return
	}
	w.write("const (\n")
	for _, v := range d.EnumValues {
		if v.Doc != "" {
			w.printf("\t// %s.\n", v.Doc)
		}
		switch x := v.Value.(type) {
		case string:
			w.printf("\t%s %s = %q\n", v.GoName, d.Name, x)
		case int:
			w.printf("\t%s %s = %d\n", v.GoName, d.Name, x)
		case int32:
			w.printf("\t%s %s = %d\n", v.GoName, d.Name, x)
		case int64:
			w.printf("\t%s %s = %d\n", v.GoName, d.Name, x)
		}
	}
	w.write(")\n\n")
}

func writeStruct(w *fileWriter, d *ir.Decl, unionNames map[string]bool) {
	w.docComment(d.Name, d.Doc)
	w.printf("type %s struct {\n", d.Name)
	for i, f := range d.Fields {
		if i > 0 {
			w.write("\n")
		}
		writeFieldDoc(w, f)
		w.printf("\t%s %s `json:%q`\n", f.GoName, f.Type.GoExpr(), jsonTag(f))
	}
	if d.ExtraMap != nil {
		if len(d.Fields) > 0 {
			w.write("\n")
		}
		w.write("\t// Extra captures any additional JSON properties not listed above.\n")
		w.printf("\tExtra map[string]%s `json:\"-\"`\n", d.ExtraMap.GoExpr())
	}
	w.write("}\n\n")
	for _, union := range d.ImplementsUnions {
		w.printf("func (%s) is%s() {}\n\n", d.Name, union)
	}
	switch {
	case d.UnionDispatch != nil && d.ExtraMap != nil:
		panic("jiragen: struct " + d.Name + " has both UnionDispatch and ExtraMap; codegen would produce conflicting MarshalJSON methods")
	case d.UnionDispatch != nil:
		writeWireTaggedMarshal(w, d)
	case d.ExtraMap != nil:
		writeExtraMapCodec(w, d)
	}
	// A struct with union-interface fields needs a custom UnmarshalJSON to
	// route those fields through their decodeX helper — encoding/json cannot
	// populate a non-empty interface and would error out the whole decode.
	// ExtraMap structs (which have their own UnmarshalJSON) carry no union
	// fields, so the two never collide.
	if d.ExtraMap == nil {
		writeUnionFieldUnmarshal(w, d, unionNames)
	}
	if d.QueryParamsEncoder {
		writeQueryParamsEncoder(w, d)
		writeApplyDefaults(w, d)
	}
}

// unionFieldType returns the union interface name a field's type ultimately
// references (peeling pointer/slice), or "" if the field is not a union.
func unionFieldType(t *ir.Type, unionNames map[string]bool) string {
	for t != nil && (t.IsPointer() || t.IsSlice()) {
		t = t.Elem
	}
	if t != nil && t.IsNamed() && unionNames[t.Name] {
		return t.Name
	}
	return ""
}

// writeUnionFieldUnmarshal emits UnmarshalJSON for a struct that has one or
// more union-typed fields: it shadows each union field with a
// json.RawMessage in an aux struct, decodes the rest via the embedded alias,
// then decodes each union field through its decodeX helper.
func writeUnionFieldUnmarshal(w *fileWriter, d *ir.Decl, unionNames map[string]bool) {
	var ufs []*ir.Field
	for _, f := range d.Fields {
		if unionFieldType(f.Type, unionNames) != "" {
			ufs = append(ufs, f)
		}
	}
	if len(ufs) == 0 {
		return
	}
	w.printf("// UnmarshalJSON decodes %s, routing its union-typed field(s) through\n", d.Name)
	w.write("// their dispatch decoder (encoding/json cannot populate an interface).\n")
	w.printf("func (v *%s) UnmarshalJSON(data []byte) error {\n", d.Name)
	w.printf("\ttype alias %s\n", d.Name)
	w.write("\taux := struct {\n\t\t*alias\n")
	for _, f := range ufs {
		if f.Type.IsSlice() {
			w.printf("\t\t%s []json.RawMessage `json:%q`\n", f.GoName, f.JSONName)
		} else {
			w.printf("\t\t%s json.RawMessage `json:%q`\n", f.GoName, f.JSONName)
		}
	}
	w.write("\t}{alias: (*alias)(v)}\n")
	w.write("\tif err := json.Unmarshal(data, &aux); err != nil {\n\t\treturn err\n\t}\n")
	for _, f := range ufs {
		un := unionFieldType(f.Type, unionNames)
		if f.Type.IsSlice() {
			w.printf("\tif aux.%s != nil {\n", f.GoName)
			w.printf("\t\tv.%s = make([]%s, 0, len(aux.%s))\n", f.GoName, un, f.GoName)
			w.printf("\t\tfor _, raw := range aux.%s {\n", f.GoName)
			w.printf("\t\t\tu, err := decode%s(raw)\n", un)
			w.write("\t\t\tif err != nil {\n\t\t\t\treturn err\n\t\t\t}\n")
			w.printf("\t\t\tv.%s = append(v.%s, u)\n", f.GoName, f.GoName)
			w.write("\t\t}\n\t}\n")
		} else {
			w.printf("\tif len(aux.%s) > 0 {\n", f.GoName)
			w.printf("\t\tu, err := decode%s(aux.%s)\n", un, f.GoName)
			w.write("\t\tif err != nil {\n\t\t\treturn err\n\t\t}\n")
			w.printf("\t\tv.%s = u\n", f.GoName)
			w.write("\t}\n")
		}
	}
	w.write("\treturn nil\n}\n\n")
}

// writeApplyDefaults emits ApplyDefaults on a Params struct when at least
// one field carries a machine-readable default. Each assignment guards on
// the zero value so an explicitly-set value isn't overwritten.
func writeApplyDefaults(w *fileWriter, d *ir.Decl) {
	hasDefault := false
	for _, f := range d.Fields {
		if f.DefaultLiteral != "" {
			hasDefault = true
			break
		}
	}
	if !hasDefault {
		return
	}
	w.printf("// ApplyDefaults sets each spec-declared default on a field of %s that\n", d.Name)
	w.write("// is still at its Go zero value. A nil receiver is a no-op.\n")
	w.printf("func (p *%s) ApplyDefaults() {\n", d.Name)
	w.write("\tif p == nil {\n\t\treturn\n\t}\n")
	for _, f := range d.Fields {
		if f.DefaultLiteral == "" {
			continue
		}
		cond := defaultZeroCond(f)
		if cond == "" {
			continue
		}
		w.printf("\tif %s {\n\t\tp.%s = %s\n\t}\n", cond, f.GoName, f.DefaultLiteral)
	}
	w.write("}\n\n")
}

func defaultZeroCond(f *ir.Field) string {
	t := f.Type
	if t == nil || t.IsPointer() {
		return ""
	}
	if t.Kind == ir.KindPrim {
		switch t.Name {
		case "string", "json.Number":
			return "p." + f.GoName + ` == ""`
		case "int", "int32", "int64", "float32", "float64":
			return "p." + f.GoName + " == 0"
		}
	}
	if t.Kind == ir.KindNamed {
		return "p." + f.GoName + ` == ""`
	}
	return ""
}

// writeQueryParamsEncoder emits encode() url.Values for a generated
// <Op>Params struct. Each non-zero field renders one key=value pair; arrays
// expand into repeated entries (style=form, explode=true — Jira's default).
func writeQueryParamsEncoder(w *fileWriter, d *ir.Decl) {
	w.printf("// encode serializes %s into URL query values.\n", d.Name)
	w.printf("func (p *%s) encode() url.Values {\n", d.Name)
	w.write("\tif p == nil { return nil }\n")
	w.write("\tq := url.Values{}\n")
	for _, f := range d.Fields {
		expr := "p." + f.GoName
		if f.Type.IsSlice() {
			conv := queryStringify(f.Type.Elem, "v")
			w.printf("\tfor _, v := range %s {\n", expr)
			w.printf("\t\tq.Add(%q, %s)\n", f.JSONName, conv)
			w.write("\t}\n")
			continue
		}
		conv := queryStringify(f.Type, expr)
		if f.Required {
			w.printf("\tq.Set(%q, %s)\n", f.JSONName, conv)
			continue
		}
		guard := isSet(f.Type, expr)
		if guard == "" {
			w.printf("\tq.Set(%q, %s)\n", f.JSONName, conv)
			continue
		}
		w.printf("\tif %s {\n", guard)
		w.printf("\t\tq.Set(%q, %s)\n", f.JSONName, conv)
		if f.DefaultLiteral != "" {
			w.write("\t} else {\n")
			w.printf("\t\tq.Set(%q, %s)\n", f.JSONName, queryStringify(f.Type, "("+f.DefaultLiteral+")"))
		}
		w.write("\t}\n")
	}
	w.write("\treturn q\n}\n\n")
}

// queryStringify renders a Go expression converting a typed scalar to the
// string written into url.Values.
func queryStringify(t *ir.Type, expr string) string {
	if t == nil {
		return expr
	}
	switch t.Shape() {
	case ir.ShapePointer:
		return queryStringify(t.Elem, "*"+expr)
	case ir.ShapeString:
		return expr
	case ir.ShapeBool:
		return "strconv.FormatBool(" + expr + ")"
	case ir.ShapeInt:
		return "strconv.FormatInt(int64(" + expr + "), 10)"
	case ir.ShapeFloat:
		return "strconv.FormatFloat(float64(" + expr + "), 'g', -1, 64)"
	case ir.ShapeJSONNumber:
		return "string(" + expr + ")"
	case ir.ShapeNamedString:
		// fmt.Sprint renders both string-backed and int-backed named enums
		// correctly (string(intEnum) would yield a rune).
		return "fmt.Sprint(" + expr + ")"
	}
	if t.Kind == ir.KindPrim {
		switch t.Name {
		case "core.DateTime":
			return expr + `.Format("2006-01-02T15:04:05.000-0700")`
		case "core.Date":
			return expr + `.Format("2006-01-02")`
		}
	}
	return "fmt.Sprint(" + expr + ")"
}

func writeInterface(w *fileWriter, d *ir.Decl) {
	w.docComment(d.Name, d.Doc)
	if len(d.Variants) > 0 {
		w.write("// Variants:\n")
		for _, v := range d.Variants {
			w.printf("//   - %s → %s\n", v.Tag, v.GoName)
		}
	}
	w.printf("type %s interface {\n", d.Name)
	w.printf("\t%s()\n", d.MarkerMethod)
	for _, parent := range d.ImplementsUnions {
		w.printf("\tis%s()\n", parent)
	}
	w.write("}\n\n")
	if d.Discriminator != nil {
		writeWireTaggedDecoder(w, d)
	} else {
		writeProbeDecoder(w, d)
	}
}

// writeWireTaggedMarshal emits MarshalJSON on a variant struct so the
// discriminator property appears alongside the variant's fields.
func writeWireTaggedMarshal(w *fileWriter, d *ir.Decl) {
	link := d.UnionDispatch
	w.printf("// MarshalJSON injects the %q tag (%q) so the server can dispatch this\n", link.PropertyName, link.Value)
	w.printf("// %s variant.\n", link.UnionName)
	w.printf("func (v %s) MarshalJSON() ([]byte, error) {\n", d.Name)
	w.printf("\ttype alias %s\n", d.Name)
	w.write("\treturn json.Marshal(struct {\n")
	w.printf("\t\tT string `json:%q`\n", link.PropertyName)
	w.write("\t\talias\n")
	w.write("\t}{\n")
	w.printf("\t\tT:     %q,\n", link.Value)
	w.write("\t\talias: alias(v),\n")
	w.write("\t})\n")
	w.write("}\n\n")
}

// writeWireTaggedDecoder emits decode<Union>(data) for a wire-tagged union.
func writeWireTaggedDecoder(w *fileWriter, d *ir.Decl) {
	link := d.Discriminator
	w.printf("// decode%s reads the %q discriminator and decodes into the matching\n", d.Name, link.PropertyName)
	w.write("// variant. JSON null returns (nil, nil).\n")
	w.printf("func decode%s(data []byte) (%s, error) {\n", d.Name, d.Name)
	w.write("\tif len(data) == 0 || string(data) == \"null\" {\n\t\treturn nil, nil\n\t}\n")
	w.write("\tvar tag struct {\n")
	w.printf("\t\tT string `json:%q`\n", link.PropertyName)
	w.write("\t}\n")
	w.write("\tif err := json.Unmarshal(data, &tag); err != nil {\n\t\treturn nil, err\n\t}\n")
	w.write("\tswitch tag.T {\n")
	for _, v := range d.Variants {
		w.printf("\tcase %q:\n", v.Tag)
		w.printf("\t\tvar out %s\n", v.GoName)
		w.write("\t\tif err := json.Unmarshal(data, &out); err != nil {\n\t\t\treturn nil, err\n\t\t}\n")
		w.write("\t\treturn out, nil\n")
	}
	w.write("\t}\n")
	w.printf("\treturn nil, fmt.Errorf(\"unknown %s tag: %%q\", tag.T)\n", d.Name)
	w.write("}\n\n")
}

// writeProbeDecoder emits decode<Union>(data) for an untagged union: probes
// variants by required-field presence, in order.
func writeProbeDecoder(w *fileWriter, d *ir.Decl) {
	w.printf("// decode%s tries each variant in order, picking the first whose\n", d.Name)
	w.write("// required fields are all present on the wire.\n")
	w.printf("func decode%s(data []byte) (%s, error) {\n", d.Name, d.Name)
	w.write("\tif len(data) == 0 || string(data) == \"null\" {\n\t\treturn nil, nil\n\t}\n")
	w.write("\tvar probe map[string]json.RawMessage\n")
	w.write("\tif err := json.Unmarshal(data, &probe); err != nil {\n\t\treturn nil, err\n\t}\n")
	for _, v := range d.Variants {
		if len(v.RequiredProbe) == 0 {
			continue
		}
		conds := make([]string, 0, len(v.RequiredProbe))
		for _, k := range v.RequiredProbe {
			conds = append(conds, fmt.Sprintf("validate.HasJSONKey(probe, %q)", k))
		}
		w.printf("\tif %s {\n", strings.Join(conds, " && "))
		w.printf("\t\tvar out %s\n", v.GoName)
		w.write("\t\tif err := json.Unmarshal(data, &out); err != nil {\n\t\t\treturn nil, err\n\t\t}\n")
		w.write("\t\treturn out, nil\n")
		w.write("\t}\n")
	}
	if len(d.Variants) > 0 {
		w.printf("\tvar out %s\n", d.Variants[0].GoName)
		w.write("\tif err := json.Unmarshal(data, &out); err != nil {\n\t\treturn nil, err\n\t}\n")
		w.write("\treturn out, nil\n")
	} else {
		w.write("\treturn nil, nil\n")
	}
	w.write("}\n\n")
}

// writeExtraMapCodec emits MarshalJSON / UnmarshalJSON on a struct with an
// Extra catch-all map.
func writeExtraMapCodec(w *fileWriter, d *ir.Decl) {
	w.printf("// MarshalJSON serializes %s with Extra merged into the JSON object.\n", d.Name)
	w.printf("func (v %s) MarshalJSON() ([]byte, error) {\n", d.Name)
	w.printf("\ttype alias %s\n", d.Name)
	w.write("\tbase, err := json.Marshal(alias(v))\n")
	w.write("\tif err != nil { return nil, err }\n")
	w.write("\tvar out map[string]json.RawMessage\n")
	w.write("\tif err := json.Unmarshal(base, &out); err != nil { return nil, err }\n")
	w.write("\tdelete(out, \"-\")\n")
	w.write("\tfor k, val := range v.Extra {\n")
	w.write("\t\traw, err := json.Marshal(val)\n")
	w.write("\t\tif err != nil { return nil, err }\n")
	w.write("\t\tout[k] = raw\n")
	w.write("\t}\n")
	w.write("\treturn json.Marshal(out)\n")
	w.write("}\n\n")

	w.printf("// UnmarshalJSON deserializes %s, splitting unknown keys into Extra.\n", d.Name)
	w.printf("func (v *%s) UnmarshalJSON(data []byte) error {\n", d.Name)
	w.printf("\ttype alias %s\n", d.Name)
	w.write("\tvar tmp alias\n")
	w.write("\tif err := json.Unmarshal(data, &tmp); err != nil { return err }\n")
	w.write("\tvar raw map[string]json.RawMessage\n")
	w.write("\tif err := json.Unmarshal(data, &raw); err != nil { return err }\n")
	for _, f := range d.Fields {
		w.printf("\tdelete(raw, %q)\n", f.JSONName)
	}
	w.printf("\textra := make(map[string]%s, len(raw))\n", d.ExtraMap.GoExpr())
	w.write("\tfor k, val := range raw {\n")
	w.printf("\t\tvar vv %s\n", d.ExtraMap.GoExpr())
	w.write("\t\tif err := json.Unmarshal(val, &vv); err != nil { return err }\n")
	w.write("\t\textra[k] = vv\n")
	w.write("\t}\n")
	w.write("\t*v = " + d.Name + "(tmp)\n")
	w.write("\tv.Extra = extra\n")
	w.write("\treturn nil\n")
	w.write("}\n\n")
}

// isSet renders a Go boolean that's true when expr of type t is set.
func isSet(t *ir.Type, expr string) string {
	if t == nil {
		return "true"
	}
	switch t.Shape() {
	case ir.ShapePointer:
		return expr + " != nil"
	case ir.ShapeSlice, ir.ShapeMap:
		return "len(" + expr + ") > 0"
	case ir.ShapeString, ir.ShapeJSONNumber, ir.ShapeNamedString:
		return expr + ` != ""`
	case ir.ShapeInt, ir.ShapeFloat:
		return expr + " != 0"
	case ir.ShapeBool:
		return expr
	}
	if t.Kind == ir.KindPrim && (t.Name == "core.DateTime" || t.Name == "core.Date") {
		return "!" + expr + ".IsZero()"
	}
	return "true"
}

func jsonTag(f *ir.Field) string {
	if f.Required {
		return f.JSONName
	}
	return f.JSONName + ",omitempty"
}

func writeFieldDoc(w *fileWriter, f *ir.Field) {
	if f.Doc != "" {
		w.printf("\t// %s\n", f.Doc)
	}
	switch {
	case f.ReadOnly && f.WriteOnly:
		w.write("\t//\n\t// Read/write-only flags conflict in the spec; treating as advisory.\n")
	case f.ReadOnly:
		w.write("\t//\n\t// Read-only: populated by the server; any value sent by the client is ignored.\n")
	case f.WriteOnly:
		w.write("\t//\n\t// Write-only: accepted on requests but never echoed in responses.\n")
	}
	if f.DefaultDoc != "" {
		w.write("\t//\n")
		w.printf("\t// %s\n", f.DefaultDoc)
	}
	if f.Deprecated != "" {
		w.write("\t//\n")
		w.printf("\t// Deprecated: %s\n", f.Deprecated)
	}
}

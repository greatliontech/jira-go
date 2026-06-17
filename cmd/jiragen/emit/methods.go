package emit

import (
	"strings"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/names"
)

// writeResourceFile emits gen_<resource>.go: the resource struct, its
// methods, and the pagination iterators.
func writeResourceFile(spec *ir.Spec, r *ir.Resource) string {
	w := newFileWriter(spec.Package, nil)
	w.printf("// %s groups the %s endpoints.\n", r.Name, r.Name)
	w.printf("type %s struct {\n\tt *transport.Transport\n}\n\n", r.Name)
	for _, m := range r.Methods {
		writeMethod(w, spec, m)
		if m.Pagination != nil {
			writePaginationMethod(w, m)
		}
	}
	return w.buf.String()
}

func writeMethod(w *fileWriter, spec *ir.Spec, m *ir.Method) {
	if len(m.Doc) > 0 {
		w.printf("// %s %s\n", m.Name, lower1(m.Doc[0]))
		for _, line := range m.Doc[1:] {
			if line == "" {
				w.write("//\n")
				continue
			}
			w.printf("// %s\n", line)
		}
	} else {
		w.printf("// %s performs the %s operation.\n", m.Name, m.Name)
	}
	if len(m.Scopes) > 0 {
		w.printf("//\n// Required OAuth2 scopes: %s\n", strings.Join(m.Scopes, ", "))
	}
	if m.Deprecated != "" {
		w.printf("//\n// Deprecated: %s\n", m.Deprecated)
	}
	w.printf("func (s *%s) %s(%s) %s {\n", m.Receiver, m.Name, methodParamList(m), methodReturnList(m))
	writePathParamValidators(w, spec, m)
	writeFieldValidators(w, m)
	writeHTTPCall(w, m)
	w.write("}\n\n")
}

func methodParamList(m *ir.Method) string {
	parts := []string{"ctx context.Context"}
	for _, p := range m.PathParams {
		parts = append(parts, p.Name+" "+p.Type.GoExpr())
	}
	for _, p := range m.HeaderParams {
		parts = append(parts, p.Name+" "+p.Type.GoExpr())
	}
	if m.HTTPCall.BodyKind == ir.BodyMultipart {
		parts = append(parts, multipartParams(m)...)
	} else if m.BodyParam != nil {
		parts = append(parts, m.BodyParam.Name+" "+m.BodyParam.Type.GoExpr())
	}
	if m.OptsParam != nil {
		parts = append(parts, m.OptsParam.Name+" "+m.OptsParam.Type.GoExpr())
	}
	return strings.Join(parts, ", ")
}

func methodReturnList(m *ir.Method) string {
	if m.Returns == nil {
		return "error"
	}
	expr := m.Returns.GoExpr()
	if !m.Returns.IsSlice() && !isInterfaceReturn(m) && !isRawBytesReturn(m) && !returnsByValue(m.Returns) {
		expr = "*" + expr
	}
	return "(" + expr + ", error)"
}

func isInterfaceReturn(m *ir.Method) bool {
	return m.HTTPCall.RespKind == ir.RespUnionTagged || m.HTTPCall.RespKind == ir.RespUnionProbe
}

func isRawBytesReturn(m *ir.Method) bool {
	return m.HTTPCall.RespKind == ir.RespRawBytes
}

// returnsByValue reports whether a JSON-value return type is returned by
// value rather than pointer-wrapped. Reference types (json.RawMessage, any)
// must not be wrapped, and a bare scalar reads better as (string, error) than
// (*string, error) — absence is conveyed by the error, not a nil pointer.
func returnsByValue(t *ir.Type) bool {
	switch t.GoExpr() {
	case "json.RawMessage", "any",
		"string", "bool",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64",
		"float32", "float64", "json.Number":
		return true
	}
	return false
}

// zeroForReturn returns the leading zero-value(s) (with trailing ", ") for a
// `return X, err` line, or "" for error-only methods.
func zeroForReturn(m *ir.Method) string {
	if m.Returns == nil {
		return ""
	}
	return zeroLiteral(m) + ", "
}

// zeroLiteral is the Go zero literal for a method's return value: nil for
// pointer-wrapped and reference returns, the scalar zero for by-value returns.
func zeroLiteral(m *ir.Method) string {
	if m.Returns == nil {
		return ""
	}
	if m.Returns.IsSlice() || isInterfaceReturn(m) || isRawBytesReturn(m) || !returnsByValue(m.Returns) {
		return "nil"
	}
	switch m.Returns.GoExpr() {
	case "string", "json.Number":
		return `""`
	case "bool":
		return "false"
	case "json.RawMessage", "any":
		return "nil"
	default:
		return "0"
	}
}

func writePathParamValidators(w *fileWriter, spec *ir.Spec, m *ir.Method) {
	zero := zeroForReturn(m)
	for _, p := range m.PathParams {
		// Only string-like path params have a meaningful empty check; an
		// integer id has no empty sentinel.
		if !p.Type.IsStringLike() {
			continue
		}
		wire := p.WireName
		if wire == "" {
			wire = p.Name
		}
		access := p.Name
		if p.Type.IsNamed() {
			access = "string(" + p.Name + ")"
		}
		w.printf("\tif %s == \"\" {\n", access)
		w.printf("\t\treturn %serrors.New(%q)\n", zero, spec.ErrPrefix+": "+wire+" is required")
		w.write("\t}\n")
		if p.Format == "uuid" {
			w.printf("\tif !validate.IsUUID(%s) {\n", access)
			w.printf("\t\treturn %serrors.New(%q)\n", zero, spec.ErrPrefix+": "+wire+" must be a valid UUID")
			w.write("\t}\n")
		}
	}
	for _, hp := range m.HeaderParams {
		if !hp.Required || hp.Type == nil || !hp.Type.IsStringLike() {
			continue
		}
		access := hp.Name
		if hp.Type.IsNamed() {
			access = "string(" + hp.Name + ")"
		}
		w.printf("\tif %s == \"\" {\n", access)
		w.printf("\t\treturn %serrors.New(%q)\n", zero, spec.ErrPrefix+": "+headerWireName(hp)+" is required")
		w.write("\t}\n")
	}
}

func writeFieldValidators(w *fileWriter, m *ir.Method) {
	zero := zeroForReturn(m)
	for _, v := range m.Validators {
		w.printf("\tif %s {\n", v.Cond)
		w.printf("\t\treturn %serrors.New(%q)\n", zero, v.Message)
		w.write("\t}\n")
	}
}

func writeHTTPCall(w *fileWriter, m *ir.Method) {
	pathExpr := renderPathExpr(m)
	if m.OptsParam != nil {
		w.printf("\tpath := %s\n", pathExpr)
		w.write("\tif q := opts.encode().Encode(); q != \"\" {\n\t\tpath += \"?\" + q\n\t}\n")
		pathExpr = "path"
	}
	switch {
	case m.HTTPCall.RespKind == ir.RespAsyncLocation:
		writeAsyncHTTPCall(w, m, pathExpr)
	case m.HTTPCall.RespKind == ir.RespRawBytes:
		writeStreamHTTPCall(w, m, pathExpr)
	case needsRaw(m):
		writeRawHTTPCall(w, m, pathExpr)
	default:
		writeJSONHTTPCall(w, m, pathExpr)
	}
}

// writeAsyncHTTPCall handles a 3xx async operation: it sends the request via
// DoLocation and returns a pollable *AsyncTask carrying the Location header.
func writeAsyncHTTPCall(w *fileWriter, m *ir.Method, pathExpr string) {
	w.write("\tr := transport.RawRequest{\n")
	if m.BodyParam != nil {
		w.printf("\t\tJSONBody: %s,\n", m.BodyParam.Name)
	}
	w.write("\t}\n")
	if len(m.HeaderParams) > 0 {
		w.write("\tr.Headers = http.Header{}\n")
		for _, hp := range m.HeaderParams {
			writeHeaderSet(w, hp)
		}
	}
	verb := "http.Method" + httpVerbWord(m.HTTPCall.Method)
	w.printf("\tloc, _, err := s.t.DoLocation(ctx, %s, %s, r)\n", verb, pathExpr)
	w.write("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	w.write("\treturn &AsyncTask{Location: loc}, nil\n")
}

// needsRaw reports whether a method must route through DoRaw rather than the
// plain JSON Do (because it attaches headers, sends a non-JSON or
// content-type-overridden body).
func needsRaw(m *ir.Method) bool {
	if len(m.HeaderParams) > 0 {
		return true
	}
	switch m.HTTPCall.BodyKind {
	case ir.BodyMultipart, ir.BodyRawStream:
		return true
	case ir.BodyJSON:
		return m.HTTPCall.BodyContentType != ""
	}
	return false
}

func writeJSONHTTPCall(w *fileWriter, m *ir.Method, pathExpr string) {
	verb := "http.Method" + httpVerbWord(m.HTTPCall.Method)
	bodyArg := "nil"
	if m.BodyParam != nil {
		bodyArg = m.BodyParam.Name
	}
	switch m.HTTPCall.RespKind {
	case ir.RespNone:
		w.printf("\treturn s.t.Do(ctx, %s, %s, %s, nil)\n", verb, pathExpr, bodyArg)
	case ir.RespJSONList:
		w.printf("\tvar out %s\n", m.HTTPCall.RespType.GoExpr())
		w.printf("\tif err := s.t.Do(ctx, %s, %s, %s, &out); err != nil {\n\t\treturn nil, err\n\t}\n", verb, pathExpr, bodyArg)
		w.write("\treturn out, nil\n")
	case ir.RespUnionTagged, ir.RespUnionProbe:
		w.write("\tvar raw json.RawMessage\n")
		w.printf("\tif err := s.t.Do(ctx, %s, %s, %s, &raw); err != nil {\n\t\treturn nil, err\n\t}\n", verb, pathExpr, bodyArg)
		w.printf("\treturn decode%s(raw)\n", m.HTTPCall.RespType.GoExpr())
	default: // RespJSONValue
		w.printf("\tvar out %s\n", m.HTTPCall.RespType.GoExpr())
		w.printf("\tif err := s.t.Do(ctx, %s, %s, %s, &out); err != nil {\n\t\treturn %serr\n\t}\n", verb, pathExpr, bodyArg, zeroForReturn(m))
		w.printf("\treturn %sout, nil\n", returnAmp(m.Returns))
	}
}

// multipartParams renders the typed method parameters for a multipart body.
// A single part with nothing after it (no opts) becomes variadic; otherwise
// a repeated part is a slice.
func multipartParams(m *ir.Method) []string {
	mps := m.HTTPCall.MultipartParts
	out := make([]string, 0, len(mps))
	canVariadic := len(mps) == 1 && m.OptsParam == nil
	for _, p := range mps {
		base := "FileUpload"
		if p.Kind == ir.MultipartField {
			base = "string"
			if p.ElemType != nil {
				base = p.ElemType.GoExpr()
			}
		}
		switch {
		case p.Repeated && canVariadic:
			out = append(out, p.ParamName+" ..."+base)
		case p.Repeated:
			out = append(out, p.ParamName+" []"+base)
		default:
			out = append(out, p.ParamName+" "+base)
		}
	}
	return out
}

// writeMultipartBuild emits the multipart-writer body (into buf via mw) for a
// BodyMultipart call, before the RawRequest is assembled.
func writeMultipartBuild(w *fileWriter, m *ir.Method) {
	zero := zeroForReturn(m)
	w.write("\tvar buf bytes.Buffer\n")
	w.write("\tmw := multipart.NewWriter(&buf)\n")
	for _, p := range m.HTTPCall.MultipartParts {
		switch p.Kind {
		case ir.MultipartFile:
			if p.Repeated {
				w.printf("\tfor _, f := range %s {\n", p.ParamName)
				w.printf("\t\tpw, err := mw.CreateFormFile(%q, f.Name)\n", p.FieldName)
				w.printf("\t\tif err != nil {\n\t\t\treturn %serr\n\t\t}\n", zero)
				w.printf("\t\tif _, err := io.Copy(pw, f.Content); err != nil {\n\t\t\treturn %serr\n\t\t}\n", zero)
				w.write("\t}\n")
			} else {
				w.printf("\tpw, err := mw.CreateFormFile(%q, %s.Name)\n", p.FieldName, p.ParamName)
				w.printf("\tif err != nil {\n\t\treturn %serr\n\t}\n", zero)
				w.printf("\tif _, err := io.Copy(pw, %s.Content); err != nil {\n\t\treturn %serr\n\t}\n", p.ParamName, zero)
			}
		case ir.MultipartField:
			if p.Repeated {
				w.printf("\tfor _, v := range %s {\n", p.ParamName)
				w.printf("\t\tif err := mw.WriteField(%q, %s); err != nil {\n\t\t\treturn %serr\n\t\t}\n", p.FieldName, queryStringify(p.ElemType, "v"), zero)
				w.write("\t}\n")
			} else {
				w.printf("\tif err := mw.WriteField(%q, %s); err != nil {\n\t\treturn %serr\n\t}\n", p.FieldName, queryStringify(p.ElemType, p.ParamName), zero)
			}
		}
	}
	w.printf("\tif err := mw.Close(); err != nil {\n\t\treturn %serr\n\t}\n", zero)
}

func writeRawHTTPCall(w *fileWriter, m *ir.Method, pathExpr string) {
	if m.HTTPCall.BodyKind == ir.BodyMultipart {
		writeMultipartBuild(w, m)
	}
	w.write("\tr := transport.RawRequest{\n")
	switch m.HTTPCall.BodyKind {
	case ir.BodyJSON:
		if m.BodyParam != nil {
			w.printf("\t\tJSONBody: %s,\n", m.BodyParam.Name)
		}
		if m.HTTPCall.BodyContentType != "" {
			w.printf("\t\tContentType: %q,\n", m.HTTPCall.BodyContentType)
		}
	case ir.BodyRawStream:
		if m.BodyParam != nil {
			ct := m.HTTPCall.BodyContentType
			if ct == "" {
				ct = "application/octet-stream"
			}
			w.printf("\t\tRawBody: %s,\n", m.BodyParam.Name)
			w.printf("\t\tContentType: %q,\n", ct)
		}
	case ir.BodyMultipart:
		w.write("\t\tRawBody: &buf,\n")
		w.write("\t\tContentType: mw.FormDataContentType(),\n")
	}
	if m.HTTPCall.Accept != "" {
		w.printf("\t\tAccept: %q,\n", m.HTTPCall.Accept)
	}
	w.write("\t}\n")

	if m.HTTPCall.BodyKind == ir.BodyMultipart || len(m.HeaderParams) > 0 {
		w.write("\tr.Headers = http.Header{}\n")
		if m.HTTPCall.BodyKind == ir.BodyMultipart {
			// Jira rejects multipart uploads without the XSRF opt-out header.
			w.write("\tr.Headers.Set(\"X-Atlassian-Token\", \"no-check\")\n")
		}
		for _, hp := range m.HeaderParams {
			writeHeaderSet(w, hp)
		}
	}

	verb := "http.Method" + httpVerbWord(m.HTTPCall.Method)
	respLocal := "body"
	if m.BodyParam != nil && m.BodyParam.Name == "body" || m.HTTPCall.BodyKind == ir.BodyMultipart {
		respLocal = "respBody"
	}
	w.printf("\t%s, _, err := s.t.DoRaw(ctx, %s, %s, r)\n", respLocal, verb, pathExpr)
	w.printf("\tif err != nil {\n\t\treturn %serr\n\t}\n", zeroForReturn(m))

	switch m.HTTPCall.RespKind {
	case ir.RespNone:
		w.printf("\t_ = %s\n\treturn nil\n", respLocal)
	case ir.RespJSONList:
		w.printf("\tvar out %s\n", m.HTTPCall.RespType.GoExpr())
		w.printf("\tif len(%s) > 0 {\n\t\tif err := json.Unmarshal(%s, &out); err != nil {\n\t\t\treturn %serr\n\t\t}\n\t}\n", respLocal, respLocal, zeroForReturn(m))
		w.write("\treturn out, nil\n")
	case ir.RespUnionTagged, ir.RespUnionProbe:
		w.printf("\treturn decode%s(%s)\n", m.HTTPCall.RespType.GoExpr(), respLocal)
	default: // RespJSONValue
		w.printf("\tvar out %s\n", m.HTTPCall.RespType.GoExpr())
		w.printf("\tif len(%s) > 0 {\n\t\tif err := json.Unmarshal(%s, &out); err != nil {\n\t\t\treturn %serr\n\t\t}\n\t}\n", respLocal, respLocal, zeroForReturn(m))
		w.printf("\treturn %sout, nil\n", returnAmp(m.Returns))
	}
}

// returnAmp is "&" for a pointer-wrapped return and "" for a by-value one.
func returnAmp(t *ir.Type) string {
	if returnsByValue(t) {
		return ""
	}
	return "&"
}

// writeStreamHTTPCall handles a binary (io.ReadCloser) response via DoStream.
func writeStreamHTTPCall(w *fileWriter, m *ir.Method, pathExpr string) {
	w.write("\tr := transport.RawRequest{\n")
	if m.HTTPCall.Accept != "" {
		w.printf("\t\tAccept: %q,\n", m.HTTPCall.Accept)
	}
	w.write("\t}\n")
	if len(m.HeaderParams) > 0 {
		w.write("\tr.Headers = http.Header{}\n")
		for _, hp := range m.HeaderParams {
			writeHeaderSet(w, hp)
		}
	}
	verb := "http.Method" + httpVerbWord(m.HTTPCall.Method)
	w.printf("\tstream, _, err := s.t.DoStream(ctx, %s, %s, r)\n", verb, pathExpr)
	w.write("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	w.write("\treturn stream, nil\n")
}

// renderPathExpr builds the Go expression for the URL path, converting each
// path param to a string by its type.
func renderPathExpr(m *ir.Method) string {
	tmpl := strings.TrimPrefix(m.HTTPCall.PathExpr, "/")
	paramByKey := map[string]ir.Param{}
	for _, p := range m.PathParams {
		key := p.WireName
		if key == "" {
			key = p.Name
		}
		paramByKey[names.CanonicalParamKey(key)] = p
	}
	var parts []string
	rest := tmpl
	for {
		i := strings.Index(rest, "{")
		if i < 0 {
			if rest != "" {
				parts = append(parts, quote(rest))
			}
			break
		}
		j := strings.Index(rest, "}")
		if j < 0 {
			parts = append(parts, quote(rest))
			break
		}
		if lit := rest[:i]; lit != "" {
			parts = append(parts, quote(lit))
		}
		name := rest[i+1 : j]
		if p, ok := paramByKey[names.CanonicalParamKey(name)]; ok {
			parts = append(parts, pathParamToString(p))
		} else {
			parts = append(parts, quote("{"+name+"}"))
		}
		rest = rest[j+1:]
	}
	if len(parts) == 0 {
		return `""`
	}
	return strings.Join(parts, " + ")
}

// pathParamToString renders the Go expression converting a path param to its
// URL string form.
func pathParamToString(p ir.Param) string {
	switch {
	case p.Type.IsNamed():
		// fmt.Sprint handles both string-backed and int-backed named enums.
		return "url.PathEscape(fmt.Sprint(" + p.Name + "))"
	case p.Type.Shape() == ir.ShapeInt:
		return "strconv.FormatInt(int64(" + p.Name + "), 10)"
	default:
		return "url.PathEscape(" + p.Name + ")"
	}
}

func quote(s string) string { return "\"" + s + "\"" }

func headerWireName(p ir.Param) string {
	if p.WireName != "" {
		return p.WireName
	}
	return p.Name
}

func writeHeaderSet(w *fileWriter, hp ir.Param) {
	wire := headerWireName(hp)
	switch hp.Type.Shape() {
	case ir.ShapeString:
		w.printf("\tif %s != \"\" {\n\t\tr.Headers.Set(%q, %s)\n\t}\n", hp.Name, wire, hp.Name)
	case ir.ShapeNamedString:
		w.printf("\tif %s != \"\" {\n\t\tr.Headers.Set(%q, string(%s))\n\t}\n", hp.Name, wire, hp.Name)
	case ir.ShapeInt:
		if hp.Type.Name == "int64" {
			w.printf("\tr.Headers.Set(%q, strconv.FormatInt(%s, 10))\n", wire, hp.Name)
		} else {
			w.printf("\tr.Headers.Set(%q, strconv.Itoa(int(%s)))\n", wire, hp.Name)
		}
	case ir.ShapeBool:
		w.printf("\tr.Headers.Set(%q, strconv.FormatBool(%s))\n", wire, hp.Name)
	default:
		w.printf("\tr.Headers.Set(%q, fmt.Sprint(%s))\n", wire, hp.Name)
	}
}

func httpVerbWord(verb string) string {
	if verb == "" {
		return ""
	}
	return strings.ToUpper(verb[:1]) + strings.ToLower(verb[1:])
}

// writePaginationMethod emits <MethodName>All returning an iter.Seq2 over
// every item across pages.
func writePaginationMethod(w *fileWriter, m *ir.Method) {
	p := m.Pagination
	name := m.Name + "All"
	item := p.ItemType.GoExpr()
	w.printf("// %s iterates every page of %s, yielding one %s per step.\n", name, m.Name, item)
	w.write("// Break out of the range loop to stop early.\n")

	parts := []string{"ctx context.Context"}
	for _, pp := range m.PathParams {
		parts = append(parts, pp.Name+" "+pp.Type.GoExpr())
	}
	for _, hp := range m.HeaderParams {
		parts = append(parts, hp.Name+" "+hp.Type.GoExpr())
	}
	if m.HTTPCall.BodyKind == ir.BodyMultipart {
		parts = append(parts, "body io.Reader", "contentType string")
	} else if m.BodyParam != nil {
		parts = append(parts, m.BodyParam.Name+" "+m.BodyParam.Type.GoExpr())
	}
	if m.OptsParam != nil {
		parts = append(parts, m.OptsParam.Name+" "+m.OptsParam.Type.GoExpr())
	}
	w.printf("func (s *%s) %s(%s) iter.Seq2[%s, error] {\n", m.Receiver, name, strings.Join(parts, ", "), item)
	w.printf("\treturn func(yield func(%s, error) bool) {\n", item)
	if m.OptsParam != nil {
		paramsType := strings.TrimPrefix(m.OptsParam.Type.GoExpr(), "*")
		w.printf("\t\tvar p %s\n", paramsType)
		w.printf("\t\tif %s != nil {\n\t\t\tp = *%s\n\t\t}\n", m.OptsParam.Name, m.OptsParam.Name)
	}
	w.write("\t\tfor {\n")
	w.printf("\t\t\tif err := ctx.Err(); err != nil {\n\t\t\t\tvar zero %s\n\t\t\t\tyield(zero, err)\n\t\t\t\treturn\n\t\t\t}\n", item)
	call := "s." + m.Name + "(ctx"
	for _, pp := range m.PathParams {
		call += ", " + pp.Name
	}
	for _, hp := range m.HeaderParams {
		call += ", " + hp.Name
	}
	if m.HTTPCall.BodyKind == ir.BodyMultipart {
		call += ", body, contentType"
	} else if m.BodyParam != nil {
		call += ", " + m.BodyParam.Name
	}
	if m.OptsParam != nil {
		call += ", &p"
	}
	call += ")"
	w.printf("\t\t\tresp, err := %s\n", call)
	w.printf("\t\t\tif err != nil {\n\t\t\t\tvar zero %s\n\t\t\t\tyield(zero, err)\n\t\t\t\treturn\n\t\t\t}\n", item)

	items := "resp." + p.ItemsField
	itemsParent := dottedParent("resp.", p.ItemsField)
	if itemsParent != "" {
		w.printf("\t\t\tif %s == nil {\n\t\t\t\treturn\n\t\t\t}\n", itemsParent)
	}
	w.printf("\t\t\tfor _, it := range %s {\n\t\t\t\tif !yield(it, nil) {\n\t\t\t\t\treturn\n\t\t\t\t}\n\t\t\t}\n", items)
	w.printf("\t\t\tif len(%s) == 0 {\n\t\t\t\treturn\n\t\t\t}\n", items)

	switch p.Shape {
	case ir.PaginationOffset:
		if p.IsLastField != "" {
			w.printf("\t\t\tif resp.%s {\n\t\t\t\treturn\n\t\t\t}\n", p.IsLastField)
		}
		if p.StartAtType != nil && p.StartAtType.IsStringLike() {
			// Some Jira ops declare startAt as a string: parse, advance, reformat.
			w.printf("\t\t\tcur, _ := strconv.Atoi(string(p.%s))\n", p.StartAtParam)
			w.printf("\t\t\tp.%s = strconv.Itoa(cur + len(%s))\n", p.StartAtParam, items)
		} else {
			// Terminate via total when the page envelope reports one (avoids
			// an extra empty-page round-trip; covers envelopes with no isLast).
			if p.TotalField != "" {
				w.printf("\t\t\tif int64(p.%s)+int64(len(%s)) >= int64(resp.%s) {\n\t\t\t\treturn\n\t\t\t}\n", p.StartAtParam, items, p.TotalField)
			}
			st := "int"
			if p.StartAtType != nil {
				st = p.StartAtType.GoExpr()
			}
			w.printf("\t\t\tp.%s += %s(len(%s))\n", p.StartAtParam, st, items)
		}
	case ir.PaginationToken:
		token := "resp." + p.NextTokenField
		// Guard the token's envelope parent unless the items guard above
		// already covered the same one.
		if parent := dottedParent("resp.", p.NextTokenField); parent != "" && parent != itemsParent {
			w.printf("\t\t\tif %s == nil {\n\t\t\t\treturn\n\t\t\t}\n", parent)
		}
		w.printf("\t\t\tif %s == \"\" {\n\t\t\t\treturn\n\t\t\t}\n", token)
		// No-progress guard: a server that repeats the token would loop forever.
		w.printf("\t\t\tif %s == p.%s {\n\t\t\t\treturn\n\t\t\t}\n", token, p.NextTokenParam)
		w.printf("\t\t\tp.%s = %s\n", p.NextTokenParam, token)
	case ir.PaginationBodyToken:
		// The cursor rides in the request body: advance the body param's
		// token field (passed by value, so the mutation is the iterator's).
		token := "resp." + p.NextTokenField
		w.printf("\t\t\tif %s == \"\" {\n\t\t\t\treturn\n\t\t\t}\n", token)
		w.printf("\t\t\tif %s == %s.%s {\n\t\t\t\treturn\n\t\t\t}\n", token, m.BodyParam.Name, p.NextTokenBodyField)
		w.printf("\t\t\t%s.%s = %s\n", m.BodyParam.Name, p.NextTokenBodyField, token)
	}
	w.write("\t\t}\n\t}\n}\n\n")
}

// dottedParent returns "<prefix><first-segment>" when field is dotted (e.g.
// "Projects.Values" → "resp.Projects"), else "".
func dottedParent(prefix, field string) string {
	if i := strings.Index(field, "."); i > 0 {
		return prefix + field[:i]
	}
	return ""
}

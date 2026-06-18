package build

import (
	"net/http"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/names"
)

// methodsOrder lists the HTTP verbs the generator emits, per path, in a
// fixed order for deterministic output.
var methodsOrder = []string{
	http.MethodGet,
	http.MethodPost,
	http.MethodPut,
	http.MethodPatch,
	http.MethodDelete,
}

// buildOperations walks every spec operation (sorted by path then verb)
// and turns it into an ir.Method on the matching tag's resource.
func (b *Builder) buildOperations() {
	if b.doc.Paths == nil {
		return
	}
	allow := map[string]bool{}
	for _, t := range b.cfg.ResourceAllow {
		allow[t] = true
	}
	for _, path := range sortedPaths(b.doc) {
		item := b.doc.Paths.Value(path)
		if item == nil {
			continue
		}
		for _, verb := range methodsOrder {
			op := pickOperation(item, verb)
			if op == nil {
				continue
			}
			if !b.cfg.IncludeDeprecated && op.Deprecated {
				continue
			}
			tag := "Untagged"
			if len(op.Tags) > 0 {
				tag = op.Tags[0]
			}
			if len(allow) > 0 && !allow[tag] {
				continue
			}
			m := b.methodFromOperation(verb, path, item, op, tag)
			resource := b.ensureResource(tag)
			resource.Methods = append(resource.Methods, m)
		}
	}
}

// methodFromOperation synthesizes one Method from an operation.
func (b *Builder) methodFromOperation(verb, path string, item *openapi3.PathItem, op *openapi3.Operation, tag string) *ir.Method {
	m := &ir.Method{
		Receiver:   names.TypeName(tag),
		Name:       b.deriveMethodName(verb, path, op),
		Doc:        docLines(op),
		Deprecated: deprecationReason(op),
	}
	m.HTTPCall.Method = verb
	m.HTTPCall.PathExpr = path
	b.applyParameters(m, item, op)
	b.applyRequestBody(m, op)
	b.applyResponse(m, op)
	b.applySecurityScopes(m, op)
	return m
}

// applyParameters lifts path, query, and header parameters (merged with
// any path-level common parameters). Query parameters are gathered into a
// synthesized `<Op>Params` struct.
func (b *Builder) applyParameters(m *ir.Method, item *openapi3.PathItem, op *openapi3.Operation) {
	type queryParam struct {
		field  *ir.Field
		schema *openapi3.Schema
	}
	var queries []queryParam
	for _, paramRef := range concatParameters(item.Parameters, op.Parameters) {
		if paramRef == nil || paramRef.Value == nil {
			continue
		}
		p := paramRef.Value
		switch p.In {
		case "path":
			m.PathParams = append(m.PathParams, ir.Param{
				Name:     names.ParamName(p.Name),
				Type:     b.scalarParamType(p, m.Receiver),
				Doc:      firstLine(p.Description),
				WireName: p.Name,
				Format:   paramFormat(p),
				Required: true, // path params are always required
			})
		case "query":
			typ := b.scalarParamType(p, m.Receiver)
			// An optional bool query param becomes *bool so the caller can
			// send an explicit false (Jira params like notifyUsers default to
			// true server-side; a value-typed false would be indistinguishable
			// from unset and silently dropped).
			if !p.Required && typ.Kind == ir.KindPrim && typ.Name == "bool" {
				typ = ir.Pointer(typ)
			}
			f := &ir.Field{
				JSONName: p.Name,
				GoName:   names.FieldName(p.Name),
				Type:     typ,
				Doc:      firstLine(p.Description),
				Required: p.Required,
			}
			if p.Schema != nil && p.Schema.Value != nil {
				f.DefaultDoc = defaultDoc(p.Schema.Value)
				f.DefaultLiteral = defaultLiteral(p.Schema.Value, typ)
				applySchemaConstraints(f, p.Schema.Value)
			}
			queries = append(queries, queryParam{field: f, schema: schemaOf(p)})
		case "header":
			if isTransportOwnedHeader(p.Name) {
				continue
			}
			m.HeaderParams = append(m.HeaderParams, ir.Param{
				Name:     names.ParamName(p.Name),
				Type:     b.scalarParamType(p, m.Receiver),
				Doc:      firstLine(p.Description),
				WireName: p.Name,
				Required: p.Required,
			})
		}
		// cookie params are ignored.
	}
	if len(queries) == 0 {
		return
	}
	paramsName := b.synthParamsName(op.OperationID)
	paramsDecl := &ir.Decl{
		Name:               paramsName,
		Kind:               ir.DeclStruct,
		Doc:                "Query parameters for: " + firstLine(op.Summary),
		QueryParamsEncoder: true,
	}
	for _, q := range queries {
		paramsDecl.Fields = append(paramsDecl.Fields, q.field)
	}
	b.registerDecl(paramsName, paramsDecl)
	m.OptsParam = &ir.Param{Name: "opts", Type: ir.Pointer(ir.Named(paramsName))}
}

// scalarParamType resolves a parameter's Go type, coercing any non-scalar
// element (a named struct/interface, or a map) to string so the parameter
// is URL-encodable. Jira mis-models some query params as arrays of leaked
// empty-object types (e.g. []StringList); those become []string.
func (b *Builder) scalarParamType(p *openapi3.Parameter, receiver string) *ir.Type {
	typ := b.resolveType(p.Schema, Context{Parent: receiver, Field: p.Name})
	if typ == nil {
		return ir.Prim("string")
	}
	return b.coerceQueryScalar(typ)
}

// coerceQueryScalar replaces any non-string-encodable element of a query/
// path/header parameter type with string. Primitives, string/int enums, and
// string-backed aliases pass through; structs, interfaces, and map aliases
// become string.
func (b *Builder) coerceQueryScalar(t *ir.Type) *ir.Type {
	if t == nil {
		return ir.Prim("string")
	}
	switch t.Kind {
	case ir.KindSlice:
		return ir.Slice(b.coerceQueryScalar(t.Elem))
	case ir.KindPointer:
		return ir.Pointer(b.coerceQueryScalar(t.Elem))
	case ir.KindPrim:
		return t
	case ir.KindNamed:
		d := b.declByName[t.Name]
		if d == nil {
			return t // not yet built; component-schema params are rare and resolve later
		}
		switch d.Kind {
		case ir.DeclEnum:
			return t
		case ir.DeclAlias:
			if d.AliasTarget != nil && d.AliasTarget.Kind == ir.KindPrim {
				return t
			}
			return ir.Prim("string")
		default: // struct, interface
			return ir.Prim("string")
		}
	}
	return ir.Prim("string")
}

func schemaOf(p *openapi3.Parameter) *openapi3.Schema {
	if p.Schema != nil {
		return p.Schema.Value
	}
	return nil
}

func paramFormat(p *openapi3.Parameter) string {
	if s := schemaOf(p); s != nil {
		return strings.ToLower(s.Format)
	}
	return ""
}

// applyRequestBody inspects the operation's request body and populates the
// Method's body hints. Precedence: application/json > json-patch >
// multipart/form-data > text/plain > */* (JSON when it carries a schema,
// raw otherwise).
func (b *Builder) applyRequestBody(m *ir.Method, op *openapi3.Operation) {
	if op.RequestBody == nil || op.RequestBody.Value == nil {
		return
	}
	content := op.RequestBody.Value.Content
	if content == nil {
		return
	}
	switch {
	case content["application/json"] != nil:
		b.jsonBody(m, content["application/json"], "")
	case content["application/json-patch+json"] != nil:
		b.jsonBody(m, content["application/json-patch+json"], "application/json-patch+json")
	case content["multipart/form-data"] != nil:
		m.HTTPCall.BodyKind = ir.BodyMultipart
		m.HTTPCall.MultipartParts = b.multipartParts(content["multipart/form-data"])
	case content["text/plain"] != nil:
		m.BodyParam = &ir.Param{Name: "body", Type: ir.Prim("io.Reader", "io")}
		m.HTTPCall.BodyKind = ir.BodyRawStream
		m.HTTPCall.BodyExpr = "body"
		m.HTTPCall.BodyContentType = "text/plain"
	case content["*/*"] != nil:
		// */* carries either a JSON schema (e.g. setColumns: a string
		// array) or no schema at all (avatar image upload). Treat the
		// former as JSON, the latter as a raw stream.
		mt := content["*/*"]
		if typ := b.resolveType(mt.Schema, Context{Parent: m.Receiver, Field: "body"}); typ != nil {
			m.BodyParam = &ir.Param{Name: "req", Type: stripOuterPointer(typ)}
			m.HTTPCall.BodyKind = ir.BodyJSON
			m.HTTPCall.BodyExpr = "req"
		} else {
			m.BodyParam = &ir.Param{Name: "body", Type: ir.Prim("io.Reader", "io")}
			m.HTTPCall.BodyKind = ir.BodyRawStream
			m.HTTPCall.BodyExpr = "body"
			m.HTTPCall.BodyContentType = "application/octet-stream"
		}
	}
}

func (b *Builder) jsonBody(m *ir.Method, mt *openapi3.MediaType, contentType string) {
	typ := b.resolveType(mt.Schema, Context{Parent: m.Receiver, Field: "body"})
	if typ == nil {
		return
	}
	m.BodyParam = &ir.Param{Name: "req", Type: stripOuterPointer(typ)}
	m.HTTPCall.BodyKind = ir.BodyJSON
	m.HTTPCall.BodyExpr = "req"
	m.HTTPCall.BodyContentType = contentType // empty = application/json
}

// multipartParts models a multipart/form-data body as typed parts the
// emitter turns into method parameters and a multipart-writer body.
//
// Two shapes occur in Jira:
//   - An array of the leaked MultipartFile abstraction (addAttachment) — a
//     file upload. The wire field name is not in the schema; Jira's
//     convention is "file". Rendered as files ...FileUpload.
//   - An object of scalar/array properties (the column endpoints:
//     {columns: []string}) — plain form fields. Each property is a part
//     named by its key, rendered as a typed parameter.
//
// A binary-typed property becomes a file part; everything else a field part.
func (b *Builder) multipartParts(mt *openapi3.MediaType) []ir.MultipartPart {
	if mt == nil || mt.Schema == nil || mt.Schema.Value == nil {
		return []ir.MultipartPart{fileUploadPart()}
	}
	s := mt.Schema.Value
	if isArray(s) {
		return []ir.MultipartPart{fileUploadPart()}
	}
	if isObjectLike(s) && len(s.Properties) > 0 {
		names := make([]string, 0, len(s.Properties))
		for name := range s.Properties {
			names = append(names, name)
		}
		sort.Strings(names)
		parts := make([]ir.MultipartPart, 0, len(names))
		for _, name := range names {
			parts = append(parts, b.multipartFieldPart(name, s.Properties[name]))
		}
		return parts
	}
	return []ir.MultipartPart{fileUploadPart()}
}

// fileUploadPart is the default file-array part (wire field "file").
func fileUploadPart() ir.MultipartPart {
	return ir.MultipartPart{FieldName: "file", ParamName: "files", Kind: ir.MultipartFile, Repeated: true}
}

func (b *Builder) multipartFieldPart(name string, ref *openapi3.SchemaRef) ir.MultipartPart {
	part := ir.MultipartPart{FieldName: name, ParamName: names.ParamName(name)}
	prop := ref.Value
	switch {
	case prop != nil && isBinarySchema(prop):
		part.Kind = ir.MultipartFile
		part.ParamName = "files"
		part.Repeated = isArray(prop)
	case prop != nil && isArray(prop):
		part.Kind = ir.MultipartField
		part.Repeated = true
		part.ElemType = b.multipartElemType(prop.Items)
	default:
		part.Kind = ir.MultipartField
		part.ElemType = ir.Prim("string")
	}
	return part
}

// multipartElemType resolves an array element to a scalar Go type, defaulting
// to string (multipart field values are written as strings).
func (b *Builder) multipartElemType(items *openapi3.SchemaRef) *ir.Type {
	if items != nil {
		if t := b.resolveType(items, Context{Parent: "multipart", Field: "item"}); t != nil && t.Kind == ir.KindPrim {
			return t
		}
	}
	return ir.Prim("string")
}

// isBinarySchema reports whether a schema (or its array element) is a binary
// string — i.e. a file part rather than a text field.
func isBinarySchema(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	if schemaTypeIs(s, "string") && (s.Format == "binary" || s.Format == "byte") {
		return true
	}
	if isArray(s) && s.Items != nil && s.Items.Value != nil {
		it := s.Items.Value
		return schemaTypeIs(it, "string") && (it.Format == "binary" || it.Format == "byte")
	}
	return false
}

// applyResponse scans 2xx responses and models the first with content.
// 204 (and any 2xx without content) is an error-only method; non-JSON
// responses (avatars, attachment content) stream as io.ReadCloser.
func (b *Builder) applyResponse(m *ir.Method, op *openapi3.Operation) {
	// Deliberate shaping overrides (see overrides.go) take precedence over
	// the spec's content-type-driven classification.
	switch ov := overrideFor(op); ov.response {
	case responseBinaryStream:
		m.Returns = ir.Prim("io.ReadCloser", "io")
		m.HTTPCall.RespKind = ir.RespRawBytes
		m.HTTPCall.RespType = m.Returns
		m.HTTPCall.Accept = "*/*"
		return
	case responseTyped:
		m.Returns = ir.Named(ov.responseType)
		m.HTTPCall.RespKind = ir.RespJSONValue
		m.HTTPCall.RespType = m.Returns
		return
	case responseNoContent:
		m.HTTPCall.RespKind = ir.RespNone
		return
	}
	if op.Responses == nil {
		return
	}
	// Model the first 2xx code that carries content. A no-content 2xx (a
	// "success, no body" declaration) is skipped rather than taken as the
	// answer, so an operation declaring a no-body 200 alongside a real body
	// on 207 (Multi-Status) is modeled from the 207. 207 is a success
	// status the transport treats as 2xx.
	for _, code := range []string{"200", "201", "202", "206", "207"} {
		rr := op.Responses.Value(code)
		if rr == nil || rr.Value == nil || len(rr.Value.Content) == 0 {
			continue
		}
		// Avatar/binary endpoints declare application/json with a
		// StreamingResponseBody schema (a leaked server "this is a stream"
		// marker) alongside image/* content. The binary content is the
		// truth, so skip the bogus JSON branch for those.
		if mt, ok := rr.Value.Content["application/json"]; ok && mt != nil && !isStreamingResponseBody(mt) {
			b.applyJSONResponse(m, op, mt)
			return
		}
		if mime := pickRawContent(rr.Value.Content); mime != "" {
			m.Returns = ir.Prim("io.ReadCloser", "io")
			m.HTTPCall.RespKind = ir.RespRawBytes
			m.HTTPCall.RespType = m.Returns
			m.HTTPCall.Accept = mime
			return
		}
	}
	// A 3xx-only success (no modelable 2xx body) is an async operation: Jira
	// returns 303 See Other with a Location pointing at the task-status
	// resource. Model it as returning a pollable *AsyncTask rather than
	// discarding the redirect.
	if hasRedirectSuccess(op) {
		m.Returns = ir.Prim("AsyncTask")
		m.HTTPCall.RespKind = ir.RespAsyncLocation
		return
	}
	// No 2xx carries modelable content (only 204 or the override declined):
	// error-only.
	m.HTTPCall.RespKind = ir.RespNone
}

// asyncIfRedirect models op as a pollable *AsyncTask when it declares a 3xx
// (Jira's async-task pattern) and claims the response. A formless {}/any 2xx
// body alongside a 303 See Other is only the "completed synchronously, no
// task" case (e.g. updateSchemes) and must not shadow the task; the transport
// (DoLocation) returns an empty Location for the sync 200. Returns true when
// it claimed the response.
func (b *Builder) asyncIfRedirect(m *ir.Method, op *openapi3.Operation) bool {
	if !hasRedirectSuccess(op) {
		return false
	}
	m.Returns = ir.Prim("AsyncTask")
	m.HTTPCall.RespKind = ir.RespAsyncLocation
	return true
}

// hasRedirectSuccess reports whether op declares a 3xx response (and no
// success it could be modeled from was found earlier) — the async-task shape.
func hasRedirectSuccess(op *openapi3.Operation) bool {
	if op.Responses == nil {
		return false
	}
	for _, code := range []string{"301", "302", "303", "307", "308"} {
		if rr := op.Responses.Value(code); rr != nil {
			return true
		}
	}
	return false
}

func (b *Builder) applyJSONResponse(m *ir.Method, op *openapi3.Operation, mt *openapi3.MediaType) {
	parent := op.OperationID
	if parent == "" {
		parent = m.Receiver
	}
	t := b.resolveType(mt.Schema, Context{Parent: parent, Field: "response"})
	if t != nil {
		// A fully-open response object resolves to `any`; deliver raw JSON
		// instead of a stringly-typed any the caller must re-decode.
		if t.GoExpr() == "any" {
			// A formless ({}/any) body alongside a 303 is async, not raw data.
			if b.asyncIfRedirect(m, op) {
				return
			}
			t = ir.Raw("json.RawMessage", "encoding/json")
		}
		// Inline-object promotion returns *<Name>; strip the outer pointer
		// so the return type is the value (emit adds its own pointer).
		if t.IsPointer() && t.Elem != nil && t.Elem.IsNamed() {
			t = t.Elem
		}
		m.Returns = t
		m.HTTPCall.RespType = t
		if t.IsSlice() {
			m.HTTPCall.RespKind = ir.RespJSONList
		} else {
			m.HTTPCall.RespKind = ir.RespJSONValue
		}
		return
	}
	// Inline JSON object with no resolvable type: synthesize a named struct.
	if mt.Schema != nil && mt.Schema.Value != nil {
		name := b.synthResponseName(op.OperationID)
		if synth := b.structFromSchema(name, mt.Schema.Value); synth != nil {
			b.registerDecl(name, synth)
			m.Returns = ir.Named(name)
			m.HTTPCall.RespKind = ir.RespJSONValue
			m.HTTPCall.RespType = m.Returns
			return
		}
	}
	// A formless body with a 303 is the async case (see asyncIfRedirect).
	if b.asyncIfRedirect(m, op) {
		return
	}
	// application/json declared with no usable schema (only an example, as
	// getBulkScreenTabs does): deliver the raw JSON rather than dropping the
	// body (I-COVER).
	m.Returns = ir.Raw("json.RawMessage", "encoding/json")
	m.HTTPCall.RespKind = ir.RespJSONValue
	m.HTTPCall.RespType = m.Returns
}

// applySecurityScopes surfaces per-operation OAuth2 scopes for godoc.
func (b *Builder) applySecurityScopes(m *ir.Method, op *openapi3.Operation) {
	if op.Security == nil {
		return
	}
	seen := map[string]bool{}
	for _, req := range *op.Security {
		for _, scopes := range req {
			for _, scope := range scopes {
				if scope == "" || seen[scope] {
					continue
				}
				seen[scope] = true
				m.Scopes = append(m.Scopes, scope)
			}
		}
	}
	sort.Strings(m.Scopes)
}

func (b *Builder) ensureResource(tag string) *ir.Resource {
	name := names.TypeName(tag)
	if r, ok := b.resourceByName[name]; ok {
		return r
	}
	r := &ir.Resource{Name: name, Doc: tagDoc(b.doc, tag)}
	b.resourceByName[name] = r
	b.resourceOrder = append(b.resourceOrder, name)
	return r
}

// tagDoc returns the document-level description for a tag, if any.
func tagDoc(doc *openapi3.T, tag string) string {
	for _, t := range doc.Tags {
		if t != nil && t.Name == tag {
			return firstLine(t.Description)
		}
	}
	return ""
}

// docLines returns godoc lines for an operation: summary lead, then the
// full description.
func docLines(op *openapi3.Operation) []string {
	var out []string
	if s := firstLine(op.Summary); s != "" {
		out = append(out, s)
	}
	desc := strings.TrimSpace(op.Description)
	if desc == "" {
		return out
	}
	if len(out) > 0 {
		out = append(out, "")
	}
	for _, line := range strings.Split(desc, "\n") {
		out = append(out, strings.TrimRight(line, " \t"))
	}
	return out
}

func deprecationReason(op *openapi3.Operation) string {
	if !op.Deprecated {
		return ""
	}
	if op.Summary != "" {
		return firstLine(op.Summary)
	}
	return "the API marks this operation deprecated"
}

// isTransportOwnedHeader reports whether a header parameter is one the
// transport sets itself; such headers must not become method parameters.
func isTransportOwnedHeader(name string) bool {
	switch http.CanonicalHeaderKey(name) {
	case "Authorization", "Content-Type", "Accept", "User-Agent":
		return true
	}
	return false
}

// stripOuterPointer peels every leading *T wrapper, leaving inner pointers
// untouched. Normalises request-body receivers to value shape.
func stripOuterPointer(t *ir.Type) *ir.Type {
	for t != nil && t.IsPointer() {
		t = t.Elem
	}
	return t
}

func concatParameters(a, c openapi3.Parameters) openapi3.Parameters {
	if len(a) == 0 {
		return c
	}
	out := make(openapi3.Parameters, 0, len(a)+len(c))
	out = append(out, a...)
	out = append(out, c...)
	return out
}

func pickOperation(item *openapi3.PathItem, verb string) *openapi3.Operation {
	switch verb {
	case http.MethodGet:
		return item.Get
	case http.MethodPost:
		return item.Post
	case http.MethodPut:
		return item.Put
	case http.MethodPatch:
		return item.Patch
	case http.MethodDelete:
		return item.Delete
	}
	return nil
}

// isStreamingResponseBody reports whether a response media type's schema
// is Jira's StreamingResponseBody — an empty-object server type that marks
// a binary stream mis-declared as application/json.
func isStreamingResponseBody(mt *openapi3.MediaType) bool {
	return mt != nil && mt.Schema != nil && schemaRefName(mt.Schema) == "StreamingResponseBody"
}

// pickRawContent chooses the preferred non-JSON response content type, in
// descending preference (Jira: avatars as png/svg, attachment content as
// octet-stream or */*).
func pickRawContent(content openapi3.Content) string {
	for _, mime := range []string{"image/png", "image/svg+xml", "application/octet-stream", "application/pdf", "*/*"} {
		if _, ok := content[mime]; ok {
			return mime
		}
	}
	// Fallback: the first recognised family in sorted order (deterministic).
	keys := make([]string, 0, len(content))
	for mime := range content {
		keys = append(keys, mime)
	}
	sort.Strings(keys)
	for _, mime := range keys {
		if strings.HasPrefix(mime, "image/") || strings.HasPrefix(mime, "text/") || strings.HasPrefix(mime, "application/") {
			return mime
		}
	}
	return ""
}

func sortedPaths(doc *openapi3.T) []string {
	m := doc.Paths.Map()
	out := make([]string, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

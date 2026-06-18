package build

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/names"
)

func resourceByName(spec *ir.Spec, name string) *ir.Resource {
	for _, r := range spec.Resources {
		if r.Name == name {
			return r
		}
	}
	return nil
}

func methodByName(r *ir.Resource, name string) *ir.Method {
	if r == nil {
		return nil
	}
	for _, m := range r.Methods {
		if m.Name == name {
			return m
		}
	}
	return nil
}

func pathParam(m *ir.Method, wire string) *ir.Param {
	for i := range m.PathParams {
		if m.PathParams[i].WireName == wire {
			return &m.PathParams[i]
		}
	}
	return nil
}

// TestICoverOperationCount asserts every non-deprecated operation in the
// document is emitted exactly once (I-COVER).
func TestICoverOperationCount(t *testing.T) {
	doc, err := loadVendored()
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			if !op.Deprecated {
				want++
			}
		}
	}
	spec := buildVendored(t)
	got := 0
	for _, r := range spec.Resources {
		got += len(r.Methods)
	}
	if got != want {
		t.Fatalf("emitted %d methods, want %d non-deprecated operations", got, want)
	}
	if got == 0 {
		t.Fatal("no methods emitted")
	}
}

func TestResourcesPresent(t *testing.T) {
	spec := buildVendored(t)
	// Tags used by operations become resources (99 of the 100 declared).
	if len(spec.Resources) < 90 {
		t.Fatalf("only %d resources", len(spec.Resources))
	}
	for _, name := range []string{"Issues", "IssueComments", "Projects", "JQL", "Myself"} {
		if resourceByName(spec, name) == nil {
			t.Errorf("missing resource %q", name)
		}
	}
}

func TestGetIssueMethod(t *testing.T) {
	spec := buildVendored(t)
	m := methodByName(resourceByName(spec, "Issues"), "GetIssue")
	if m == nil {
		t.Fatal("Issues.GetIssue missing")
	}
	if m.HTTPCall.Method != "GET" {
		t.Errorf("verb = %q", m.HTTPCall.Method)
	}
	if pathParam(m, "issueIdOrKey") == nil {
		t.Error("missing issueIdOrKey path param")
	}
	if m.OptsParam == nil {
		t.Error("expected an opts (query params) struct")
	}
	if m.Returns == nil || m.Returns.GoExpr() != "IssueBean" {
		t.Errorf("returns = %v, want IssueBean", m.Returns)
	}
	if m.HTTPCall.RespKind != ir.RespJSONValue {
		t.Errorf("resp kind = %v", m.HTTPCall.RespKind)
	}
}

func TestMultipartMethod(t *testing.T) {
	spec := buildVendored(t)
	m := methodByName(resourceByName(spec, "IssueAttachments"), "AddAttachment")
	if m == nil {
		t.Fatal("AddAttachment missing")
	}
	if m.HTTPCall.BodyKind != ir.BodyMultipart {
		t.Fatalf("body kind = %v, want multipart", m.HTTPCall.BodyKind)
	}
	// Multipart bodies are emitted as a raw (io.Reader, contentType) pair;
	// the IR carries no typed body param.
	if m.BodyParam != nil {
		t.Errorf("AddAttachment body param = %v, want nil (raw multipart)", m.BodyParam.Type.GoExpr())
	}
}

func TestBinaryResponseStreams(t *testing.T) {
	spec := buildVendored(t)
	// Avatar endpoints declare image/png content → raw stream.
	var found *ir.Method
	for _, r := range spec.Resources {
		if m := methodByName(r, "GetAvatarImageByID"); m != nil {
			found = m
		}
	}
	if found == nil {
		t.Fatal("GetAvatarImageByID missing")
	}
	if found.HTTPCall.RespKind != ir.RespRawBytes || found.Returns.GoExpr() != "io.ReadCloser" {
		t.Errorf("binary response: kind=%v returns=%v", found.HTTPCall.RespKind, found.Returns)
	}
	if found.HTTPCall.Accept != "image/png" {
		t.Errorf("Accept = %q, want image/png", found.HTTPCall.Accept)
	}
}

func TestOverrideBinaryDownload(t *testing.T) {
	spec := buildVendored(t)
	// getAttachmentContent: the spec under-declares its 200 body, but a 206
	// response marks it as a byte-range binary download → streamed.
	// getAttachmentThumbnail: no structural signal → explicit override.
	for _, name := range []string{"GetAttachmentContent", "GetAttachmentThumbnail"} {
		var m *ir.Method
		for _, r := range spec.Resources {
			if found := methodByName(r, name); found != nil {
				m = found
			}
		}
		if m == nil {
			t.Errorf("%s missing", name)
			continue
		}
		if m.HTTPCall.RespKind != ir.RespRawBytes || m.Returns == nil || m.Returns.GoExpr() != "io.ReadCloser" {
			t.Errorf("%s: kind=%v returns=%v, want a streamed io.ReadCloser", name, m.HTTPCall.RespKind, m.Returns)
		}
	}
}

func TestNoContentMethod(t *testing.T) {
	spec := buildVendored(t)
	m := methodByName(resourceByName(spec, "Issues"), "DeleteIssue")
	if m == nil {
		t.Fatal("DeleteIssue missing")
	}
	if m.HTTPCall.RespKind != ir.RespNone || m.Returns != nil {
		t.Errorf("delete: kind=%v returns=%v, want none/nil", m.HTTPCall.RespKind, m.Returns)
	}
	if m.HTTPCall.Method != "DELETE" {
		t.Errorf("verb = %q", m.HTTPCall.Method)
	}
}

func TestIntegerPathParam(t *testing.T) {
	// Comment id is an integer path param → numeric Go type, not string.
	spec := buildVendored(t)
	var withInt bool
	for _, r := range spec.Resources {
		for _, m := range r.Methods {
			for _, p := range m.PathParams {
				if p.Type.IsNumeric() {
					withInt = true
				}
			}
		}
	}
	if !withInt {
		t.Error("no integer path param found; integer path params should keep their numeric type")
	}
}

// hasModelable2xxJSON mirrors applyResponse's "first 2xx with content"
// rule: it reports whether the first 2xx code carrying content is a
// non-streaming application/json body.
func hasModelable2xxJSON(op *openapi3.Operation) bool {
	for _, code := range []string{"200", "201", "202", "206", "207"} {
		rr := op.Responses.Value(code)
		if rr == nil || rr.Value == nil || len(rr.Value.Content) == 0 {
			continue
		}
		mt, ok := rr.Value.Content["application/json"]
		return ok && mt != nil && !isStreamingResponseBody(mt)
	}
	return false
}

// TestNoJSONResponseDropped enforces I-COVER field presence: every
// non-deprecated operation the spec declares with a real 2xx JSON body
// must build a method that returns it, never collapse to RespNone. This
// guards the 207-multi-status drop (H1) and its class generally.
func TestNoJSONResponseDropped(t *testing.T) {
	doc, err := loadVendored()
	if err != nil {
		t.Fatal(err)
	}
	spec := buildVendored(t)
	byKey := map[string]*ir.Method{}
	for _, r := range spec.Resources {
		for _, m := range r.Methods {
			byKey[r.Name+"."+m.Name] = m
		}
	}
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			if op.Deprecated || !hasModelable2xxJSON(op) {
				continue
			}
			// Operations whose untyped {} 2xx body is a deliberate empty
			// acknowledgment are modeled as error-only on purpose (overrides.go).
			if _, ok := explicitNoContent[op.OperationID]; ok {
				continue
			}
			tag := "Untagged"
			if len(op.Tags) > 0 {
				tag = op.Tags[0]
			}
			key := names.TypeName(tag) + "." + names.TypeName(fixSpelling(op.OperationID))
			m := byKey[key]
			if m == nil {
				t.Errorf("no method for %s (op %s)", key, op.OperationID)
				continue
			}
			if m.HTTPCall.RespKind == ir.RespNone || m.Returns == nil {
				t.Errorf("%s declares a 2xx JSON body but built RespNone (dropped)", key)
			}
		}
	}
}

// updateSchemes declares an empty {} 200 body ("...successful and there is no
// asynchronous task") alongside a 303 See Other (its async-task path). The 303
// must win: the operation is modeled as a pollable *AsyncTask, not a
// meaningless json.RawMessage. Guards the asyncIfRedirect precedence.
func TestAsyncRedirectBeatsFormlessBody(t *testing.T) {
	spec := buildVendored(t)
	m := methodByName(resourceByName(spec, "WorkflowSchemes"), "UpdateSchemes")
	if m == nil {
		t.Fatal("WorkflowSchemes.UpdateSchemes missing")
	}
	if m.HTTPCall.RespKind != ir.RespAsyncLocation {
		t.Errorf("UpdateSchemes RespKind = %v, want RespAsyncLocation (303 must beat the empty {} 200 body)", m.HTTPCall.RespKind)
	}
	if m.Returns == nil || m.Returns.GoExpr() != "AsyncTask" {
		t.Errorf("UpdateSchemes Returns = %v, want AsyncTask", m.Returns)
	}
}

// getBulkScreenTabs has no machine-readable response schema in the spec (only
// an example), so its real shape — an offset PageBean of screen tabs — is
// injected as PageBeanScreenTab in synthesize.go. The injected schema must
// flow through both type generation and pagination detection: the method
// returns *PageBeanScreenTab and auto-paginates, yielding ScreenTab.
func TestSynthesizedScreenTabPaginates(t *testing.T) {
	spec := buildVendored(t)
	m := methodByName(resourceByName(spec, "ScreenTabs"), "GetBulkScreenTabs")
	if m == nil {
		t.Fatal("ScreenTabs.GetBulkScreenTabs missing")
	}
	if m.Returns == nil || m.Returns.GoExpr() != "PageBeanScreenTab" {
		t.Errorf("GetBulkScreenTabs Returns = %v, want PageBeanScreenTab", m.Returns)
	}
	if m.Pagination == nil || m.Pagination.Shape != ir.PaginationOffset {
		t.Fatalf("GetBulkScreenTabs pagination = %v, want offset", m.Pagination)
	}
	if m.Pagination.ItemType == nil || m.Pagination.ItemType.GoExpr() != "ScreenTab" {
		t.Errorf("GetBulkScreenTabs item type = %v, want ScreenTab", m.Pagination.ItemType)
	}
}

func TestSecurityScopesSorted(t *testing.T) {
	spec := buildVendored(t)
	m := methodByName(resourceByName(spec, "Issues"), "GetIssue")
	if m == nil {
		t.Fatal("GetIssue missing")
	}
	if len(m.Scopes) == 0 {
		t.Error("GetIssue has no security scopes")
	}
	for i := 1; i < len(m.Scopes); i++ {
		if m.Scopes[i-1] > m.Scopes[i] {
			t.Errorf("scopes not sorted: %v", m.Scopes)
		}
	}
}

func TestErrorTypeDetected(t *testing.T) {
	spec := buildVendored(t)
	if spec.ErrorType != "ErrorCollection" {
		t.Errorf("ErrorType = %q, want ErrorCollection", spec.ErrorType)
	}
}

func TestQueryParamsStruct(t *testing.T) {
	spec := buildVendored(t)
	m := methodByName(resourceByName(spec, "Issues"), "GetIssue")
	if m == nil || m.OptsParam == nil {
		t.Fatal("GetIssue opts missing")
	}
	pd := declByName(spec, stripOuterPointer(m.OptsParam.Type).Name)
	if pd == nil || !pd.QueryParamsEncoder {
		t.Fatalf("params decl = %v, want QueryParamsEncoder", pd)
	}
	// getIssue has query params like fields, expand, properties.
	if len(pd.Fields) == 0 {
		t.Error("params struct has no fields")
	}
}

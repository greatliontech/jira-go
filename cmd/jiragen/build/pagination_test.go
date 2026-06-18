package build

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
)

func TestPaginationDetectedReal(t *testing.T) {
	spec := buildVendored(t)
	var offset, token int
	var anOffset, aToken *ir.Method
	for _, r := range spec.Resources {
		for _, m := range r.Methods {
			if m.Pagination == nil {
				continue
			}
			switch m.Pagination.Shape {
			case ir.PaginationOffset:
				offset++
				anOffset = m
			case ir.PaginationToken:
				token++
				aToken = m
			}
		}
	}
	// Exact counts on the pinned vendored spec (regression guard): 65
	// offset PageBean endpoints (incl. findUserKeysByQuery, whose page-size
	// param is the singular "maxResult", and getBulkScreenTabs, whose
	// PageBeanScreenTab response is synthesized in synthesize.go) + 8 token
	// endpoints (1 top-level search + 7 nested *UsageDTO page envelopes).
	if offset != 65 {
		t.Errorf("offset-paginated methods = %d, want 65", offset)
	}
	if token != 8 {
		t.Errorf("token-paginated methods = %d, want 8", token)
	}
	// Offset shape: items slice + startAt/maxResults params.
	if anOffset != nil {
		p := anOffset.Pagination
		if p.ItemsField == "" || p.StartAtParam == "" || p.MaxResultsParam == "" || p.ItemType == nil {
			t.Errorf("offset pagination incomplete: %+v", p)
		}
	}
	// Token shape: items slice + nextPageToken field/param.
	if aToken != nil {
		p := aToken.Pagination
		if p.ItemsField == "" || p.NextTokenField == "" || p.NextTokenParam == "" || p.ItemType == nil {
			t.Errorf("token pagination incomplete: %+v", p)
		}
	}
}

func TestNestedTokenPaginationReal(t *testing.T) {
	// The *UsageDTO endpoints wrap a page one level down; detection encodes
	// dotted accessors through the envelope.
	spec := buildVendored(t)
	m := methodByName(resourceByName(spec, "Status"), "GetProjectUsagesForStatus")
	if m == nil || m.Pagination == nil {
		t.Fatalf("GetProjectUsagesForStatus pagination = %v", m)
	}
	p := m.Pagination
	if p.Shape != ir.PaginationToken {
		t.Errorf("shape = %v, want token", p.Shape)
	}
	if p.ItemsField != "Projects.Values" || p.NextTokenField != "Projects.NextPageToken" {
		t.Errorf("nested accessors = items %q next %q", p.ItemsField, p.NextTokenField)
	}
	if p.NextTokenParam == "" || p.ItemType == nil {
		t.Errorf("nested token incomplete: %+v", p)
	}
}

// --- synthetic ---

func intParam() *openapi3.SchemaRef {
	return openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"integer"}, Format: "int32"})
}

func paginatedDoc(respProps openapi3.Schemas, queryParams openapi3.Schemas) *openapi3.T {
	// One GET op with query params (→ <Op>Params) returning Page.
	doc := &openapi3.T{
		OpenAPI:    "3.0.1",
		Info:       &openapi3.Info{Title: "t", Version: "1"},
		Components: &openapi3.Components{Schemas: openapi3.Schemas{"Item": obj(openapi3.Schemas{"id": ref("string")})}},
	}
	doc.Components.Schemas["Page"] = openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"object"}, Properties: respProps})
	var params openapi3.Parameters
	for name, sch := range queryParams {
		params = append(params, &openapi3.ParameterRef{Value: &openapi3.Parameter{Name: name, In: "query", Schema: sch}})
	}
	resp := openapi3.NewResponses()
	resp.Set("200", &openapi3.ResponseRef{Value: (&openapi3.Response{}).
		WithDescription("ok").
		WithJSONSchemaRef(openapi3.NewSchemaRef("#/components/schemas/Page", nil))})
	paths := openapi3.NewPaths()
	paths.Set("/things", &openapi3.PathItem{Get: &openapi3.Operation{
		OperationID: "listThings",
		Tags:        []string{"Things"},
		Parameters:  params,
		Responses:   resp,
	}})
	doc.Paths = paths
	return doc
}

func buildDoc(t *testing.T, doc *openapi3.T) *ir.Spec {
	t.Helper()
	spec, err := FromOpenAPI(doc, Config{Package: "jira"})
	if err != nil {
		t.Fatalf("FromOpenAPI: %v", err)
	}
	return spec
}

func listThings(spec *ir.Spec) *ir.Method {
	return methodByName(resourceByName(spec, "Things"), "ListThings")
}

func TestOffsetPaginationSynthetic(t *testing.T) {
	doc := paginatedDoc(
		openapi3.Schemas{
			"startAt":    intParam(),
			"maxResults": intParam(),
			"total":      intParam(),
			"isLast":     openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"boolean"}}),
			"values":     openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"array"}, Items: openapi3.NewSchemaRef("#/components/schemas/Item", nil)}),
		},
		openapi3.Schemas{"startAt": intParam(), "maxResults": intParam()},
	)
	m := listThings(buildDoc(t, doc))
	if m == nil || m.Pagination == nil {
		t.Fatalf("no pagination on ListThings: %+v", m)
	}
	p := m.Pagination
	if p.Shape != ir.PaginationOffset {
		t.Fatalf("shape = %v, want offset", p.Shape)
	}
	if p.ItemsField != "Values" || p.StartAtParam != "StartAt" || p.MaxResultsParam != "MaxResults" {
		t.Errorf("offset fields = %+v", p)
	}
	if p.TotalField != "Total" || p.IsLastField != "IsLast" {
		t.Errorf("offset terminators = %+v", p)
	}
	if p.ItemType == nil || p.ItemType.GoExpr() != "Item" {
		t.Errorf("item type = %v", p.ItemType)
	}
}

func TestTokenPaginationSynthetic(t *testing.T) {
	doc := paginatedDoc(
		openapi3.Schemas{
			"nextPageToken": ref("string"),
			"values":        openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"array"}, Items: openapi3.NewSchemaRef("#/components/schemas/Item", nil)}),
		},
		openapi3.Schemas{"nextPageToken": ref("string"), "maxResults": intParam()},
	)
	m := listThings(buildDoc(t, doc))
	if m == nil || m.Pagination == nil {
		t.Fatalf("no pagination: %+v", m)
	}
	p := m.Pagination
	if p.Shape != ir.PaginationToken {
		t.Fatalf("shape = %v, want token", p.Shape)
	}
	if p.NextTokenField != "NextPageToken" || p.NextTokenParam != "NextPageToken" || p.ItemsField != "Values" {
		t.Errorf("token fields = %+v", p)
	}
}

func TestNoPaginationWithoutEnvelope(t *testing.T) {
	// A response with items but no startAt/nextPageToken, and no paging
	// params, is not paginated.
	doc := paginatedDoc(
		openapi3.Schemas{"values": openapi3.NewSchemaRef("", &openapi3.Schema{Type: &openapi3.Types{"array"}, Items: openapi3.NewSchemaRef("#/components/schemas/Item", nil)})},
		openapi3.Schemas{"query": ref("string")},
	)
	m := listThings(buildDoc(t, doc))
	if m != nil && m.Pagination != nil {
		t.Errorf("unexpected pagination: %+v", m.Pagination)
	}
}

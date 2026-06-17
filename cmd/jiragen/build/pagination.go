package build

import "github.com/greatliontech/jira-go/cmd/jiragen/ir"

// finalizePagination annotates every method with its pagination shape,
// after types and operations are registered.
func (b *Builder) finalizePagination() {
	for _, name := range b.resourceOrder {
		for _, m := range b.resourceByName[name].Methods {
			if p := b.detectPagination(m); p != nil {
				m.Pagination = p
			}
		}
	}
}

// detectPagination classifies a method's pagination by inspecting its
// response struct and its query-params struct. Jira has two shapes:
//
//   - Token: response carries nextPageToken plus an items slice; the params
//     carry nextPageToken (+ usually maxResults). Newer cursor paging.
//   - Offset (PageBean): response carries startAt plus an items slice (and
//     optionally total/isLast); the params carry startAt + maxResults.
//
// Returns nil when neither shape applies.
func (b *Builder) detectPagination(m *ir.Method) *ir.Pagination {
	if m.Returns == nil || !m.Returns.IsNamed() {
		return nil
	}
	resp := b.declByName[m.Returns.Name]
	if resp == nil || resp.Kind != ir.DeclStruct {
		return nil
	}
	// itemsField may be empty for a nested-page response (items live one
	// level down); each shape below re-checks what it needs.
	itemsField, itemType := pageItemsField(resp)

	// Body-cursor: the next-page token rides in the request body (the POST
	// search / bulk-changelog endpoints), not in query params. The iterator
	// mutates the body's token field between pages.
	if m.BodyParam != nil && itemsField != "" {
		if body := b.declFromParamsType(m.BodyParam.Type); body != nil {
			bodyTok := fieldGoName(body, "nextPageToken")
			nextField := fieldGoName(resp, "nextPageToken")
			if bodyTok != "" && nextField != "" {
				return &ir.Pagination{
					Shape:              ir.PaginationBodyToken,
					ItemType:           itemType,
					ItemsField:         itemsField,
					NextTokenField:     nextField,
					NextTokenBodyField: bodyTok,
				}
			}
		}
	}

	if m.OptsParam == nil {
		return nil
	}
	params := b.declFromParamsType(m.OptsParam.Type)
	if params == nil {
		return nil
	}

	// Token shape takes precedence: when both a token and startAt are
	// present (some endpoints offer both), prefer the cursor.
	if tokenParam := fieldGoName(params, "nextPageToken"); tokenParam != "" {
		// Top-level: response carries nextPageToken + items directly.
		if nextField := fieldGoName(resp, "nextPageToken"); nextField != "" && itemsField != "" {
			return &ir.Pagination{
				Shape:           ir.PaginationToken,
				ItemType:        itemType,
				ItemsField:      itemsField,
				NextTokenField:  nextField,
				NextTokenParam:  tokenParam,
				MaxResultsParam: maxResultsField(params),
			}
		}
		// Nested: the response wraps a *Page{nextPageToken, values} under a
		// single named field (Jira's *UsageDTO endpoints). Encode the page
		// fields as dotted accessors the iterator walks through the envelope.
		if env, page := b.nestedTokenPage(resp); env != "" {
			items, itemT := pageItemsField(page)
			return &ir.Pagination{
				Shape:           ir.PaginationToken,
				ItemType:        itemT,
				ItemsField:      env + "." + items,
				NextTokenField:  env + "." + fieldGoName(page, "nextPageToken"),
				NextTokenParam:  tokenParam,
				MaxResultsParam: maxResultsField(params),
			}
		}
	}

	// Offset (PageBean) shape.
	if fieldGoName(resp, "startAt") != "" && itemsField != "" {
		startAt := fieldGoName(params, "startAt")
		maxResults := maxResultsField(params)
		if startAt != "" && maxResults != "" {
			return &ir.Pagination{
				Shape:           ir.PaginationOffset,
				ItemType:        itemType,
				ItemsField:      itemsField,
				StartAtParam:    startAt,
				StartAtType:     fieldType(params, "startAt"),
				MaxResultsParam: maxResults,
				TotalField:      fieldGoName(resp, "total"),
				IsLastField:     fieldGoName(resp, "isLast"),
			}
		}
	}
	return nil
}

// nestedTokenPage finds a single response field whose (dereferenced) type
// is a struct carrying nextPageToken + an items slice — the page envelope
// of Jira's *UsageDTO endpoints. Returns the envelope field's Go name and
// the inner page Decl, or "" if there isn't exactly one such field.
func (b *Builder) nestedTokenPage(resp *ir.Decl) (string, *ir.Decl) {
	var envName string
	var inner *ir.Decl
	count := 0
	for _, f := range resp.Fields {
		t := f.Type.Deref()
		if t == nil || !t.IsNamed() {
			continue
		}
		d := b.declByName[t.Name]
		if d == nil || d.Kind != ir.DeclStruct {
			continue
		}
		if fieldGoName(d, "nextPageToken") == "" {
			continue
		}
		if items, _ := pageItemsField(d); items == "" {
			continue
		}
		count++
		envName, inner = f.GoName, d
	}
	if count == 1 {
		return envName, inner
	}
	return "", nil
}

// declFromParamsType dereferences *<Name>Params and returns the Decl.
func (b *Builder) declFromParamsType(t *ir.Type) *ir.Decl {
	t = t.Deref()
	if t == nil || !t.IsNamed() {
		return nil
	}
	return b.declByName[t.Name]
}

// pageItemsField returns the Go field name and element type of the response
// struct's page-items slice, preferring the conventional names.
func pageItemsField(d *ir.Decl) (string, *ir.Type) {
	for _, want := range []string{"values", "issues", "results"} {
		for _, f := range d.Fields {
			if f.JSONName == want && f.Type.IsSlice() {
				return f.GoName, f.Type.Elem
			}
		}
	}
	// Fall back to the sole slice field, if there is exactly one.
	var name string
	var elem *ir.Type
	count := 0
	for _, f := range d.Fields {
		if f.Type.IsSlice() {
			count++
			name, elem = f.GoName, f.Type.Elem
		}
	}
	if count == 1 {
		return name, elem
	}
	return "", nil
}

// fieldGoName returns the Go name of the field with the given JSON name, or
// "" if absent.
func fieldGoName(d *ir.Decl, jsonName string) string {
	for _, f := range d.Fields {
		if f.JSONName == jsonName {
			return f.GoName
		}
	}
	return ""
}

// maxResultsField returns the opts field controlling page size. The
// conventional name is "maxResults"; a few endpoints (findUserKeysByQuery,
// getBulkScreenTabs) use the singular "maxResult", which would otherwise hide
// their pagination.
func maxResultsField(d *ir.Decl) string {
	if n := fieldGoName(d, "maxResults"); n != "" {
		return n
	}
	return fieldGoName(d, "maxResult")
}

// fieldType returns the type of the field with the given JSON name, or nil.
func fieldType(d *ir.Decl, jsonName string) *ir.Type {
	for _, f := range d.Fields {
		if f.JSONName == jsonName {
			return f.Type
		}
	}
	return nil
}

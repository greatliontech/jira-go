package build

import (
	"errors"
	"fmt"
	"maps"

	"github.com/getkin/kin-openapi/openapi3"
)

// synthesize.go supplies response schemas the Jira spec omits. A handful of
// endpoints declare an empty {} 2xx body (only a non-machine-readable example),
// so the generator would otherwise fall back to json.RawMessage. Where the
// real shape is known and stable — confirmed against the live API, not guessed
// — we register it as a component schema here. The augmented schema then flows
// through the normal pipeline: it is named, generated as a Decl, and (when it
// is a PageBean) picked up by pagination detection. Tying the operation's
// response to the new type is done in overrides.go (explicitTypedResponses),
// so this file never has to touch Paths. This is the IR doing its job —
// supplying knowledge the spec lacks — not a special case in emit.
//
// Each injection is justified by a concrete observation. getBulkScreenTabs
// returns, confirmed live (jira-go.atlassian.net):
//
//	{"startAt":0,"maxResults":100,"total":30,"isLast":true,
//	 "values":[{"screenId":1,"tabId":10000,"tabName":"Field Tab"}, ...]}
//
// i.e. an offset PageBean of screen tabs — which also makes it auto-paginate.

const screenTabSchemaJSON = `{
  "type": "object",
  "description": "A screen tab returned by getBulkScreenTabs.",
  "properties": {
    "screenId": {"type": "integer", "format": "int64", "description": "The ID of the screen the tab belongs to."},
    "tabId":    {"type": "integer", "format": "int64", "description": "The ID of the tab."},
    "tabName":  {"type": "string", "description": "The name of the tab."}
  }
}`

const pageBeanScreenTabSchemaJSON = `{
  "type": "object",
  "description": "A page of screen tabs.",
  "properties": {
    "startAt":    {"type": "integer", "format": "int64", "description": "The index of the first item returned."},
    "maxResults": {"type": "integer", "format": "int64", "description": "The maximum number of items that could be returned."},
    "total":      {"type": "integer", "format": "int64", "description": "The number of items returned."},
    "isLast":     {"type": "boolean", "description": "Whether this is the last page."},
    "values":     {"type": "array", "description": "The list of screen tabs.", "items": {"$ref": "#/components/schemas/ScreenTab"}}
  }
}`

// synthesizedSchemas maps each injected component name to its schema JSON, in
// dependency order (a referenced type precedes its referrer). Each name is
// wired to an operation response by explicitTypedResponses in overrides.go.
var synthesizedSchemas = []struct{ name, json string }{
	{"ScreenTab", screenTabSchemaJSON},
	{"PageBeanScreenTab", pageBeanScreenTabSchemaJSON},
}

// withSynthesizedSchemas returns a doc whose component schemas include the
// synthesized types above, WITHOUT mutating the input: only a fresh
// Components and Schemas map are allocated; every existing entry is shared.
// (Callers — including the test harness — rely on the input document being
// left untouched.) Fails fast if a synthesized name now collides with a real
// spec schema, which would mean the spec moved under us.
func withSynthesizedSchemas(doc *openapi3.T) (*openapi3.T, error) {
	if doc.Components == nil || doc.Components.Schemas == nil {
		return nil, errors.New("synthesize: spec has no components.schemas")
	}
	schemas := make(openapi3.Schemas, len(doc.Components.Schemas)+len(synthesizedSchemas))
	maps.Copy(schemas, doc.Components.Schemas)
	for _, s := range synthesizedSchemas {
		if doc.Components.Schemas[s.name] != nil {
			return nil, fmt.Errorf("synthesize: %s already defined in spec (collision; revisit the synthesis)", s.name)
		}
		var schema openapi3.Schema
		if err := schema.UnmarshalJSON([]byte(s.json)); err != nil {
			return nil, fmt.Errorf("synthesize: parse %s: %w", s.name, err)
		}
		schemas[s.name] = &openapi3.SchemaRef{Value: &schema}
	}
	comp := *doc.Components
	comp.Schemas = schemas
	out := *doc
	out.Components = &comp
	return &out, nil
}

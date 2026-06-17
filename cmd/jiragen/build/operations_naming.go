package build

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/names"
)

// deriveMethodName picks the Go method name for an operation. Every Jira
// operation has a unique, descriptive operationId, so the name is simply
// its PascalCase form (getIssue → GetIssue). The path-based fallback is
// defensive; it is not exercised by the Jira document.
func (b *Builder) deriveMethodName(verb, path string, op *openapi3.Operation) string {
	if op.OperationID != "" {
		return names.TypeName(fixSpelling(op.OperationID))
	}
	return fallbackName(verb, path)
}

// operationIDTypos corrects known misspellings in Atlassian's operationIds so
// they don't propagate into exported Go identifiers. The IR exists to shape
// output; a vendor typo in a public name is exactly the kind of quirk we fix
// rather than reproduce. Corrected names diverge from the upstream operationId
// by design.
var operationIDTypos = []struct{ wrong, right string }{
	{"reconsile", "reconcile"},
	{"Reconsile", "Reconcile"},
}

func fixSpelling(s string) string {
	for _, t := range operationIDTypos {
		s = strings.ReplaceAll(s, t.wrong, t.right)
	}
	return s
}

// fallbackName derives <Verb><LastSegment> for an operation with no
// operationId.
func fallbackName(verb, path string) string {
	segs := nonParamSegments(path)
	suffix := ""
	if len(segs) > 0 {
		suffix = names.TypeName(segs[len(segs)-1])
	}
	switch verb {
	case http.MethodGet:
		return "Get" + suffix
	case http.MethodPost:
		return "Create" + suffix
	case http.MethodPut, http.MethodPatch:
		return "Update" + suffix
	case http.MethodDelete:
		return "Delete" + suffix
	}
	return suffix
}

func nonParamSegments(path string) []string {
	out := []string{}
	for _, s := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if s == "" || strings.HasPrefix(s, "{") {
			continue
		}
		out = append(out, s)
	}
	return out
}

// synthParamsName returns a unique Go name for an operation's query-params
// struct: <OperationId>Params, suffixed numerically on collision.
func (b *Builder) synthParamsName(opID string) string {
	base := "Params"
	if opID != "" {
		base = names.TypeName(fixSpelling(opID)) + "Params"
	}
	return b.uniqueDeclName(base)
}

// synthResponseName returns a unique Go name for an inline JSON response
// object: <OperationId>Response.
func (b *Builder) synthResponseName(opID string) string {
	base := "Response"
	if opID != "" {
		base = names.TypeName(fixSpelling(opID)) + "Response"
	}
	return b.uniqueDeclName(base)
}

func (b *Builder) uniqueDeclName(base string) string {
	if _, taken := b.declByName[base]; !taken {
		return base
	}
	for i := 2; ; i++ {
		candidate := base + strconv.Itoa(i)
		if _, taken := b.declByName[candidate]; !taken {
			return candidate
		}
	}
}

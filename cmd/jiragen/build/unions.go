package build

import (
	"github.com/getkin/kin-openapi/openapi3"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
)

// unionDeclFromSchema classifies a schema as a Go union interface
// (discriminator with propertyName → wire-tagged; oneOf/anyOf of named
// branches → untagged with required-field probes) and returns the
// corresponding DeclInterface, or nil when the schema is not a union.
//
// The full classifier lands in the unions chunk; this stub returns nil so
// declFromSchema treats every schema as enum/object/alias for now. Union
// schemas therefore produce no Decl yet — they are filled in once this is
// implemented.
func (b *Builder) unionDeclFromSchema(goName string, s *openapi3.Schema) *ir.Decl { //nolint:unused
	return nil
}

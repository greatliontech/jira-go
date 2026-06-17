package ir

// Spec is the complete result of the build + lower pipeline, ready for
// the emit stage to walk.
type Spec struct {
	Package    string
	APIVersion string // from OpenAPI info.version; emitted as an APIVersion const

	// ErrorType, when non-empty, names a Decl whose shape matches the
	// typed error schema the spec returns on 4xx/5xx responses
	// (Jira's ErrorCollection). The transport decodes into this type
	// when surfacing an *APIError.
	ErrorType string

	// ErrPrefix is the error-message prefix forwarded from the CLI,
	// e.g. "jira", so the build / lower / emit stages stay pure
	// functions of Spec.
	ErrPrefix string

	Decls     []*Decl
	Resources []*Resource
}

// Resource is one tag-grouped set of methods — emitted as
// `type <Name> struct { t *transport.Transport }` plus its methods,
// into gen_<lower>.go.
type Resource struct {
	Name    string
	Doc     string
	Methods []*Method
}

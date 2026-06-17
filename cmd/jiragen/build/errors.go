package build

// buildErrorType records the Decl that models Jira's error response shape.
// Every Jira 4xx/5xx response body is an ErrorCollection (errorMessages,
// errors, status); the transport decodes non-2xx bodies into core.APIError
// using that shape directly, so this is informational — it names the
// generated type callers can decode an APIError body into.
func (b *Builder) buildErrorType() {
	const errorSchema = "ErrorCollection"
	if _, ok := b.declByName[errorSchema]; ok {
		b.errorType = errorSchema
	}
}

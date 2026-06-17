package ir

// BodyKind discriminates how a Method's request body is serialized
// onto the wire.
type BodyKind int

const (
	BodyNone      BodyKind = iota
	BodyJSON               // application/json (or json-patch, via HTTPCall.BodyContentType), json.Marshal of BodyParam
	BodyMultipart          // multipart/form-data, via encodeMultipart()
	BodyRawStream          // raw io.Reader body with explicit content-type (text/plain, */*)
)

// RespKind discriminates how a Method's response body is decoded.
type RespKind int

const (
	RespNone          RespKind = iota
	RespJSONValue              // *T = json.Decode
	RespJSONList               // []T = json.Decode
	RespUnionProbe             // union interface, probe decoder
	RespUnionTagged            // union interface, wire-tag decoder
	RespRawBytes               // []byte, via transport.DoRaw
	RespAsyncLocation          // *AsyncTask, via transport.DoLocation (3xx Location)
)

// Param is one positional parameter on a generated Go method.
type Param struct {
	Name string // Go identifier
	Type *Type
	Doc  string

	// WireName is the original spec-side name preserved for error
	// messages and URL templates where the wire form must round-trip
	// exactly. Empty when the param has no spec-side counterpart
	// (e.g. ctx).
	WireName string

	// Format mirrors the OpenAPI `format:` keyword when the param is a
	// string. The emitter only attaches pre-flight validators for
	// formats it knows how to check locally (currently "uuid"); other
	// formats stay as pure documentation.
	Format string

	// Required, when true, means the spec declared this parameter as
	// mandatory. The emitter attaches a local pre-flight check for
	// string-typed required path/header params so an empty value
	// fails locally instead of producing an ambiguous server 400.
	Required bool
}

// Method is one Go method on a Resource.
type Method struct {
	Receiver string
	Name     string
	Doc      []string // godoc lines, already trimmed

	PathParams   []Param
	HeaderParams []Param
	BodyParam    *Param
	OptsParam    *Param // the `opts *<Op>Params` pointer when query params exist

	Returns *Type // nil for error-only methods

	Validators []Validator
	HTTPCall   HTTPCall
	Pagination *Pagination // nil when the operation doesn't paginate

	// Godoc-only metadata.
	Scopes     []string // security scopes, e.g. ["read:issue:jira"]
	Deprecated string   // non-empty when the operation is deprecated
}

// Validator is a pre-flight check emitted before the HTTP call. Cond
// is a Go boolean expression that is true when the check should
// reject the call.
type Validator struct {
	Cond    string
	Message string
	// Uses captures which emit-time helpers the condition references,
	// so the import computation doesn't have to scan Cond for
	// identifiers. Set by the lower pass.
	Uses ValidatorUses
}

// ValidatorUses is a bitfield of helpers a Validator.Cond refers to.
// Kept typed so lower/imports.go can decide which stdlib + internal
// packages the resource file must import without resorting to
// string-substring detection on Cond.
type ValidatorUses uint8

const (
	// UsesPattern: Cond contains a call to validate.MatchPattern.
	UsesPattern ValidatorUses = 1 << iota
	// UsesNumberAsFloat: Cond coerces a json.Number via validate.NumberAsFloat.
	UsesNumberAsFloat
)

// Has reports whether v includes the given flag.
func (v ValidatorUses) Has(flag ValidatorUses) bool { return v&flag != 0 }

// HTTPCall fully describes the transport call the method issues so the
// emitter can wire it up mechanically.
type HTTPCall struct {
	Method   string // "GET", "POST", ...
	PathExpr string // Go expression building the URL path

	BodyKind BodyKind
	BodyExpr string // Go expression for the body value
	// BodyContentType overrides the default Content-Type. Populated
	// for json-patch bodies (application/json-patch+json) and raw
	// bodies the transport should send verbatim (text/plain, */*).
	BodyContentType string

	RespKind RespKind
	RespType *Type  // target type for JSON decode; nil for RespNone / RespRawBytes
	Accept   string // Accept header override; empty = application/json

	// MultipartParts describes the typed parts of a multipart/form-data
	// body (BodyMultipart). Empty for non-multipart calls.
	MultipartParts []MultipartPart
}

// MultipartKind classifies a multipart/form-data part.
type MultipartKind int

const (
	MultipartFile  MultipartKind = iota // a file part (multipart CreateFormFile)
	MultipartField                      // a plain form field (multipart WriteField)
)

// MultipartPart is one typed part of a multipart/form-data request body.
type MultipartPart struct {
	FieldName string        // wire field name, e.g. "file" or "columns"
	ParamName string        // Go parameter name, e.g. "files" or "columns"
	Kind      MultipartKind // file vs plain field
	Repeated  bool          // the part accepts multiple values (a spec array)
	ElemType  *Type         // field parts: the scalar Go type written (e.g. string)
}

// PaginationShape classifies how the iterator advances.
type PaginationShape int

const (
	// PaginationOffset is Jira's classic PageBean paging. The request
	// carries startAt + maxResults query params; the response carries
	// a values[] slice plus optional total and/or isLast. The iterator
	// advances startAt by len(values) and stops on isLast, an empty
	// page, or startAt+len >= total.
	PaginationOffset PaginationShape = iota + 1
	// PaginationToken is Jira's newer cursor paging. The request
	// carries nextPageToken + maxResults; the response carries an
	// items slice plus nextPageToken (empty/absent when exhausted).
	// The iterator echoes the token until it is empty.
	PaginationToken
	// PaginationBodyToken is cursor paging where the nextPageToken
	// rides in the request *body* rather than query params (the POST
	// search / bulk-changelog endpoints). The iterator mutates the
	// body's token field between pages.
	PaginationBodyToken
)

// Pagination describes the iterator emitted as <Method>All.
type Pagination struct {
	Shape    PaginationShape
	ItemType *Type // element type of the page's items slice

	// ItemsField is the Go field on the response struct holding the
	// page items, e.g. "Values" or "Issues".
	ItemsField string

	// MaxResultsParam is the Go field on the opts struct controlling
	// page size, e.g. "MaxResults". Empty when the operation has none.
	MaxResultsParam string

	// Offset shape.
	StartAtParam string // opts field advanced by len(items), e.g. "StartAt"
	StartAtType  *Type  // Go type of the startAt opts field (for the += cast)
	TotalField   string // response field with the total count, e.g. "Total"; empty if absent
	IsLastField  string // response field flagging the last page, e.g. "IsLast"; empty if absent

	// Token shape.
	NextTokenField string // response field carrying the next-page token, e.g. "NextPageToken"
	NextTokenParam string // opts field echoing the token back, e.g. "NextPageToken"

	// Body-token shape: the field on the request-body struct that carries
	// the token back (the body param is the method's BodyParam).
	NextTokenBodyField string
}

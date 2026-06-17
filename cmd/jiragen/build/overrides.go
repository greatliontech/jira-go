package build

import "github.com/getkin/kin-openapi/openapi3"

// overrides.go centralizes the deliberate shaping decisions the generator
// makes for operations the Jira spec models poorly. The whole point of the
// IR is that we are NOT bound by the spec's framing — when the spec
// describes a capability badly (a binary download declared with no body, an
// upload modeled as a leaked server type, an async result hidden behind a
// 3xx), we generate the idiomatic Go we want instead. This file is the one
// reviewable place those decisions live, rather than being scattered
// through the build logic.
//
// Each decision is expressed as a structural RULE where a clean signal
// exists (so it survives a spec refresh and generalizes to new endpoints),
// and as an explicit operationId entry where no signal exists. Today only
// the response shape is overridden here; the request-body shape (idiomatic
// file upload) and async-result handling are applied once the emit stage
// can render them, through this same layer.

// responseShape overrides how an operation's success response is modeled,
// taking precedence over the default content-type-driven classification.
type responseShape int

const (
	responseDefault responseShape = iota
	// responseBinaryStream models the response as (io.ReadCloser, error)
	// for endpoints that stream file bytes but whose 2xx body the spec
	// leaves undeclared.
	responseBinaryStream
)

// operationOverride is the set of deliberate decisions for one operation.
// The zero value means "no override; use the default build behavior".
type operationOverride struct {
	response responseShape
	reason   string
}

// explicitBinaryStreams lists download operations that stream bytes but
// have no structural signal of their own (the spec declares the 2xx body
// as empty). Keyed by operationId; the value documents the decision.
var explicitBinaryStreams = map[string]string{
	"getAttachmentThumbnail": "streams a thumbnail image; the spec declares the 200 body as empty",
}

// overrideFor returns the deliberate override the generator applies to op.
func overrideFor(op *openapi3.Operation) operationOverride {
	// A 206 Partial Content response marks a byte-range binary download
	// (attachment content), even when its 200 body is under-declared.
	if hasResponseCode(op, "206") {
		return operationOverride{
			response: responseBinaryStream,
			reason:   "declares 206 Partial Content (byte-range binary download)",
		}
	}
	if reason, ok := explicitBinaryStreams[op.OperationID]; ok {
		return operationOverride{response: responseBinaryStream, reason: reason}
	}
	return operationOverride{}
}

func hasResponseCode(op *openapi3.Operation, code string) bool {
	return op.Responses != nil && op.Responses.Value(code) != nil
}

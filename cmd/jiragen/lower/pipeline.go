// Package lower runs IR-on-IR transformations between the build and emit
// stages. Each pass takes a *ir.Spec and mutates it in place, with no
// kin-openapi dependency.
package lower

import "github.com/greatliontech/jira-go/cmd/jiragen/ir"

// RunAll applies every lowering pass in the order the pipeline requires.
// The order is load-bearing:
//
//  1. Unions propagates marker-method membership through union variants;
//     must run before passes that rewrite or consult type references.
//  2. ReadOnly clones shared request/response Decls and re-targets
//     BodyParam.Type. Needs the original names still in place.
//  3. PromoteOptionalStructs wraps optional struct fields in pointers; runs
//     after ReadOnly so it sees the cloned request-body decls, and before
//     Validators so validators compute nil-checks against the pointer types.
//  4. Validators walks request-body and opts structs to emit pre-flight
//     checks. Runs before ResolveNames so error messages use spec-side JSON
//     names, unaffected by Go collision resolution.
//  5. ResolveNames is the final pass — it suffixes colliding method/enum-const
//     names and asserts decl-name uniqueness.
//
// RunAll is single-shot: it mutates spec in place and is NOT idempotent
// (a second run would re-clone and double the validators). Call it once.
func RunAll(spec *ir.Spec) {
	Unions(spec)
	ReadOnly(spec)
	PromoteOptionalStructs(spec)
	Validators(spec)
	ResolveNames(spec)
}

# jira-go — Specification

Authoritative requirements contract for `github.com/greatliontech/jira-go`: an idiomatic
Go client for the **Jira Cloud platform REST API v3**, whose binding code is **generated**
from the official OpenAPI document through an intermediate representation (IR) that we
control, so the output is Go-idiomatic rather than a mechanical transliteration.

Code conforms to this spec, not the reverse. Where this document and the implementation
diverge, this document wins until amended.

## 0. Canonical specs and the collapse contract

Two layered contracts govern this project:

1. **Upstream contract (top tier).** The Jira Cloud OpenAPI document
   (`specs/jira-platform.json`, see §1). It defines the wire truth: every operation, path,
   parameter, schema, status code. The generated Go surface is a **faithful collapse** of
   this contract into idiomatic Go — never *finer* (it must not invent capabilities,
   endpoints, or fields the API does not have) and never *coarser* (it must not silently
   drop operations, parameters, or fields the API does have; gaps are filed per
   "No silent downscoping", not coded around).
2. **Generator contract (this document).** The requirements the generator + runtime must
   satisfy. The generator is subordinate to the OpenAPI document exactly as a Plan is
   subordinate to a Spec: if the two disagree, the OpenAPI document is authoritative and
   the divergence is surfaced, not unilaterally resolved.

`Spec-first: canonical = Jira Cloud OpenAPI v3 (specs/jira-platform.json) + this spec;
contract = idiomatic Go projection of the REST API; mechanism = IR-driven codegen
(loader → ir → build → lower → emit) + hand-written runtime; collapse-check = the emitted
surface is the faithful idiomatic collapse of the OpenAPI document — coverage and shape
invariants (§7) forbid both finer and coarser projections.`

## 1. The upstream spec

- **Source:** `https://dac-static.atlassian.com/cloud/jira/platform/swagger-v3.v3.json`
  (the `_v` query parameter is the publisher's build id).
- **Vendored at:** `specs/jira-platform.json`. The build never fetches at generate time;
  it reads the vendored copy. `specs/VERSION` records the upstream `_v` build id and the
  document's `info.version`, and the SHA-256 of the vendored file.
- **Shape (informational, as of the vendored snapshot):** OpenAPI `3.0.1`; 420 paths;
  619 operations; 968 component schemas; 99 tags; 36 deprecated operations; 1152 readOnly
  properties; security schemes `OAuth2` (authorizationCode 3LO) and `basicAuth`.
- Refreshing the vendored spec is a deliberate, reviewed act (`task specs:update`), never
  an implicit step of generation.

## 2. Module layout

Two Go modules in one repository, tied by a `go.work`:

- **Library** (`github.com/greatliontech/jira-go`, repo root) — the generated client, the
  hand-written runtime, and public helper packages. Its only direct dependency is
  `golang.org/x/oauth2`.
- **Generator** (`github.com/greatliontech/jira-go/cmd/jiragen`) — the code generator. Its
  build-time dependency on `kin-openapi` (and its transitive tree) is isolated in this
  module so it never reaches library consumers.

```
jira-go/
  go.mod                       library module (deps: golang.org/x/oauth2)
  go.work                      workspace tying the library + generator modules
  Taskfile.yml                 build / vet / test / gen / specs:*
  .semrel.yaml                 development: true (pre-v1)
  specs/jira-platform.json     vendored OpenAPI document
  specs/VERSION                upstream build id + info.version + sha256
  docs/                        spec.md (this file), plan.md, issues/
  gen_types.go                 GENERATED: all schemas (structs, enums, aliases, unions)
  gen_<resource>.go            GENERATED: one per tag (resource + methods + iterators)
  gen_client.go                GENERATED: Client struct + New + resource accessors
  auth.go options.go errors.go …   hand-written runtime (package jira)
  doc.go                       package documentation
  internal/core/               Authenticator, APIError, shared runtime types
  internal/transport/          HTTP transport (auth modes), encoders, error decode
  internal/validate/           pre-flight value checks (required, pattern, bounds)
  pkg/adf/                      public: typed Atlassian Document Format builder
  cmd/jiragen/                 GENERATOR MODULE (own go.mod; deps: kin-openapi)
    go.mod                     module github.com/greatliontech/jira-go/cmd/jiragen
    main.go                    CLI: flags, wires loader→build→lower→emit
    loader/ ir/ build/ lower/ emit/    pipeline stages
    names/                     identifier mapping + initialisms
    golden/                    pinned public-API snapshot
```

The generated client lives at the **module root** (package `jira`): users import
`github.com/greatliontech/jira-go` and call `jira.New(...)`. `internal/*` is importable
because it shares the library module root; public helpers go under `pkg/`. The generator
writes its output into the library but does not import it — it references the runtime
import paths as strings — so the two modules stay dependency-independent.

**Single flat package (deliberate).** All ~1438 generated types and ~583 methods live in
one package (`jira`) rather than being split into per-tag subpackages. This is a chosen
trade-off: the 90 resource groups cross-reference each other's types heavily (an issue
embeds users, projects, statuses, …), so a flat namespace keeps those references
import-free and the call site short (`jira.IssueBean`, not `issues.Bean` + an import per
tag). The cost is a large `go doc jira` surface and occasional name pressure (resolved by
the naming pass — e.g. the helper is `FieldValue` because `Field` is the generated
field-metadata type). The resource grouping users actually navigate by is preserved on the
`Client` (`c.Issues`, `c.Projects`, …), which is the discovery entry point.

## 3. The generator pipeline

A direct port of the proven revolut-go architecture, **tailored to Jira and stripped of
Revolut-specific mechanisms** (currency types, JWS signed variants, x-fapi response
metadata, sandbox/production host aliases, retry-after units). Five stages, each with a
single well-defined responsibility; the IR is the shared vocabulary and imports nothing
from `kin-openapi` or any text-rendering package.

### 3.1 loader (`cmd/jiragen/loader`)
- Load the vendored JSON via `kin-openapi`'s `openapi3.Loader` with external-ref loading
  disabled (the document is self-contained).
- **Scrub** Jira-specific spec violations discovered during bring-up (e.g. `$ref` sibling
  keys forbidden by OpenAPI 3.0, parameter-only keywords on schema objects, non-numeric
  bounds). Scrubs are applied to the raw bytes/tree before parsing and are documented
  inline with the violation each one patches.
- **Unresolved-ref guard:** after parsing, scan components/schemas, parameters, request
  bodies, and responses for `$ref` entries whose `Value` is nil and fail loudly. A typo'd
  or dangling ref must stop the operator, never emit broken code. (See invariant I-REF.)

### 3.2 ir (`cmd/jiragen/ir`)
- `Type` — a resolved Go type: `Kind ∈ {Named, Prim, Pointer, Slice, Map, Raw}`, with
  `Elem/Key/Val` children and an `Imports` set. Renders to a Go expression via `GoExpr`;
  collects its transitive imports via `CollectImports`.
- `Decl` — a top-level declaration: `Kind ∈ {Struct, Enum, Alias, Interface}`, carrying
  fields / enum values / alias target / union variants as appropriate.
- `Field` — a struct field: JSON name, Go name, type, required/readOnly/writeOnly,
  doc, constraints (min/max, length, pattern, items), default documentation.
- `Method`, `Param`, `HTTPCall`, `Validator`, `Pagination` — the operation model.
- `Spec` — the whole result: package name, API version, error type, decls, resources.

### 3.3 build (`cmd/jiragen/build`)
OpenAPI document → `ir.Spec`. Single recursive type-resolution dispatch (`resolveType`).
- **types/decls:** component schemas → Decls (struct/enum/alias/interface); inline
  object/enum promotion to named Decls; `allOf` merge; map-only objects → `map[string]T`;
  `additionalProperties` alongside properties → catch-all `ExtraMap`; self-referential
  schemas wrapped in pointers to stay representable.
- **operations:** paths × methods → Resources (one per tag) and Methods. Path/header
  params attach to the method; query params are gathered into a synthesized `<Op>Params`
  opts struct. Request bodies classified `json | multipart | json-patch | raw`
  (the upstream document declares no `x-www-form-urlencoded` bodies, so the collapse
  carries no form-encoder — staying faithful, not finer, than the contract).
  Responses classified `json-value | json-list | union | raw-bytes | none`. Method names
  derive from `operationId` (§5). Deprecated operations are filtered unless
  `-include-deprecated`.
- **unions:** `discriminator` → wire-tagged sealed interfaces; pure-`$ref` `oneOf`/`anyOf`
  → untagged sealed interfaces with required-field probes. `allOf` is a merge, not a union.
- **pagination:** detect the two Jira shapes (§6).
- **errors:** detect the shared error schema (`ErrorCollection`) and record it as
  `Spec.ErrorType`.
- **overrides** (`build/overrides.go`): the deliberate shaping decisions for operations
  the upstream spec models *badly* — the IR exists precisely so the generated Go is not
  bound by the spec's framing. The API genuinely supports these; the spec describes them
  poorly, so we generate the idiomatic form instead. Decisions are expressed as structural
  **rules** where a clean signal exists (so they survive a spec refresh) and as an explicit
  operationId table where none does, all in one reviewable file. Current decisions: a 206
  Partial Content response (or an explicit entry) marks an under-declared binary download
  and is modeled as `(io.ReadCloser, error)`. Reserved for the emit chunk: idiomatic file
  upload (replacing the spec's `[]MultipartFile` body) and async-result handling (returning
  the task/`Location` for 3xx-success operations). This is *not* "inventing capabilities the
  API lacks" — it is choosing the best Go projection of capabilities the API has.

### 3.4 lower (`cmd/jiragen/lower`)
IR → IR idiomatic passes, applied in a load-bearing order:
1. **Unions** — wire variant structs back to the interfaces they implement (marker
   methods, discriminator dispatch), transitive closure over nesting.
2. **ReadOnly** — for a schema used as **both** a request body and a response that has any
   `readOnly` fields, clone it to `<Name>Input` with readOnly fields stripped and re-point
   the request at the clone. Response shapes keep readOnly fields.
3. **PromoteOptionalStructs** — wrap optional struct-typed fields in pointers so
   `omitempty` actually suppresses them (Go `omitempty` does not elide empty structs).
4. **Validators** — synthesize pre-flight checks (required fields, length/pattern/numeric
   bounds) from the request/opts struct trees; messages use spec-side JSON names.
5. **ResolveNames** — final exported-identifier collision resolution with deterministic
   suffixes; rewrite all references.
- **FileImports** computes per-file import sets from IR (no source string-scanning).

### 3.5 emit (`cmd/jiragen/emit`)
IR → Go source, mechanically. Per-file rendering: `gen_types.go` (all Decls + union
helpers), `gen_<resource>.go` (resource struct + methods + iterators), `gen_client.go`
(Client + accessors). All output passes through `go/format.Source`; godoc bullet lists are
normalized to match `gofmt -s`. Every file carries the `// Code generated … DO NOT EDIT.`
header. On a formatting failure the unformatted source is written to `<path>.bad` for
debugging and the run fails.

### 3.6 CLI (`cmd/jiragen/main.go`)
Flags: `-spec` (default `specs/jira-platform.json`), `-package` (default `jira`),
`-out` (default `jira`), `-resource` (repeatable tag allow-list; omit = all),
`-include-deprecated`, `-err-prefix` (default `jira`), `-v`. Output is deterministic: the
same spec produces byte-identical files (invariant I-DET).

## 4. Runtime (`internal/*` + public `jira` auth/client)

The generated code depends on a small, hand-written, stable runtime surface.

### 4.1 Authentication and base URL — two access modes
Jira Cloud exposes the REST API through two access modes with **different base URLs**; the
runtime supports both from the start:

- **Basic (API token):** email + API token sent via HTTP Basic auth against
  `https://{site}.atlassian.net`. Paths already include the `/rest/api/3/...` prefix, so
  the base URL is just the site origin. Constructor: `jira.BasicAuth(email, apiToken)`.
- **OAuth2 3LO:** a bearer access token against `https://api.atlassian.com/ex/jira/{cloudId}`.
  Paths append `/rest/api/3/...` after the cloud-id segment. Constructor:
  `jira.OAuth2(accessToken)` with the cloud-id supplied as a client option (or a base-URL
  option), because the cloud id is a per-tenant value resolved out of band.

Both are expressed through one interface:
```go
type Authenticator interface { Apply(*http.Request) error }
```
Auth and base URL are orthogonal `Client` options. `BasicAuth(email, apiToken)` and
`OAuth2(accessToken)` are **Options** that install the matching `Authenticator`;
`WithAuth(Authenticator)` installs a custom one. The base URL is set by
`SiteBaseURL(site)` or `CloudBaseURL(cloudId)` (or `BaseURL(raw)` as an escape hatch). The
caller pairs the matching base-URL and auth options; `New` requires a base-URL option and
an auth option (options are last-wins, so repeating a kind is harmless).
Joining an absolute API path onto the base URL is a string concatenation (not
`url.ResolveReference`) so the cloud base's `/ex/jira/{cloudId}` path prefix is preserved.

### 4.2 Transport (`internal/transport`)
- `Do(ctx, method, path, body, out)` — issue an authenticated request, JSON-encode the
  body when present, decode a 2xx JSON response into `out`, and translate any non-2xx into
  a typed error (§4.3).
- Variants for non-JSON flows: raw byte responses (avatars/attachments content),
  multipart upload (attachment add, which also requires the `X-Atlassian-Token: no-check`
  header), `application/json-patch+json`, and `*/*`/`text/plain` bodies.
- Config: `http.Client` (default 30s timeout), `User-Agent` (default `jira-go`),
  max response bytes (default cap), optional retry policy. No sandbox host-alias rewriting
  (Revolut-specific; dropped).

### 4.3 Errors (`internal/core`)
Non-2xx responses decode into a typed `*APIError` carrying the HTTP status code and the
parsed `ErrorCollection` (`errorMessages []string`, `errors map[string]string`,
`status int`). `APIError` implements `error`; helpers expose status and field errors. If
the body is not a well-formed `ErrorCollection`, the raw body is retained on the error.

### 4.4 Validation (`internal/validate`)
Minimal value checks used by generated pre-flight validators: required non-empty strings,
regex pattern match, numeric bounds, array length. Jira identifiers are predominantly
strings (`issueIdOrKey`, numeric ids, keys), not UUIDs; UUID checks are emitted only where
the spec declares `format: uuid`.

## 5. Naming

- **Resource (tag) → Go identifier:** strip spaces/parentheses, PascalCase, normalize
  initialisms. `Issue comments` → `IssueComments`; `JQL` → `JQL`; `Myself` → `Myself`.
  Resources are exposed as fields on `Client` (`client.Issues`, `client.IssueComments`).
- **Method name:** PascalCase of the `operationId`, with initialism normalization
  (`Id`→`ID`, `Url`→`URL`, `Jql`→`JQL`, `Api`→`API`, `Json`→`JSON`, etc.). `operationId`s
  are globally unique in the Jira spec, so PascalCasing them yields unique, unambiguous
  method names with no lossy tag-stem stripping (`Issues.GetIssue`, not a guessed
  `Issues.Get`). This favors unambiguous fidelity over terseness.
- **Type names:** component-schema names PascalCased + initialism-normalized; inline
  promotions named `<Parent><Field>`; collisions resolved deterministically by `lower`.
- **Enum constants:** `<TypeName><ValueName>`.

## 6. Pagination

Two shapes are detected and each emits an `<Method>All` iterator (Go 1.23 `iter.Seq2` or
an explicit `Next`-style iterator — settled at the emit chunk) over items, hiding paging:

- **Offset (`PageBean*`):** response carries `startAt`, `maxResults`, `values []T`, and
  optionally `total` and/or `isLast`; request carries `startAt`/`maxResults` query params.
  Advance `startAt += len(values)`; terminate on `isLast == true`, or `len(values) == 0`,
  or `startAt+len(values) >= total` when `total` is present.
- **Token (cursor):** response carries `nextPageToken` (absent/empty when exhausted) plus
  an items field (`values` or `issues`); request carries `nextPageToken`/`maxResults`.
  Advance by echoing the response token; terminate when the token is empty/absent.

Pagination is detected structurally (response shape + request params), never by endpoint
allow-list. An endpoint that fits neither shape emits only the single-page method.

## 7. Project invariants

Encoded at the strongest artifact the stage affords (test > golden > compile gate).

- **I-REF (referential integrity).** Every `$ref` in the consumed document resolves to a
  non-nil schema. *Violation:* a dangling ref emits a Go type referencing an undefined
  name → broken/uncompilable output. *Enforced:* loader guard + a loader test feeding a
  dangling ref and asserting an error.
- **I-COVER (no coarser collapse).** Every non-deprecated, non-filtered operation in the
  document is emitted exactly once, and every parameter/field of an emitted operation is
  present in the generated surface (or explicitly filed as a gap). *Violation:* a silently
  dropped operation/field makes the binding lie about the API. *Enforced:* a build test
  asserting emitted-operation count equals the spec's filtered-operation count; golden
  snapshot of the public surface.
- **I-DET (determinism).** The same spec produces byte-identical output across runs.
  *Violation:* map-iteration order leaks into output → noisy diffs, unreviewable changes.
  *Enforced:* sorted iteration throughout build/emit + a test generating twice and
  diffing.
- **I-COMPILE (well-formed output).** The generated `jira` package builds and `go vet`s
  clean. *Violation:* any emit defect. *Enforced:* `task check` over generated output +
  the generate-and-build gate (C8) + CI.
- **I-NAME (exported-identifier uniqueness).** All exported identifiers in the generated
  package are unique. *Violation:* duplicate type/method names → won't compile. *Enforced:*
  `lower/ResolveNames` + a test asserting uniqueness + I-COMPILE.
- **I-READONLY (request/response field correctness).** A type used as a request body omits
  `readOnly` fields; a type used as a response includes them. *Violation:* sending
  server-owned fields, or being unable to read them back. *Enforced:* `lower/ReadOnly` +
  a test on a schema used in both positions.
- **I-ERR (typed errors).** Every non-2xx response surfaces as `*APIError` carrying the
  status code and decoded `ErrorCollection`. *Violation:* callers cannot distinguish error
  classes. *Enforced:* transport test feeding 4xx/5xx bodies.

## 8. Ergonomic layers over the generated surface

The generated surface emits every operation and field. On top of it the client shapes the
endpoints the spec models poorly into idiomatic Go — this is the point of the IR: inject the
knowledge the spec lacks rather than reproduce its quirks.

- **Typed ADF (Atlassian Document Format).** Description/comment bodies are untyped in the
  spec (`any`). The `pkg/adf` package builds ADF documents (`adf.Doc`, `adf.Paragraph`,
  marks, …); an `adf.Node` marshals to ADF JSON and drops into any ADF field.
- **Typed multipart upload.** The multipart body is modeled from its schema: file-array
  bodies become `…(files ...FileUpload)`, object bodies become typed form-field params. The
  client builds the multipart body and sets `X-Atlassian-Token: no-check`.
- **Async tasks.** A `303`-with-`Location` operation returns a pollable `*AsyncTask`; the
  transport does not follow redirects (also avoids replaying `Authorization` cross-origin).
- **Body-cursor pagination.** POST endpoints whose cursor rides in the request body get an
  `…All` iterator alongside the offset and query-token shapes.
- **OAuth2 token refresh.** `OAuth2Source` pulls a fresh token per request from a caller
  source. `ClientCredentials` implements the 2LO (service-account) grant outright — it
  mints, caches, and refreshes the token via `golang.org/x/oauth2`. Only the 3LO
  interactive authorization-code consent runs in the caller's application; a browser
  redirect cannot live in a headless library.

Webhook *registration* endpoints are generated like any other operation; *receiving* and
parsing webhook deliveries has no schema in this REST document and is a server concern, so
it is not modeled.

## 9. Conformance

The implementation is conformant when: the generator regenerates the full `jira` package
deterministically from the vendored spec; `task check` (build + vet + test, race) is green;
the golden public-API snapshot is current; and invariants I-REF, I-COVER, I-DET, I-COMPILE,
I-NAME, I-READONLY, I-ERR are all enforced and passing.

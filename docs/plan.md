# jira-go — Implementation Plan

Roadmap derived from `docs/spec.md`. Breaks the work into commit-sized chunks, each run
through the adversarial review loop independently and landed as one commit (or a tight
sequence). Not authoritative — `docs/spec.md` and the OpenAPI document are. When this plan
and the spec diverge, the spec wins.

Ordering principle: the **runtime** (C2) lands before **emit** (C7) so emit targets a
stable runtime API; the **generator stages** (C3–C6) build the IR that emit renders;
**full generation** (C8) is the integration gate that exercises everything against 619 real
operations and loops fixes back into C3–C7.

## C0 — Project scaffold + spec vendoring
- `go.mod` (Go 1.26) + `kin-openapi` dependency; `Taskfile.yml`
  (`build`/`vet`/`test`/`check`/`gen`/`specs:update`/`specs:check`); `.semrel.yaml`
  (`development: true`); `README.md` skeleton; `docs/issues/README.md`.
- Vendor `specs/jira-platform.json`; write `specs/VERSION` (build id, info.version,
  sha256).
- Smoke: a throwaway `main` (or the loader, if C1 lands together) parses the vendored spec
  and prints counts. **Gate:** `go build ./...` green; spec loads.

## C1 — IR + loader/scrub
- Port `ir/{type,decl,method,spec}.go`, Jira-tailored: drop Revolut fields (currency
  shape, JWS/signed variants, response-metadata headers, host aliases, retry-after units).
- `loader/loader.go` (load + unresolved-ref guard, **I-REF**) and `loader/scrub.go`
  (Jira-specific patches, each documented with the violation it fixes).
- Tests: IR `GoExpr`/`CollectImports`; loader loads the real spec; loader rejects a
  synthetic dangling ref.
- **Gate:** unit tests green; loader parses the vendored spec with zero unresolved refs.

## C2 — Runtime (core/transport/validate + auth)
- `internal/core`: `Authenticator`, `APIError` + `ErrorCollection` decode (**I-ERR**),
  shared option types.
- `internal/transport`: `Do` + raw/multipart/json-patch variants; base-URL join; both auth
  modes; default `http.Client`, User-Agent, max-response-bytes.
- `internal/validate`: required/pattern/bounds/length helpers.
- Public (`jira/auth.go`, `jira/client.go` hand-written): `BasicAuth`, `OAuth2`,
  `SiteBaseURL`, `CloudBaseURL`, `New`, `Option`. (Generated `gen_client.go` lands in C8;
  hand-written client wiring lands here against a stub.)
- Tests against `httptest`: 2xx decode, 4xx/5xx → `*APIError`, both auth headers applied,
  correct base-URL join for each mode.
- **Gate:** runtime tests green (race).

## C3 — build: types/decls
- `build/build.go` (Builder + `FromOpenAPI`), `build/types.go` (single `resolveType`
  dispatch: prim/format detection, slices, maps, inline promotion, nullable→pointer,
  self-ref pointer wrapping), `build/decls.go` (component schemas → struct/enum/alias;
  `allOf` merge; map-only→alias; enum-vs-alias precedence).
- Tests on `IssueBean`, `ErrorCollection`, `PageBeanComment`, a string enum, an
  additionalProperties map, a self-referential schema.
- **Gate:** build tests green; decl set covers all 968 schemas without panics.

## C4 — build: operations
- `build/operations.go` (+ `operations_naming.go`, `responses.go`, `servers.go`): paths ×
  verbs → Resources/Methods; param lifting (path/header direct, query → `<Op>Params`);
  request-body classification (json/form/multipart/json-patch/raw); response
  classification (json-value/json-list/raw-bytes/none); `operationId`→method name +
  initialisms; deprecated filter; scopes; single base server.
- `build/errors.go`: detect `ErrorCollection` → `Spec.ErrorType`.
- `build/overrides.go`: the override layer (structural rules + explicit table) for
  endpoints the spec models poorly. C4 decision: under-declared binary downloads
  (`getAttachmentContent` via the 206 signal, `getAttachmentThumbnail` explicit) →
  `(io.ReadCloser, error)`.
- Tests: representative ops (getIssue with query opts, addAttachment multipart, avatar
  binary response, attachment-download override, a 204-no-content op); **I-COVER** count
  assertion.
- **Gate:** build tests green; emitted-op count == filtered-spec-op count.

> Deferred to C7 (need the emit stage to render the method shape), expressed through the
> same override layer — deliberate generator work, not gaps:
> - **Idiomatic attachment upload**: replace the spec's `[]MultipartFile` body with
>   `AddAttachment(ctx, key, files ...FileUpload)` (`FileUpload{Name, Content io.Reader,
>   ContentType}`), sending `file` parts with `X-Atlassian-Token: no-check`.
> - **Async-result handling**: for ~14 only-3xx-success operations, capture the `Location`
>   (disable redirect-following for those) and return the task id so callers can poll.

## C5 — build: unions + pagination
- `build/unions.go`: discriminator → wire-tagged interface + variants; pure-`$ref`
  oneOf/anyOf → untagged interface + required-field probes; discriminator-mapping-only →
  flattened struct.
- `build/pagination.go`: offset (`PageBean*`) + token (`nextPageToken`) detection (§6),
  including nested-page token envelopes (`*UsageDTO` → `*Page` one level down) via dotted
  accessors. Schema→Go-name collisions deduped up front (`reserveSchemaNames`) so two
  distinct schemas (e.g. `fields` vs `Fields`) never collapse to one decl.
- Tests on Jira's actual discriminator/oneOf/anyOf schemas and on a `PageBean*` endpoint,
  a top-level token endpoint, and a nested-page token endpoint.
- **Gate:** build tests green; union + pagination classification correct on real schemas;
  exact paginated-method counts pinned (63 offset + 8 token).

> Deferred to C7 (need the emit iterator): two POST endpoints carry the cursor in the
> request **body** (`getBulkChangelogs`, `searchAndReconcile…Post`), so auto-pagination
> must mutate the body between pages. Detected and rendered when the iterator emits.

## C6 — lower passes
- `lower/pipeline.go` (load-bearing order), `unions.go`, `readonly.go` (**I-READONLY**),
  `optionalstructs.go`, `validators.go`, `names.go` (**I-NAME**).
- Per-pass unit tests + a real-spec `RunAll` integration test.
- **Gate:** lower tests green.

> `FileImports` moved to C7: the per-file import set is a pure function of what *emit*
> renders, so it is co-located and co-tested with the emitter to prevent drift.

## C7 — emit + golden harness
- `emit/{emit,writer,types,methods,client}.go`: render Decls (struct/enum/alias/interface
  + union marshal/unmarshal), methods (signatures, validators, HTTP calls, pagination
  iterators), client; `go/format.Source` + doc-list normalization (**I-COMPILE** path);
  `<path>.bad` on format failure.
- `cmd/jiragen/api_golden_test.go` + `golden/`: pin the exported surface; `-update` to
  refresh.
- Tests on a tiny hand-built `ir.Spec` (struct/enum/method/iterator) → expected Go.
- **Gate:** emit unit tests green; golden harness runs.

## C8 — generate full surface + compile-fix loop
- Wire `task gen`; run `jiragen` over the vendored spec → full `jira` package (all 99
  tags). Iterate: `go build ./jira` + `go vet ./jira` surface generator edge cases; fix in
  C3–C7; regenerate. Determinism check (generate twice, diff → **I-DET**). Snapshot golden.
- **Gate:** `task check` green over generated output; **I-COMPILE**, **I-DET**, **I-COVER**,
  **I-NAME** all enforced and passing; golden current.

## C9 — docs, examples, release config
- `jira/doc.go`, README usage (both auth modes), a runnable example, an optional live
  integration test gated by a build tag + env (never hits the network under `task test`),
  finalize Taskfile `gen` + `specs:update`/`specs:check`.
- File `docs/issues/` entries for the §8 deferrals (typed ADF, OAuth2 token flow,
  webhooks).
- **Gate:** `task check` green; docs in sync; deferrals filed.

## Cross-cutting

- **Adversarial review loop** runs per chunk: stage with `git add -A`, mutation-test the
  delta, spawn a fresh-eyes reviewer with spec + plan + scoped diff, disposition every
  finding, converge before commit.
- **Commits:** conventional (`feat:`/`fix:`/`chore:`/`docs:`/`test:`), one coherent chunk
  each, only when the user asks. `development: true` ⇒ clean breaks are the default; no
  backcompat scaffolding for a non-existent installed base.
- **Determinism is non-negotiable** from C3 onward: every map walked in sorted key order.

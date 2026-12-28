# Plan 105 — External Services: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit. This plan and the OpenSpec change `openspec/changes/plan-105-external-services/` are committed before Task 1 as `docs(plan-105): implementation plan and OpenSpec change`.

**Goal:**
- **Registrations as metadata.** `ExternalServiceRegistration` deploys, retrieves and deletes through the Metadata API and is managed in Setup, bound to a Named Credential.
- **Conversion.** OpenAPI 2.0 and 3.0 input, JSON or YAML, becomes an equivalent OpenAPI 3.2 document, which the server stores, serves and runs; the original is kept byte for byte. A construct that can't be converted without changing behavior blocks the registration by name and JSON pointer.
- **Flow actions.** Each active operation is an invocable flow action typed by generated Apex-defined types; the flow HTTP Callout is a one-operation registration inferred from sample JSON.
- **Safe callouts.** A callout runs only when its segment has written nothing, with no transaction, lock or records connection held, under one budget per interview.

**Architecture:**
- **`internal/openapi`** (new, no database): JSON and YAML reading under size, depth and node limits; reference checks; 2.0 → 3.2 and 3.0 → 3.2 conversion; the native 3.2 allowlist; blockers; canonical JSON output.
- **`internal/extsvc`** (new): the model of a 3.2 document (operations, inputs, outputs, Apex-defined types, flow names), the update rules as a diff of two models, HTTP Callout inference, request building and response mapping as plain Go values, and the tables (`store.go`). It imports none of `metadata`, `formula`, `callout`, `flow`, so `internal/metadata` can import it.
- **`internal/calloutpath`** (new leaf, no internal imports): Plan 104's path check, moved out of `internal/callout` so `callout` and `extsvc` share it without an import cycle (D105-18).
- **`internal/metadeploy`**: the `ExternalServiceRegistration` applier (rank 46), retrieve from the table, delete with its guards, the conversion of rows stored before this plan. **`internal/dryrun`**: the type becomes known.
- **`internal/metadata`**: `Snapshot` carries the registration models, so every `flow.Compile` sees them and no call site changes.
- **`internal/flow`**: an Apex-defined value kind, Apex variables, the `externalService` action, callout graphs and their fingerprint. **`internal/flow/run`**: the action at run time.
- **`internal/records`**: the unit's *written* flag, segments, and `Automation.Callout`. **`internal/callout`**: a verbatim option, a process-wide in-flight limit, and the deadline passed to `Source.Load`.
- **`internal/platform`**, **`internal/flow/interviews`**, **`internal/flow/schedule`**: the segment driver on the REST, screen and queued paths; Setup endpoints; wiring. **Web:** one Setup page.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client. One new module, `go.yaml.in/yaml/v3` (Director, 2026-12-26), added in Task 3 and nowhere else.

**Spec:** [2026-12-26-plan-105-external-services-design.md](../specs/2026-12-26-plan-105-external-services-design.md) (it wins where this plan is less precise) ·
**Record:** `docs/compat/plan-105-external-services.md` (Task 1) ·
**Brief:** [plan-105-external-services.md](../../paths/plan-105-external-services.md) ·
**OpenSpec:** [`openspec/changes/plan-105-external-services/`](../../../openspec/changes/plan-105-external-services/proposal.md) ·
**Issue:** [#201](https://github.com/occupysaas/salescompel/issues/201) · **Builds on:** Plan 104 (credentials and the callout runtime), Plan 35 (metadata subset), Plan 44 (dry run), Plan 76 (a table-backed metadata type), the flow plans (interviews, scheduled paths, screen flows).

## Sources (no authorized org)

Nothing here is `observed`. The spec's "Sources" (S1 to S16) names the pages, read on 2026-12-26 (API 69.0). Task 1 writes each fact into the record with URL, date and mark. Where the spec or this plan marks a choice *(assumed)*, it stays `assumed` in the record and is listed under "What an observation should check".

## What the code does today

| Area | Where | Today |
|---|---|---|
| Deploy | `metadeploy/stored.go` (`StoredApplier`) | raw bytes in `sc_setup.metadata_components`; nothing checks them |
| Retrieve | `metadeploy/generate.go:39` `generate` | stored bytes |
| Deploy order | `metadeploy/engine.go:136` `ranks` | unranked; NamedCredential 44, PermissionSet 50, Flow 70 |
| Delete | `metadeploy/destructive.go:16` `destructive`; `credentials.go:309` `destructiveCredential` | deletes the component row; a Named Credential delete has no registration guard |
| Destructive order | `metadeploy/validate.go:165-176` (`deletes`: `WorkflowRule` first, `namedBeforeExternal`) | no flow → registration → credential order |
| Dry run | `dryrun/rules.go:180,187` | fallback `type-not-reviewed` |
| Revisions | `sc_catalog.revisions` → `Snapshot.Revision`; it keys the flow-definition cache (`records/automation_batch.go:272`) and the duplicate-rule cache (`records/duplicate_rules.go:20`); `workflow/store.go:20` `bump` raises both revisions; `metadata/admin.go:52` takes the exclusive catalog lock (`pg_advisory_xact_lock(739102)`, `lock_timeout` 5 s), `admin.go:65` `lockRevision` | a write that only bumps `sc_setup.revisions` is not seen by the catalog |
| Snapshot load | `metadata/catalog.go:20` `LoadSnapshot`, run by every scoped request (`platform/runtime.go:155`) and per row (`records/slots.go:234`) | reads objects and fields only |
| Flow actions | `flow/compile_calls.go:47` `call`, `:66` | only `emailSimple`; `formulaCallRef` (`:27`) needs a letter after the dot; automatic outputs typed `formula.TUnsupported` |
| Merge names | `formula/params.go:19` `mergeName` | a letter after each dot, so `{!Call.200}` is not a name |
| Action at run time | `flow/run/action.go` | `QueueEmail` only |
| Flow values | `flow/value/value.go:15` `Kind` | no Apex-defined kind |
| Catalog | `metadata/model.go:154` `Snapshot` | objects, fields, currencies |
| Imports | `callout` → `formula` → `metadata` | `metadata` importing `extsvc` forbids `extsvc` importing `callout` |
| Transactions | `records/transaction.go:20` `WithTenantTx` (shared `CatalogLock` 739102); `chunk_retry.go:22` `RetryChunk`; `save_context.go:164` `resetChunk` | one transaction per request, step or chunk |
| REST invoke | `platform/http_flow_actions.go:38` `serveFlowAction` | every input in one `s.within`, `run.Run` batched |
| Screen step | `platform/http_screen_flows.go:154`, `flow/interviews/store.go:263` `Start`, `step.go:60` `Next`, `store.go:372` `Prune` | one `withinTx` per step |
| Queued items | `flow/schedule/paths.go:92` `runPathChunk`, `:200` `renewLease`, `:260` `deleteItem`, `:264` `failItem`; `scheduled.go:84` `runSchedule` (200 records per transaction, `schedule_offset`) | `deleteItem` doesn't check `lease_owner` |
| Callouts | `callout/request.go:202` `Runtime.Do`, `:31` `Call`, `:101` `checkRest`, `:140` `isHex`; `headers.go:141-181` (`headerNameAllowed`, `headerValueAllowed` in `buildHeaders`); `client.go:120` (timeout), `:149` (`budget.start`), `:292` `acquire`; `limits.go:17` `Limits` (`PerTenant` 20, fails at once); `platform/callout_source.go:28` `calloutSource.Load`, `:68` `credentials.OpenSecrets(…, s.keys, …)` | built in Plan 104, called by nothing; `Load` gets the request's context |
| Workers | `platform/scheduler_worker.go:17` `OpenSchedulerWorker` (records pool only, no key ring); `runtime.go:77` `OpenRuntime` (logins-differ check `:93`) | the scheduler worker can't read secrets |
| Fixtures | `compat/fixtures/openapi/external-service.{json,yaml}` (3.0), `salesforce/einstein-bot-v5.yaml` | used by no Go test |

## Decisions made while planning

The spec's decisions hold (YAML module and the core subset: the Director, 2026-12-26). These settle what it leaves to the builder; the record holds each as a D105 row.

- **D105-01 Packages** as "Architecture" says. `internal/extsvc` returns requests as `extsvc.Request{Method, Path string; Header http.Header; Body []byte}` and takes and returns values as `any` trees (`map[string]any`, `[]any`, `string`, `*big.Rat`, `bool`, `nil`); `flow/run` converts them to and from `value.Value`.
- **D105-02 Tables** (`sc_setup`, PK `(tenant_id, id)`, ids made as the other setup tables make them, one migration `00NN_external_services.sql`, numbered at merge):
  - `external_service_registrations`: `name` (unique per tenant on `lower(name COLLATE "C")`), `label`, `description`, `named_credential` (text, resolved at callout time), `status` (`Complete`|`Incomplete`; a deploy accepts either case, as S1 lists `complete` and its sample shows `Complete`, and stores the capitalised form *(assumed)*), `provider_type` (`Custom`|`Standard`|`SchemaInferred`), `system_version int` (default 9), `service_binding text` (NULL when absent), `source bytea`, `source_version text`, `source_format` (`json`|`yaml`), `document text` (canonical 3.2 JSON), `properties int` (the model's property count, for the cache bound and the 400,000 limit), `notes jsonb` (conversion notes and warnings: code, pointer, text), `stored jsonb` (the stored-only fields: `schemaUploadFileName`, `schemaUploadFileExtension`, `schemaUrl`, `schemaAbsoluteUrl`), `revision bigint`, `created_by`, `created_at`, `changed_by`, `changed_at`.
  - `external_service_operations`: `(tenant_id, registration_id, name)`, `active bool`; FK to the registration `ON DELETE CASCADE`; unique on `lower(name COLLATE "C")` per registration.
  - `sc_flow.interviews` gains `busy_token text` and `busy_until timestamptz` (screen busy mark), both NULL by default.
- **D105-03 Snapshot and model cache.** `LoadSnapshot` reads only `id`, `name`, `revision`, `status`, `provider_type`, `service_binding`, `properties` and the operations; the `document` is fetched by id only when the cache misses. The cache in `internal/metadata` is process-wide, keyed `(tenant, registration id, revision)`, bounded at 256 entries and at 2,000,000 properties in total, least recently used dropped first *(assumed: the bound's numbers)*. A model is a pure function of the stored document, operations and binding.
- **D105-04 Codes.** Faults: `CALLOUT_UNCOMMITTED_WORK`, `CALLOUT_NOT_AVAILABLE_HERE`, `CALLOUT_FAILED`, `CALLOUT_INVALID_PARAMETER`, `CALLOUT_CATALOG_CHANGED` (spec); `CALLOUT_UNEXPECTED_STATUS` for an undeclared status and for a status ≥ 300 of a `SchemaInferred` registration; `CALLOUT_INVALID_RESPONSE` for a body that doesn't match the declared type. Conversion blockers are `openapi.Code` values: `encoding`, `version`, `size`, `depth`, `nodes`, `duplicate-key`, `yaml-tag`, `syntax`, `external-ref`, `ref-cycle`, `composition`, `discriminator`, `callback`, `binary`, `any-type`, `not`, `collection-format`, `cookie-parameter`, `parameter-content`, `get-body`, `server-variable`, `operation-servers`, `keyword` (native 3.2 outside the allowlist), `media-type`, `type-name-length`, `operation-name`. Nested anonymous arrays are not a blocker: the registration keeps them and flow activation refuses a field of such a type with `CodeUnsupportedOption` (Task 17).
- **D105-05 Dry run.** A registration that converts: `Supported`, `Info`, code `external-service-converted`, message with the source version and the count of active operations. A blocked one: one item per blocker, `Unsupported`, `Blocker`, code `external-service-blocked`, message `<openapi code> at <pointer>`. Both codes go into `dryrun/codes.go` `Codes`; `classify` (`dryrun/metadata.go`) special-cases the type as it does the credential types.
- **D105-06 Action form.** `actionType` `externalService`, `actionName` `<Registration>.<operation>`; outputs `responseCode`, each declared `<status>`, `<n>XX` and `default` (spec, assumed). `formulaCallRef` and `formula.mergeName` accept a segment of `[A-Za-z0-9_]+` after a dot.
- **D105-07 Segments.** `records.Segments` owns one interview's transactions. Its first segment is the transaction the entry point opens today; only a callout graph ever ends one, so every other flow runs as before. Holders (`records.Tx`, `Automation`, the formula `Querier`) keep one handle whose underlying `pgx.Tx` the driver swaps; after a revision change it replaces the snapshot behind the principal's `Catalog` pointer. Signature sketch: `(*Segments).Callout(ctx, fn func(context.Context) error) error` (checks the written flag, commits, runs `fn` with no transaction, begins the next segment, reloads access, catalog and sharing as `platform.(*Store).scoped` does, and returns `ErrCatalogChanged` when the graph's fingerprint moved).
- **D105-08 Fingerprint** of a compiled graph: SHA-256 over the flow version id, each used registration's `(id, revision)`, and for each object the graph uses its name, the flags the compiler reads (`Createable`, `Updateable`, `Deletable`, `Queryable`, `HasActiveValidationRules`, `HasWorkflow`) and the definition JSON of each used field as `metadata.DecodeDefinition` reads it (`Graph.Uses`, collected by the compiler), sorted by name.
- **D105-09 Format** of a document: invalid UTF-8 is refused (`encoding`) before characters are counted; for parsing only, a leading UTF-8 BOM is stripped (the stored source keeps it); JSON when the first byte after the BOM and whitespace is `{`, else YAML, and the format's size limit applies; a document that starts with `{` and fails as JSON is refused (`syntax`), with no fallback to YAML.
- **D105-10 Limits** are fields with the spec's values, lowered in tests: `openapi.Limits{JSONChars 10_000_000, YAMLChars 3_000_000, Depth 64, Nodes 1_000_000}`; `extsvc.Limits{Registrations 700, ActiveOperations 3000, TotalOperations 10000, ActiveObjects 3000, TotalObjects 10000, Properties 400000}` (S4 counts operations and objects separately; an object is active when an active operation or an active parent object uses it); `callout.Limits.InFlight` 64.
- **D105-11 Scheduler worker.** `OpenSchedulerWorker` opens the identity pool with `OpenRuntime`'s logins-differ check (`runtime.go:93`), and `serve` gives the worker store the key ring (`SetCredentialKeys`), so `calloutSource` can read and open secrets on the asynchronous path. A worker without keys faults `CALLOUT_FAILED` and reads no secret.
- **D105-12 Waiting.** Only the process-wide in-flight limit waits for a slot, within the callout's deadline; the per-tenant limit of 20 keeps failing at once (Plan 104 D104-06). The wait comes before `budget.start`, and the HTTP timeout is recomputed from what is left of the deadline after it. The slot is held until the caller has decoded the response: `Response.Release()` frees it, is idempotent and is safe on a nil `*Response`. Inside `internal/callout`, the two responses the caller never sees release their slot there: the first answer of the 401 or refresh repeat in `Runtime.Do`, and the token request's answer (`token.go:167`).
- **D105-13 Stored rows** are converted by the metadata worker and by `import load` before it deploys (`platform/load.go:107`), under the deploy's locks. The conversion bumps `sc_catalog.revisions` and `sc_setup.revisions`, applies no update rules, and leaves a row stored and reported when it would pass a count limit, as it does a blocked one.
- **D105-14 HTTP Callout edit.** The edit form is filled from the stored document (method, path, query parameters, the inferred types); a new sample re-infers. No sample is stored *(assumed)*.
- **D105-15 Same-bundle flows.** A registration validated in a deploy adds its model to the deploy's snapshot, so a flow in the same bundle compiles against it (rank 46 before Flow 70).
- **D105-16 Revisions.** Every registration write (deploy, delete, conversion, Setup) bumps `sc_catalog.revisions` and `sc_setup.revisions` in the same transaction, as `workflow/store.go:20` does. `extsvc.Store` never bumps a revision (`extsvc` can't import `metadata`): the bump runs in the caller, the `metadeploy` applier, destructive and conversion steps (Tasks 12 to 14), each through `metadata.BumpRevisionTx` and an `sc_setup.revisions` update. A Setup write (Task 29) builds the registration file, converts it once with no transaction open to refuse early, and queues it as a Metadata API deploy that it waits for (`deployRuleChange`, as validation rules, formula fields and flows do); a delete is a destructive deploy. The records login has only SELECT on `sc_catalog` (migration 0003), so the owner worker writes, checks the counts and the update rules and bumps both revisions under the deploy's locks (changed while building Task 29).
- **D105-17 Timeout.** S11 names 120 s as the timeout of an External Services callout (documented), so the action does not use Plan 104's default of 10 s; 120 s is also `callout.DefaultLimits().MaxTimeout`. The action's `Call.Timeout` is the smaller of 120 s and `budget.Left(limits)`, the time left of the interview's budget. The queued item's lease is renewed to that capped timeout plus 60 s (at most 180 s). The screen busy mark expires at the callout's deadline, which comes from the capped timeout, plus 60 s.
- **D105-18 Path check.** `callout.checkRest` and `isHex` move unchanged into `internal/calloutpath` as `CheckRest` and `IsHex`; `callout` and `extsvc` both call it, and no copy of the check exists.

## Decisions needed

Nothing is open.

## Gaps (details in the record)

- G105-01 The Director's exclusions: `allOf`, `oneOf`, `anyOf`, `discriminator`, callbacks, binary bodies, the any-type schema.
- G105-02 The spec's other "Not in this plan" items: Apex use, agent, bot and OmniStudio actions, other provider types, `schemaUrl` without `schema`, the REST `actions` resources, the canvas, Transform, `NewTransaction`, Pause in autolaunched flows.
- G105-03 `systemVersion` 1–8 behave as 9.
- G105-04 The Apex reserved word list, until Task 1 reads it.
- G105-05 A Setup-created registration retrieves as 3.2, which a Salesforce org rejects.
- G105-06 A callout subflow called from a flow that isn't a callout graph faults.
- G105-07 Apex-defined flow inputs and outputs over REST.
- G105-08 No Pause, so a flow can't call out after a write.
- G105-09 A REST batch of a callout graph loses batched queries.
- G105-10 Asynchronous callouts are at least once.
- G105-11 Server URLs with variables are refused (Salesforce accepts them and fails at run time).
- G105-12 Setup request bodies are capped at 12 MB while a JSON document may hold 10,000,000 characters: a multi-byte document under the character limit but over 12 MB is refused by Setup and accepted by a deploy.

## Global Constraints

- Clean room (`CLEAN_ROOM.md`): public documentation and the OpenAPI specifications only, in our own words. No claim is `observed`.
- **No secret anywhere.** Registrations hold none; errors, notes and logs never quote a value, body, query or header. Generated headers and bodies go out verbatim, never merge-field expanded, and still pass Plan 104's header and path checks.
- **No transaction, lock or records connection** is held during a callout. A callout never follows a write in the same segment.
- No source file over 500 lines (`sh scripts/check-file-size.sh`). Sizes on 2026-12-26: `metadeploy/credentials.go` 471 (Task 2 moves first), `dryrun/metadata.go` 417, `flow/compile.go` 405, `platform/http.go` 403 (must not grow; routes go into `http_setup_routes.go`, 32), `flow/value/ops.go` 399, `flow/interviews/store.go` 381, `compat/clients/node/test/candidate-openapi-inventory.ts` 498 (entries go into a new `candidate-openapi-inventory-plan105.ts`, imported by `-setup.ts`), `compat/clients/node/src/candidate-acceptance-contract.ts` 464 and `candidate-credentials-steps.ts` 454 (new files instead). A task that would take a file past 480 lines makes a move-only commit first.
- No test compares elapsed time to a limit (`AGENTS.md`, "Timing in tests"). Clocks, timers, deadlines, the in-flight limiter and the lease are seams; listeners block until the test releases them; no sleeps.
- Tests without a database use `t.Parallel()`; conversion and model tests are tables of one small document per construct. Database tests use few requests on one tenant, as subtests.
- New endpoints go into `api/candidate-openapi.yaml` with `x-source: docs/compat/plan-105-external-services.md`. UI text goes into `locales/messages/{en_US,de,fr,iw,pt_BR}.json`. Web work follows `docs/ui-ux.md`.
- Database tests need `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` on a throwaway PostgreSQL 17. A test skipped for want of them did not pass.
- **Checks before every commit** ("the checks" below):
  - Go: `gofmt -l .` prints nothing, `go vet ./...`, the task's tests with `-p 2 -count=1`, `sh scripts/check-file-size.sh`.
  - `web/`: `npm test`, `npm run build`. `compat/clients/node/`: `npm run typecheck`, `npm run format:check`, the task's tests.
  - After each commit `scripts/check-dco.sh upstream/main HEAD`; from Task 11 on also `scripts/check-migrations.sh upstream/main HEAD`.
  - Before the push `npm --prefix compat/clients/node run check`. Full acceptance and Playwright run in Actions.
- **safety-critical: risk-reviewer** marks a task whose files are on the project's list (`go.mod`, `go.sum`, `internal/migration`, `internal/metadata`, `internal/records`, the privilege matrix, `internal/platform` HTTP and runtime files, lockfiles); the planner reads the full staged diff, runs the checks and gets a pass with no must-fix. Tasks marked *review* get one because the spec asks for it (the callout limiter).
- Every commit is made with `git commit -s`.

## Security analysis and Review Focus

A reviewer tries each attack of the spec's "Security review" and names the test that stops it.

1. **Parser exhaustion.** `TestYAMLAliasBomb` (a billion-laughs document stops at the node budget), `TestYAMLDepthLimit` and `TestJSONDepthLimit` (65 levels), `TestSizeLimit` (one character over each limit, counted in characters with a multi-byte document; invalid UTF-8 refused first), `TestYAMLDuplicateKey`, `TestJSONDuplicateKey`, `TestYAMLTags` (`!!binary`, a custom tag), `TestRefCycles`, `TestSetupBodyCap` (a body over 12 MB is refused before it is read).
2. **Moving the call to another host.** `TestPathParameterEncoding`: values `../`, `a/b`, `%2F`, `?`, `#`, `@`, `//`, an e-mail address, `50%`: each stays inside its segment or faults `CALLOUT_INVALID_PARAMETER`, and the listener sees no other path or host. `TestServerURLPathOnly`: an absolute server URL contributes only its path.
3. **Header injection.** `TestHeaderParameterRefusals` and `TestVerbatimStillChecksHeaders`: CR LF, NUL and `Host` as header parameter values are refused also under `Verbatim`; `TestReservedHeaderParameters`: `Accept`, `Content-Type`, `Authorization` as parameter names are ignored with a warning in 2.0, 3.0 and native 3.2.
4. **Memory from a response.** `TestResponseDecodeLimits`: oversized body, 65-level body, unknown properties ignored; `TestInFlightLimit`: the 65th callout waits on the injected timer and fails with `limit` when its deadline passes; the slot stays taken until the response is released after decoding; `TestInFlightReleasedInside`: the 401 repeat and the token request release their own slots.
5. **Database held during a callout.** `TestNoTransactionDuringCallout`: a listener that blocks while the test runs a metadata deploy to completion, and checks that no backend holds the advisory lock 739102 (`pg_locks`, `locktype='advisory'`), that the records pool's `Stat().AcquiredConns()` is zero, and that no backend of the records role is `idle in transaction`.
6. **Stale graph.** `TestCatalogChangedDuringCallout`: a deploy changing a used field's type faults `CALLOUT_CATALOG_CHANGED`; one touching an unrelated object continues. `TestFingerprintFieldType`.
7. **Running twice.** `TestLeaseLapsedDuringCallout` (clock moved past the old lease; the lease was renewed; delete checks `lease_owner`), `TestScreenStepBusy` (second submit refused "step in progress"), `TestChunkErrorAfterCalloutNoRepeat` (the listener counts one request).
8. **A callout after a write.** `TestWrittenFlag` (each kind of write sets it; `resetChunk` keeps it; savepoint rollback restores it); `TestCalloutAfterWriteFaults`: `CALLOUT_NOT_AVAILABLE_HERE` in a save unit, a process and a non-callout subflow; `CALLOUT_UNCOMMITTED_WORK` inside the driver on the REST, screen and queued paths.
9. **A secret through flow data.** `TestVerbatimMergeFields`: `{!$Credential.Password}` in a body, a header and a query value arrives unchanged on the wire, also with `allowMergeFieldsInHeader` and `allowMergeFieldsInBody` true.
10. **Another organization.** `TestExternalServiceIsolation` (both tables, records login), `TestModelCacheByTenant` (two tenants, same registration names, different documents).
11. **Principal access.** `TestCalloutPrincipalAccess`: users with and without access, from REST and from the asynchronous path; access lost during a callout refuses the next callout; `TestSchedulerWorkerWithoutKeys`.
12. **Secrets in errors.** `TestCalloutErrorsHideValues`: a marker header value, body and query searched in fault messages, failure logs, notes and captured logs.
13. **A download rendered as a page.** `TestExternalServiceDownloads`: `{name}/source` and `{name}/document` answer with a fixed `Content-Type`, `Content-Disposition: attachment` and `X-Content-Type-Options: nosniff`.

---

### Task 1: Record

**Files:** Create `docs/compat/plan-105-external-services.md`. This plan and the OpenSpec change are already committed (`docs(plan-105): implementation plan and OpenSpec change`); this task only checks that the record and the change agree.

- [ ] **Step 1:** Write each fact from S1 to S16 into the record in our own words: URL, date read, mark (`documented` or `assumed`), in the layout of the Plan 104 record (How the sources were read, Sources, Release notes, Decisions, Gaps, What an observation should check, Changes met while building, Tests).
- [ ] **Step 2:** Read the Apex Developer Guide's reserved keywords page and list the words in the record (the model's `z0` rule needs them); quote S14's example class name for a label with a space. If it is not `…_Getx20Order_IN_body` for the label `Get Order`, change Task 10's expected value to match it before Task 10 starts. Check the release notes since API 66.0 for External Services, HTTP Callout and limit changes.
- [ ] **Step 3:** Record D105-01…18 and the spec's decisions as rows with marks, G105-01…12, and "What an observation should check": the flow metadata form of the action (`actionType`, `actionName`, output names); a 2.0 body parameter's `name`; merge fields in External Service requests; enum support of `systemVersion` 9; path parameter values with `/`, `@`, `%`; the `servers` interaction (`external-servers-vs-named-credential`) and `external-server-variables`; YAML 1.1 booleans; an undeclared status; the per-callout timeout (D105-17).
- [ ] **Step 4:** Check that every `D105-` and `G105-` number used in this plan, the OpenSpec change and the record exists in the record, and that the change's requirements match the record's decisions. The checks (docs only: file size). Commit `docs(plan-105): record and decisions`.

### Task 2: Make room in metadeploy/credentials.go (move only)

**Files:** Create `internal/metadeploy/credentials_destructive.go`; Modify `internal/metadeploy/credentials.go`.

- [ ] **Step 1:** Move `destructiveCredential` (`credentials.go:309`) and the helpers only it uses (`inUseText`, `dropDeletedCredential` if used only there) into `credentials_destructive.go` without change. `git diff --color-moved` shows only moved lines.
- [ ] **Step 2:** `go test -p 2 ./internal/metadeploy -run 'Credential' -count=1`; the checks. Commit `metadeploy: move the credential delete out of credentials.go`.

### Task 3: YAML module and reader — safety-critical: risk-reviewer

**Files:** Modify `go.mod`, `go.sum` (`go.yaml.in/yaml/v3`, nothing else); Create `internal/openapi/{node.go,yaml.go,yaml_test.go}`.

**Behaviour:** spec "Approaches", YAML. `type Node` is an ordered tree (`Kind` map, array, string, number, bool, null; `Keys []string`, `Values []*Node`, `Items []*Node`, `Text string`, `Line`, `Pointer`). `decodeYAML(src []byte, lim Limits) (*Node, error)` decodes with `yaml.Node`, resolves scalars by YAML 1.2's core schema (`yes`, `on`, `no`, `off` stay strings), writes a non-string key as its text (`200:` → `"200"`), expands anchors and aliases while counting every produced node against `lim.Nodes`, and refuses any tag outside the core schema, a duplicate key and depth over `lim.Depth`. Errors are `*openapi.Error{Code, Pointer}` and never quote a value.

- [ ] **Step 1:** Failing tests, no database, `t.Parallel()`: `TestYAMLAliasBomb` (nine-level billion laughs refused with `nodes` at a lowered budget, a modest alias use accepted with the right expansion), `TestYAMLTags`, `TestYAMLDuplicateKey`, `TestYAMLDepthLimit`, `TestYAMLCoreSchema` (`yes`, `on`, `~`, `0x1F`, `1e3`, `"200"`, `200:`), `TestYAMLKeyOrder`.
- [ ] **Step 2:** Run `go test -p 2 ./internal/openapi -run 'YAML' -count=1`. Expected: FAIL. **Step 3:** `go get go.yaml.in/yaml/v3@<latest tagged v3>`; `go mod tidy` shows only that module's lines; implement. **Step 4:** Same command passes; `go mod verify`; the checks; `risk-reviewer` on the staged diff (`go.mod`, `go.sum`, the decoder's budget). Commit `openapi: read YAML documents under a node budget`.

### Task 4: JSON reader, format, version, size and references

**Files:** Create `internal/openapi/{json.go,read.go,refs.go,errors.go,read_test.go,refs_test.go}`.

**Behaviour:** spec "Conversion" 1 and 2; D105-09, D105-10. `Read(src []byte, lim Limits) (*Doc, error)`: refuse invalid UTF-8 (`encoding`); strip a BOM for parsing only; detect the format; count characters (`utf8.RuneCount`) against the format's limit before parsing; decode JSON with `json.Decoder.Token` keeping order and refusing duplicate keys and depth over 64; a document starting with `{` that fails as JSON is `syntax`, never retried as YAML; find the version (`swagger: "2.0"`, `openapi: 3.0.x`, `openapi: 3.2.x`; 3.1 and others: `version`). `checkRefs(doc)`: only `#/...` references (`external-ref` otherwise), every target exists, a cycle through a named schema allowed, a cycle that never passes through a named schema refused (`ref-cycle`).

- [ ] **Step 1:** Failing tests, no database: `TestReadVersion` (2.0, 3.0.0, 3.0.3, 3.2.0, 3.1.0 refused, missing refused), `TestSizeLimit` (multi-byte, one character over; invalid UTF-8 refused as `encoding` before counting), `TestReadFormat` (BOM before `{` parsed as JSON and kept in the source bytes; `{` with a JSON syntax error refused as `syntax`; YAML flow mapping not starting with `{` read as YAML), `TestJSONDepthLimit`, `TestJSONDuplicateKey`, `TestJSONKeyOrder`, `TestRefCycles` (self-recursive named schema accepted; `#/components/schemas/A/properties/x` → itself refused), `TestExternalRefRefused` (`other.yaml#/X`, `https://…`), `TestErrorsHoldNoValue` (a marker string in the document never appears in any error).
- [ ] **Step 2:** `go test -p 2 ./internal/openapi -run 'Read|Size|JSON|Ref|Errors' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `openapi: read JSON documents, formats, versions and references`.

### Task 5: Convert OpenAPI 2.0

**Files:** Create `internal/openapi/{convert2.go,convert2_params.go,convert2_test.go}`.

**Behaviour:** spec "Conversion" 3, every bullet: servers from `basePath` (relative) with `host`/`schemes` kept as `x-salescompel-source-host`; `definitions`, `parameters`, `responses` to `components` with every `$ref` rewritten (a `#/parameters/` body or form parameter to `#/components/requestBodies/`); non-body parameter keywords into `schema`; body parameter to `requestBody` with `consumes` and `x-salescompel-body-name`; `formData` to an `application/x-www-form-urlencoded` body (`multipart/form-data`, `type: file`: `binary`); `produces` to response `content`; S9 defaults; `collectionFormat` table (`csv` by placement, `multi`, `ssv`, `pipes`; `tsv` and other placements: `collection-format`); boolean exclusive bounds to numbers; `x-nullable` to a `null` type member; `allowEmptyValue` kept. Each move adds a conversion note `{code, pointer, text}`.

- [ ] **Step 1:** Failing tests, no database, a table of one small 2.0 document per bullet with the expected 3.2 fragment, including each refusal and its pointer.
- [ ] **Step 2:** `go test -p 2 ./internal/openapi -run 'Convert2' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `openapi: convert OpenAPI 2.0 to 3.2`.

### Task 6: Convert OpenAPI 3.0 and check native 3.2

**Files:** Create `internal/openapi/{convert3.go,native.go,convert3_test.go,native_test.go}`.

**Behaviour:** spec "Conversion" 4: `nullable` to a `null` type member and `null` in an `enum`; boolean exclusive bounds; `example` kept; keys beside `$ref` dropped with a note; a server URL with a variable refused (`server-variable`); only `servers[0]` used, others a warning; `servers` on a path item or operation refused (`operation-servers`); a parameter with `content` refused (`parameter-content`); security, tags and external docs kept. Native 3.2: the allowlist (3.0 vocabulary, a `type` array of one type plus `null`, `$ref`); several non-null types, `const`, `prefixItems`, `if`/`then`/`else`, `$defs`, `unevaluated*`, the `query` method and `additionalOperations` refused (`keyword`) by name. The reserved header rule is Task 7's.

- [ ] **Step 1:** Failing tests, no database: one document per bullet, 3.0 and native 3.2, expected fragment or code and pointer.
- [ ] **Step 2:** `go test -p 2 ./internal/openapi -run 'Convert3|Native' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `openapi: convert OpenAPI 3.0 and check native 3.2`.

### Task 7: Common pass: blockers, reserved headers and the canonical document

**Files:** Create `internal/openapi/{convert.go,block.go,canonical.go,block_test.go,canonical_test.go}`.

**Behaviour:** spec "Conversion" 4 (header parameters), 5 and 6. `Convert(src []byte, opt Options) (*Result, error)` with `Options{Limits; ServiceBinding map[string]string}` and `Result{SourceVersion, SourceFormat string; Document []byte /* canonical JSON */; Notes, Warnings []Note; Blockers []Blocker}`. One pass over the 3.2 tree, whatever the input version: header parameters named `Accept`, `Content-Type` or `Authorization` (any case) are removed with a warning; blockers, each with code and pointer: `composition` (`allOf`, `oneOf`, `anyOf`), `discriminator`, `callback`, `binary` (`format: binary`, `application/octet-stream`), `any-type` (a schema with no type after resolution, not only `{}`), `not`, `cookie-parameter`, `get-body`, `media-type` (neither supported nor mapped by `serviceBinding`). Canonical output: `openapi: 3.2.0`, the original `info`, document order kept, compact JSON with no HTML escaping.

- [ ] **Step 1:** Failing tests, no database: one document per blocker in 2.0, 3.0 and 3.2, JSON and YAML (a generated table), each giving exactly its code and pointer; `TestReservedHeaderParameters` (2.0, 3.0 and native 3.2: removed, one warning each); `TestBlockersNeverDropSilently` (a document with two blockers reports both); `TestCanonicalStable` (convert twice, equal bytes; key order of the input kept).
- [ ] **Step 2:** `go test -p 2 ./internal/openapi -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `openapi: blockers, reserved headers and the canonical 3.2 document`.

### Task 8: The model

**Files:** Create `internal/extsvc/{model.go,names.go,types.go,reserved.go,model_test.go,names_test.go,equivalence_test.go}`, `compat/fixtures/openapi/external-service-v2.json`, `compat/fixtures/openapi/external-service-v2.yaml`.

**Behaviour:** spec "Model". `Build(reg Registration, doc []byte) (*Model, []openapi.Blocker, error)` with `Registration{Name, NamedCredential, ProviderType string; Active map[string]bool; ServiceBinding map[string]string}`. `Model{Operations []Operation; Types map[string]*Type; Server string /* path */; Properties int}`; `Operation{Name, Method, Path string; Inputs []Param; Outputs []Output; RequestMedia, ResponseMedia []string; Active bool}`. Names: `operationId`, else method lower case plus each path segment, encoded (S8: invalid characters, `_` and a leading digit to `x<hex>`, a reserved word prefixed `z0`: the Apex reserved words of the record plus `type`, which S8's example encodes as `z0type`); names unique ignoring case (`operation-name`). Types: `ExternalService__<Registration>_<Schema>`, `ExternalService__<Registration>_<operation>_<IN|OUT>_<code|body>[_<property>…]`; over 255 characters `type-name-length`. Data types per the spec's table, `integer` as Number scale 0, enum as its base type, map field `properties`, untyped `additionalProperties` warned. Defaults (2.0: the property's; 3.0: the outermost; a mismatched default ignored; an `integer` default only with a `format`, S10). Outputs `responseCode`, each declared status, range and `default`; none declared: `default` String. Nested anonymous arrays are kept and marked (`Type.NestedArray`), never a blocker. Methods other than GET, PATCH, PUT, POST, DELETE ignored with a warning.

- [ ] **Step 1:** Failing tests, no database: names (`operationId`, derived names, reserved words and `type` → `z0type`, leading digit, `_`, case clash), each data type row, defaults (an `integer` default without `format` ignored), outputs, the 255 limit, a nested array kept with no blocker; `TestEquivalence`: the 3.0 JSON and YAML fixtures and the two new 2.0 fixtures of the same API give equal models (operation names, parameters, types, media types, outputs); `TestEinsteinBot`: `einstein-bot-v5.yaml` converts or is blocked only by named codes, and the test lists the codes it expects.
- [ ] **Step 2:** `go test -p 2 ./internal/extsvc -run 'Model|Name|Type|Equivalence|Einstein' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `extsvc: operations, types and names from a 3.2 document`.

### Task 9: Update rules

**Files:** Create `internal/extsvc/{diff.go,diff_test.go}`.

**Behaviour:** spec "Update rules (S13)". `CheckUpdate(old, new *Model) []Refusal`, each naming the operation, object or property: refused are deleting or deactivating an active operation, deleting a required parameter of an active operation, a required property of an active object, an object an active operation references, and a type change of a required item of an active operation or object; a rename counts as a delete; a case change of a name, descriptions and examples are allowed; a changed Named Credential is allowed.

- [ ] **Step 1:** Failing tests, no database: a table of old/new model pairs, one per allowed and per refused rule.
- [ ] **Step 2:** `go test -p 2 ./internal/extsvc -run 'Update' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `extsvc: update rules for a re-registration`.

### Task 10: HTTP Callout inference

**Files:** Create `internal/extsvc/{infer.go,infer_test.go}`.

**Behaviour:** spec "HTTP Callout". `Infer(f CalloutForm) (doc []byte, err error)` with `CalloutForm{Service, Label, NamedCredential, Method, Path string; Query []QueryParam; RequestSample, ResponseSample []byte; Overrides map[string]string}`; checks the service name (letter first, letters and digits), path (`/` first, no `?`, letters, digits, `_`, `/`, `{name}`), method list; JSON inference (object, array of the first element's type with mixed types refused, string, Integer, Double for a fraction or exponent, Boolean, `null` → String, `""` as whole body refused, depth 15); type names `ExternalService__<Registration>_<label with each space as x20>_IN_body` and `…_OUT_2XX`; output `2XX`; a DELETE may have a body. The result is a native 3.2 document that `openapi.Convert` accepts and `Build` turns into one operation.

- [ ] **Step 1:** Failing tests, no database: each inference row; the 16-level body refused; `[1,"a"]` refused; `""` refused; the label `Get Order` gives `ExternalService__<Registration>_Getx20Order_IN_body` and `…_Getx20Order_OUT_2XX` (the spec's rule; Task 1 may change it to S14's quoted example); overrides change a field's type; the round trip through `Convert` and `Build`.
- [ ] **Step 2:** `go test -p 2 ./internal/extsvc -run 'Infer' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `extsvc: infer an HTTP Callout from sample JSON`.

### Task 11: Tables and privileges — safety-critical: risk-reviewer

**Files:**
- Create: `internal/migration/migrations/00NN_external_services.sql` (next free number now, renumbered at merge), `internal/migration/external_services_test.go`, `internal/platform/external_service_privileges_test.go`
- Modify: `internal/migration/migrate.go` (manifest entry after `0055_credentials.sql`), `internal/platform/runtime_privileges.go:48` (both tables in `setupTables`), `internal/migration/users_permissions_test.go:306` (the table list of `TestSetupTablesForceRLS`), `compat/schemafixture/main.go` (`tenant-counts`)

**Behaviour:** D105-02. RLS enabled and forced, `tenant_isolation` policy, owner and grants as `0055_credentials.sql` does for the non-secret tables (records: SELECT, INSERT, UPDATE, DELETE; identity: nothing). The `sc_flow.interviews` columns.

- [ ] **Step 1:** Failing tests: `TestExternalServicesUpgrade` (an existing tenant gains the tables and columns and ends equal to a new one); `TestExternalServiceIsolation` (tenant B reads 0 rows of A; an insert for A in B's scope fails `42501`); `TestExternalServicePrivileges` (`runtimeTablesSafe` refuses an identity grant and RLS or FORCE off on either table); a registration delete cascades to its operations.
- [ ] **Step 2:** `go test -p 2 ./internal/migration -run 'ExternalService|SetupTablesForceRLS' -count=1` and `go test -p 2 ./internal/platform -run 'ExternalServicePrivileges|Runtime' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks; `scripts/check-migrations.sh upstream/main HEAD` after the commit; `risk-reviewer` (migration, `runtime_privileges.go`). Commit `migration: tables for External Service registrations`.

### Task 12: Store and deploy

**Files:** Create `internal/extsvc/{store.go,store_test.go,metadata.go,metadata_test.go}`, `internal/metadeploy/{external_services.go,external_services_test.go}`; Modify `internal/metadeploy/engine.go` (`init`: `RegisterApplier("ExternalServiceRegistration", …)`; `ranks`: `"ExternalServiceRegistration": 46`), `validate.go:151` (excluded from the generic remainder).

**Behaviour:** spec "Metadata" (fields kept, refused, rules, order, the six deploy steps, warnings, update rules); D105-10, D105-16. `extsvc.ParseMetadata(node)` returns the registration or refusals: `label` and `schema` required; `namedCredentialReference` wins over `namedCredential`, resolved as a name, which must exist or be in the bundle; `schemaType` `OpenApi` or absent; `serviceBinding` JSON `{"compatibleMediaTypes":{…}}` mapping only to the three types; `registrationProviderType` `Custom`, `Standard`, `SchemaInferred` or absent; the refused fields when not empty; `systemVersion` 1–9, default 9; `operations` names that exist in the document. The applier runs size, parse, conversion, model, counts (700; 3,000 active and 10,000 total operations; 3,000 active and 10,000 total objects; 400,000 properties, with this deploy), then `CheckUpdate` against the stored model; the first error fails the component with the construct and pointer; warnings become deploy messages on a successful component. `extsvc.Store` writes the rows and the row's `revision` only; the `metadeploy` applier's step bumps `sc_catalog.revisions` (`metadata.BumpRevisionTx`) and `sc_setup.revisions` (D105-16).

- [ ] **Step 1:** Failing tests: `ParseMetadata` table, no database; with the database, few requests on one tenant: a bundle with a Named Credential and a registration deploys in one go (the flow in the same bundle joins in Task 18); a snapshot loaded after the deploy has a higher `Revision` (`TestExternalServiceDeployBumpsCatalog`); each refusal writes nothing and bumps nothing; a redeploy allowed and one refused by each update rule (one subtest each); counts at lowered limits (operations and objects, active and total, each on its own); `status` `Incomplete` stored; an unlisted operation inactive; a warning on a successful component; no failure message quotes a marker value from the document.
- [ ] **Step 2:** `go test -p 2 ./internal/extsvc ./internal/metadeploy -run 'ExternalService|ParseMetadata' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass, with the existing order tests unchanged; the checks. Commit `metadeploy: deploy External Service registrations into their tables`.

### Task 13: Retrieve, delete and dry run

**Files:** Create `internal/metadeploy/{external_services_retrieve.go,external_services_destructive.go,external_services_retrieve_test.go}`, `internal/dryrun/external_services.go`; Modify `metadeploy/generate.go:39`, `destructive.go:16` (case), `credentials_destructive.go` (a Named Credential a registration names can't be deleted unless the registration is deleted in the same manifest), `validate.go:170` (destructive order, beside `namedBeforeExternal`: flows, then registrations, then Named Credentials, then External Credentials), `dryrun/rules.go`, `dryrun/metadata.go` (`classify` hook, one call), `dryrun/codes.go`, `dryrun/rules_test.go`.

**Behaviour:** spec "Delete", "Retrieve", "Dry run"; D105-05, D105-16. Retrieve: the original in `<schema>` byte for byte, `schemaType` `OpenApi`, `operations` sorted by name, other kept fields as stored. Delete refused while any stored flow version (`sc_catalog.flow_versions`) names one of its actions (`<Registration>.<op>`) or types (`ExternalService__<Registration>_`); the message names one flow. The `metadeploy` destructive step bumps both revisions after `extsvc.Store` deletes the row (D105-16).

- [ ] **Step 1:** Failing tests: deploy → retrieve gives the deployed file with the same `<schema>` bytes (JSON and YAML, one with a BOM); a Setup change shows in a retrieve; the delete refused with a flow named, allowed in a manifest that deletes the flow too, and bumping `sc_catalog.revisions`; a Named Credential delete refused while named; the dry run items for a 2.0 document (source version `2.0`, active count) and a blocked one (each code).
- [ ] **Step 2:** `go test -p 2 ./internal/metadeploy ./internal/dryrun -run 'ExternalService|Rules' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `metadeploy: retrieve, delete and dry-run External Service registrations`.

### Task 14: Convert rows stored before this plan — safety-critical: risk-reviewer

**Files:** Create `internal/metadeploy/{external_services_convert.go,external_services_convert_test.go}`; Modify `internal/platform/metadata_worker.go` (after `ConvertStoredCredentials`), `internal/platform/load.go:107` (beside `ConvertTenantCredentials`), `internal/migration/external_services_test.go` (the upgrade test runs the conversion).

**Behaviour:** spec "Data", last part; D105-13, D105-16. Per tenant, one transaction under the deploy's locks in their order; idempotent; no update rules; a converting document within the count limits becomes a row (through `extsvc.Store`) and its `metadata_components` row is removed, and the conversion step in `metadeploy` bumps `sc_catalog.revisions` and `sc_setup.revisions` in that transaction; a blocked one, or one that would pass a count limit, stays and is logged with its codes (never a value) and reported by the dry run.

- [ ] **Step 1:** Failing tests: a stored 3.0 registration becomes a row and the catalog revision rises; a second run changes nothing and bumps nothing; a blocked one stays and is logged; at a lowered registration limit the extra one stays and is reported; the upgrade test covers both; the worker and `import load` converting one tenant at once give one result.
- [ ] **Step 2:** `go test -p 2 ./internal/metadeploy -run 'ConvertExternal' -count=1`, `go test -p 2 ./internal/migration -run 'ExternalServicesUpgrade' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks; `risk-reviewer`. Commit `metadeploy: convert stored External Service registrations once`.

### Task 15: Registration models in the snapshot — safety-critical: risk-reviewer

**Files:** Create `internal/metadata/{external_services.go,external_services_cache.go,external_services_test.go}`; Modify `internal/metadata/model.go:154` (`Snapshot.ExternalServices map[string]*extsvc.Model`, keyed by lower-case name, and `(Snapshot).ExternalService(name)`), `catalog.go:20` (`LoadSnapshot` reads `id, name, revision, status, provider_type, service_binding, properties` and the operations; the cache fetches `document` by id on a miss).

**Behaviour:** spec "Registrations in the snapshot"; D105-03. `Incomplete` registrations carry no active operations. A model build error makes the registration absent and logs once per `(tenant, id, revision)`. The cache seam `fetchDocument` is a package variable tests can count.

- [ ] **Step 1:** Failing tests: `TestModelCacheByTenant` (Review Focus 10); a warm load reads no `document` (the seam counts zero fetches); a revision bump fetches once; eviction by entry count and by total properties (lowered bounds); a snapshot without registrations is equal to today's (existing catalog tests unchanged).
- [ ] **Step 2:** `go test -p 2 ./internal/metadata -run 'ExternalService|ModelCache' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass, with all `internal/metadata` tests; the checks; `risk-reviewer` (`metadata.Snapshot`). Commit `metadata: carry External Service models in the catalog snapshot`.

### Task 16: Apex-defined values

**Files:** Create `internal/flow/value/{apex.go,apex_ops.go,apex_test.go}`; Modify `value/value.go` (`KApex`; `Type.Object` is the class name), `encode.go`, `json.go`, `runtime.go` (`Size`).

**Behaviour:** spec "Apex-defined values". `ApexClass{Name string; Fields []ApexField{Name, Wire string; Type Type}}` given through a `Classes` lookup; a value is an ordered field list; collections and nested classes; `Encode`/`Decode`, `Wire`, the interview byte limit, the map field carried unchanged; `FromWire(t Type, classes Classes, raw any)`.

- [ ] **Step 1:** Failing tests, no database: round trips of nested and collection values, the map field kept byte for byte, size counted, a type mismatch refused naming the field; the existing value tests unchanged.
- [ ] **Step 2:** `go test -p 2 ./internal/flow/value -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `flow: Apex-defined values`.

### Task 17: Apex variables in flows

**Files:** Create `internal/flow/{compile_apex.go,compile_apex_test.go}`, `internal/flow/run/apex_test.go`; Modify `flow/compile_resource.go` (`dataType` `Apex` with `apexClass`, single or collection), `run/expr.go` (`{!var.a.b}` references), `run/logic.go` (assignment of a whole value and of a field, loops, `IsNull`, `IsBlank`, add, count), formula resource typing (`compiler.formulaResources()`).

**Behaviour:** spec "Where the values can be used", "Refused at activation" (unknown class or field, the map field, a field of a nested anonymous array type, an Apex variable marked input or output: `CodeUnsupportedOption`).

- [ ] **Step 1:** Failing tests: compile, no database: each refusal, the nested array field included; run, with the database on one tenant: a formula, a condition, a text template and an assignment reading `{!acct.address.city}`, a loop over a collection, `IsNull` on a field.
- [ ] **Step 2:** `go test -p 2 ./internal/flow -run 'Apex' -count=1`, `go test -p 2 ./internal/flow/run -run 'Apex' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass with the existing flow tests unchanged; the checks. Commit `flow: Apex-defined variables`.

### Task 18: Compile the External Service action

**Files:** Create `internal/flow/{compile_extsvc.go,compile_extsvc_test.go}`; Modify `internal/metadeploy/external_services.go` (a validated registration adds its model to the deploy's snapshot, D105-15), `internal/flow/compile_calls.go` (`call` dispatches `externalService`; `formulaCallRef` per D105-06; automatic outputs get real types), `internal/formula/params.go:19` (`mergeName` accepts a digit-led segment after a dot), `internal/flow/graph.go` (`Graph.Callouts bool`, `Graph.Uses`, `(*Graph).Fingerprint() [32]byte`), `compile_records.go` and the other element compilers only to add to `Uses`.

**Behaviour:** spec "Actions"; D105-06, D105-08. Inputs by model name; unknown input refused; a required input without a value refused; `outputParameters` bind `responseCode` and status outputs; `storeOutputAutomatically` declares them through the subflow machinery (`declareCallOutputs`); `{!Call.200}` and `{!Call.2XX}` typed. An action in a before-save flow stays refused.

- [ ] **Step 1:** Failing tests, no database, with a snapshot holding a model: each refusal, typed outputs, digit output names, `Graph.Callouts` set only with such an action; `TestFingerprintFieldType` (changing a used field's type, or a flag the compiler reads, changes the fingerprint; the registration revision changes it; an unrelated object doesn't); `TestMergeNameDigitSegment` in `internal/formula` (`Call.200`, `Call.2XX` lexed as one merge name; the existing formula tests unchanged). Database, one tenant: `TestExternalServiceFlowBundle`, a bundle with a Named Credential, a registration and an active flow that calls one of its operations deploys in one go.
- [ ] **Step 2:** `go test -p 2 ./internal/flow -run 'ExternalService|Fingerprint|CallRef' -count=1`, `go test -p 2 ./internal/formula -run 'MergeName' -count=1`, `go test -p 2 ./internal/metadeploy -run 'ExternalServiceFlowBundle' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass with the existing compile and formula tests unchanged (`go test -p 2 ./internal/formula -count=1`); the checks. Commit `flow: compile External Service actions`.

### Task 19: Move the callout path check into a leaf package (move only) — safety-critical: risk-reviewer (review)

**Files:** Create `internal/calloutpath/{path.go,path_test.go}`; Modify `internal/callout/request.go` (`checkRest` `:101` and `isHex` `:140` move out; callers use `calloutpath.CheckRest` and `calloutpath.IsHex`), the `internal/callout` tests that call them.

**Behaviour:** D105-18. The package imports nothing from `salescompel/internal`. The function bodies move unchanged; only the names gain their export capital. No copy of the check remains in `internal/callout`.

- [ ] **Step 1:** Move; tests of the check move with it. `git diff --color-moved` shows the bodies moved.
- [ ] **Step 2:** `go test -p 2 ./internal/calloutpath ./internal/callout -count=1`; the checks; `risk-reviewer` (the path check guards against SSRF). Commit `callout: move the path check into a leaf package`.

### Task 20: Requests and responses

**Files:** Create `internal/extsvc/{request.go,response.go,request_test.go,response_test.go,request_wire_test.go}` (the last in package `extsvc_test`).

**Behaviour:** spec "Running an action" 5 and 6. `BuildRequest(m *Model, op *Operation, in map[string]any) (Request, error)`: path parameters percent-encoded per segment, refused with `ParamError{Name}` when `calloutpath.CheckRest` refuses the result (`%2F`, `%40`, `%25`, raw `@`, `.` and `..` segments); query style and explode; header parameters; the body as JSON with wire names, form or text; URL path `<server path><operation path>`; `Accept` from response media, `Content-Type` from request media, `serviceBinding` applied. `MapResponse(m, op, status int, header http.Header, body []byte) (outputs map[string]any, err error)`: declared code, then range, then `default`; JSON decoded with depth 64 into the declared type only, unknown properties ignored, a mismatch an error naming the property; text to String; `SchemaInferred` with status ≥ 300 and an undeclared status errors (D105-04).

- [ ] **Step 1:** Failing tests, no database: `TestPathParameterEncoding`, `TestServerURLPathOnly`, `TestHeaderParameterRefusals`, query styles, the three bodies, media types with a binding, `TestResponseDecodeLimits`, status matching order; in package `extsvc_test`, `TestRequestOnTheWire` sends a built request through a `callout.Client` to a TLS listener on 127.0.0.1 (allowlisted policy value) and checks the wire.
- [ ] **Step 2:** `go test -p 2 ./internal/extsvc -run 'Request|Response|PathParameter|ServerURL|HeaderParameter' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `extsvc: build requests and map responses`.

### Task 21: Callout runtime additions — safety-critical: risk-reviewer (review)

**Files:** Modify `internal/callout/{request.go,headers.go,limits.go,client.go,token.go}`, `internal/platform/callout_source.go`; Create `internal/callout/{inflight.go,inflight_test.go,verbatim_test.go}`.

**Behaviour:** spec "Request" (Verbatim), "Budget and limits"; D105-10, D105-12. `Call.Verbatim bool`: caller headers and body are sent as given, never merge-expanded and never refused for `{!$Credential…}`, whatever the two flags say; `headerNameAllowed` and `headerValueAllowed` (`headers.go:141-181`) and `calloutpath.CheckRest` still apply; the credential's own header formulas still run. `Limits.InFlight` (64): a process-wide semaphore taken after the per-tenant slot and before `budget.start` (`client.go:149`), waiting until the callout's deadline on the client's clock through a timer seam (`Client.After func(time.Duration) <-chan time.Time`, nil means `time.After`), then failing with kind `limit`; after the wait the HTTP timeout (`client.go:120`) is recomputed from what is left of the deadline. The slot is held until `Response.Release()`, which the caller calls after decoding; `Release` is idempotent and safe on nil; `Do` releases the first answer of the 401 or refresh repeat itself, and the token request (`token.go:167`) releases its answer once read. `(*Budget).Left(l Limits) time.Duration` returns the time left of `l.TotalTime` (zero when spent, never negative); `Do` gives `Source.Load` a context bounded by the callout's deadline. `calloutSource.Load` reads on a small separate records pool (as `Store.side`, `side_pool.go:16`), never on the request's.

- [ ] **Step 1:** Failing tests, no database except the source test: `TestVerbatimMergeFields` (Review Focus 9); `TestVerbatimStillChecksHeaders` (CRLF in a value and a `Host` header refused under `Verbatim`, no request sent); `TestInFlightLimit` (the 65th waits on the injected timer and fails when the deadline passes; a released slot lets it run, with an HTTP timeout equal to the deadline left; the slot stays taken until `Release`; a second `Release` and `Release` on nil do nothing); `TestInFlightReleasedInside` (with `InFlight` 1, an OAuth callout whose first answer is 401 fetches a token, repeats and completes, and after the caller's `Release` the in-flight count is 0); `TestBudgetLeft` (fresh, partly used, spent); `TestLoadUsesDeadline`; `TestCalloutSourceSidePool` (database: no request pool connection is used).
- [ ] **Step 2:** `go test -p 2 ./internal/callout -run 'Verbatim|InFlight|BudgetLeft|LoadUses' -count=1`, `go test -p 2 ./internal/platform -run 'CalloutSource' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass with the existing callout tests unchanged; the checks; `risk-reviewer` (limiter). Commit `callout: verbatim requests and a process-wide in-flight limit`.

### Task 22: The written flag — safety-critical: risk-reviewer

**Files:** Create `internal/records/{written.go,written_test.go}`; Modify the write path (`write.go`, `delete.go`), `flow_email.go` (`QueueEmail`), the outbox writes in `outcomes.go`, `master_save.go` (masters queue), `chunk_retry.go`, `transaction.go` (savepoint begin and rollback restore the flag), `save_context.go` (`resetChunk` keeps it).

**Behaviour:** spec "Running an action" 1. `saveContext.written bool`; `(*Automation).Written() bool`. Every `INSERT`, `UPDATE` or `DELETE` the records package issues outside the driver's bookkeeping sets it; a rollback to a savepoint taken before the write restores the value saved at the savepoint.

- [ ] **Step 1:** Failing tests, database, one tenant: `TestWrittenFlag` (a records insert, update, delete, `QueueEmail`, an outbox row, a queued master each set it; `resetChunk` keeps it; a savepoint rollback restores it; a read leaves it clear).
- [ ] **Step 2:** `go test -p 2 ./internal/records -run 'WrittenFlag' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass with `go test -p 2 ./internal/records -count=1`; the checks; `risk-reviewer`. Commit `records: mark a unit that has written`.

### Task 23: Segments and Automation.Callout — safety-critical: risk-reviewer

**Files:** Create `internal/records/{segments.go,segment_tx.go,callout.go,segments_test.go}`.

**Behaviour:** spec "Callout graphs and the segment driver", "Running an action" 2 to 4; D105-07. `records.NewSegments(pool, execution, reload func(ctx, pgx.Tx) error, opts)`; a segment is opened like `WithTenantTx` (tenant setting, shared `CatalogLock`, the unit) and a savepoint around the flow's work; the unit and its limit counters carry across segments; `Callout` refuses with `ErrCalloutUncommittedWork` when the flag is set, commits, runs `fn` with no transaction and no connection held, begins the next segment, calls `reload`, and returns `ErrCatalogChanged` when the caller's fingerprint check fails. `records.WithCallouts(ctx, *callout.Runtime)`; `(*Automation).Callout(ctx, call callout.Call) (*callout.Response, error)` returns `ErrCalloutNotAvailableHere` without segments, `ErrCalloutsOff` without a runtime. A fault rolls the segment's savepoint back, then the caller's bookkeeping commits.

- [ ] **Step 1:** Failing tests, database: `TestNoTransactionDuringCallout` (Review Focus 5: `pg_locks` advisory 739102, the records pool's `Stat().AcquiredConns()`, `idle in transaction` backends of the records role); counters carried; a write then a fault in one segment leaves no row and the bookkeeping commits; `Callout` outside segments and with the flag set; the handle swap seen by a `records.Tx` taken before the callout.
- [ ] **Step 2:** `go test -p 2 ./internal/records -run 'Segment|Callout|NoTransaction' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass with all `internal/records` tests; the checks; `risk-reviewer`. Commit `records: segments that end before a callout`.

### Task 24: Run the action

**Files:** Create `internal/flow/run/{extsvc.go,extsvc_test.go}`; Modify `run/action.go` (dispatch by `Action.Type`), `run/subflow.go` (subflows share the interview's `callout.Budget`), `run/run.go` (`runner.callouts *callout.Budget`).

**Behaviour:** spec "Running an action", "Budget and limits"; D105-04, D105-17. Inputs to `any`, `extsvc.BuildRequest`, `Automation.Callout` with `Call{Tenant, User: running user, Credential, Method, Path, Header, Body, Budget, Timeout: min(120 s, budget.Left(limits)), Verbatim: true}`; when `budget.Left` is below `MinTimeout` the action faults with the limit error (`callout.KindLimit`) before the call, sends nothing and leaves the lease and busy mark unchanged (a zero `Timeout` would otherwise become the 10 s default), `defer resp.Release()` right after the call on every path (success, error, fault, mapping error), `extsvc.MapResponse`, outputs to values. Faults per D105-04; no fault connector fails the interview. One interview's callouts run one after another.

- [ ] **Step 1:** Failing tests, database, a TLS listener: one call fills `responseCode` and `200`; each fault (an undeclared status, ≥ 300 for HTTP Callout, an unusable path parameter, a callout error, catalog changed); a fault connector taken; a subflow shares the budget (101st callout refused); the timeout shrinks to the budget left; `TestSpentBudgetFaultsBeforeCallout` (budget left 0 and 0.5 ms: limit fault, no request on the listener, lease unchanged); the in-flight count is 0 after a success, a fault and a mapping error; `TestCalloutAfterWriteFaults` for the save unit (a record-triggered flow on the immediate path) and a callout subflow called from a non-callout graph, both `CALLOUT_NOT_AVAILABLE_HERE`, no request sent; `TestCalloutErrorsHideValues`.
- [ ] **Step 2:** `go test -p 2 ./internal/flow/run -run 'ExternalService|Callout' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass with the existing run tests unchanged; the checks. Commit `flow: run External Service actions`.

### Task 25: Wiring — safety-critical: risk-reviewer

**Files:** Create `internal/platform/{callouts.go,callouts_test.go}`; Modify `platform/runtime.go` (the Store holds one `*callout.Runtime`; `withinTx` adds `records.WithCallouts`), `platform/scheduler_worker.go` (`OpenSchedulerWorker` takes the identity URL, opens the identity pool and applies the logins-differ check of `runtime.go:93`, D105-11; the worker's runtime), `cmd/salescompel/serve.go:252` (identity URL and `SetCredentialKeys` for the worker store; one `callout.NewClient` per process).

**Behaviour:** spec "Wiring"; D105-11. Without a runtime an action faults `CALLOUT_FAILED` ("callouts aren't available in this process").

- [ ] **Step 1:** Failing tests: a store built with `OpenSchedulerWorker` and keys loads and opens a credential's secret; equal logins refused; `TestSchedulerWorkerWithoutKeys` (a worker without keys faults `CALLOUT_FAILED`, opens no secret, and its logs hold no marker); no runtime faults with that message; `serve` builds one client.
- [ ] **Step 2:** `go test -p 2 ./internal/platform -run 'Callouts|SchedulerWorker' -count=1`, `go test -p 2 ./cmd/salescompel -run 'Serve' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks; `risk-reviewer` (logins, pools, keys). Commit `platform: give flows the callout runtime`.

### Task 26: REST invocation through the driver — safety-critical: risk-reviewer

**Files:** Create `internal/platform/{flow_callout_driver.go,flow_callout_driver_test.go}`; Modify `platform/http_flow_actions.go` (`serveFlowAction`: a callout graph's inputs leave `s.within` and run one after another through the driver; other flows unchanged).

**Behaviour:** spec "Entry points", REST; "Budget and limits". The driver refuses when `s.tx` is bound; each segment reloads access, catalog and sharing as `scoped` does and flushes `Outcomes`; one `callout.Budget` for the request.

- [ ] **Step 1:** Failing tests, database, a TLS listener: one REST-invoked flow calls once; three inputs share one budget; a bound transaction refused; `TestCatalogChangedDuringCallout`; `TestCalloutPrincipalAccess` (REST part); access lost during a callout refuses the next; `TestCalloutAfterWriteFaults` (REST: a write then a callout, `CALLOUT_UNCOMMITTED_WORK`); the existing flow action tests unchanged.
- [ ] **Step 2:** `go test -p 2 ./internal/platform -run 'FlowCallout|FlowAction|CatalogChanged|CalloutPrincipal|CalloutAfterWrite' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks; `risk-reviewer` (HTTP, transactions). Commit `platform: run REST flow callouts in segments`.

### Task 27: Screen steps through the driver — safety-critical: risk-reviewer

**Files:** Create `internal/flow/interviews/{busy.go,busy_test.go}`; Modify `interviews/store.go` (`Start`, `Prune`), `interviews/step.go` (`Next`) to take a segment opener, `platform/http_screen_flows.go` (the handler owns the driver).

**Behaviour:** spec "Entry points", screen; "End the segment", screen step; D105-17. Before the commit the row gets `busy_token` and `busy_until` (the callout's deadline plus 60 s); a second submit before expiry is refused "step in progress" (`interviews.ErrBusy`); the last segment clears the mark when it saves; a submit past the expiry or `Prune` clears it and the step runs again from its saved state.

- [ ] **Step 1:** Failing tests, database: `TestScreenStepBusy` (Review Focus 7), expiry cleared by a submit and by `Prune` (clock passed), a screen callout step, `TestCalloutAfterWriteFaults` (screen: `CALLOUT_UNCOMMITTED_WORK`), the existing interview tests unchanged.
- [ ] **Step 2:** `go test -p 2 ./internal/flow/interviews -run 'Busy|Callout' -count=1`, `go test -p 2 ./internal/platform -run 'ScreenFlow' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks; `risk-reviewer` (HTTP). Commit `interviews: screen steps with callouts`.

### Task 28: Queued and scheduled items through the driver

**Files:** Create `internal/flow/schedule/{callout_items.go,callout_items_test.go}`; Modify `schedule/paths.go` (`runPathChunk`: a callout graph's items run one per driver, outside `RetryChunk`; `deleteItem` and `failItem` check `lease_owner`), `schedule/scheduled.go` (`runSchedule`: for a callout graph the offset moves past each record in its interview's last segment), `schedule/process.go` (a process launching a callout graph faults).

**Behaviour:** spec "Entry points", queued and schedule-triggered; "No replay"; "End the segment", queued item; D105-17. Before each callout the item's lease is renewed to the callout's timeout plus 60 s.

- [ ] **Step 1:** Failing tests, database, a TLS listener, clock passed: an asynchronous path calls once; `TestLeaseLapsedDuringCallout`; `TestChunkErrorAfterCalloutNoRepeat`; a schedule-triggered run commits its progress per interview; a `process` item never takes the driver path, and a process that launches a callout graph faults `CALLOUT_NOT_AVAILABLE_HERE` (`TestCalloutAfterWriteFaults`, process case); a write then a callout in a queued item faults `CALLOUT_UNCOMMITTED_WORK`; `TestCalloutPrincipalAccess` (asynchronous part); the existing schedule tests unchanged.
- [ ] **Step 2:** `go test -p 2 ./internal/flow/schedule -run 'Callout|Lease|Scheduled' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the checks. Commit `schedule: queued and scheduled flow callouts`.

### Task 29: Setup endpoints — safety-critical: risk-reviewer

**Files:** Create `internal/platform/{http_external_services.go,http_external_services_view.go,external_services_write.go,http_external_services_test.go}`, `internal/extsvc/list.go`, `internal/metadeploy/external_services_zip.go`, `compat/clients/node/test/candidate-openapi-inventory-plan105.ts`; Modify `http_setup_routes.go`, `http_bulk_upload.go` (`requestBodyLimit`), `credentials_write.go` (`deleteCredential`), `api/candidate-openapi.yaml`, `compat/clients/node/test/candidate-openapi-inventory-setup.ts`.

**Behaviour:** spec "Setup", "Access", "Endpoints"; D105-16. Under `candidate/externalServices`: list, create; `{name}` get, update, delete; `{name}/document`, `{name}/source`; `validate`, `httpCallout/infer` (no side effects). ModifyAllData for every call. Request bodies capped at 12 MB before reading. A write builds the `ExternalServiceRegistration` file from the body (an update from the body and the stored row), converts and models it once with no transaction open and refuses early, then queues it as a deploy and waits for the metadata worker (`deployRuleChange`); a delete is a destructive deploy, so the deploy's flow guard refuses it while a flow uses it. The owner worker checks counts and update rules and bumps both revisions (D105-16). A Named Credential delete in Setup is refused while a registration names it, as in a deploy. Downloads: `{name}/source` answers `application/json` or `application/yaml` by the stored format, `{name}/document` `application/json`, both with `Content-Disposition: attachment; filename=<name>.<ext>` and `X-Content-Type-Options: nosniff`.

- [ ] **Step 1:** Failing tests, database, one tenant, with the rule worker running: CRUD; validate returns errors and warnings with pointers and no value; infer; 403 without ModifyAllData; `TestSetupBodyCap`; the delete refusal (flow) and the Named Credential delete refusal; `TestExternalServiceSetupRevisions` (a create, update and delete each raise `sc_catalog.revisions` and `sc_setup.revisions`, and a snapshot loaded after shows the change); `TestExternalServiceSetupWithoutWorker` (503, nothing stored, no revision raised); `TestSetupConvertsOutsideTransaction` (a seam in the conversion sees no connection of the runtime pool acquired); `TestExternalServiceDownloads`; contract and traffic validation of the new paths.
- [ ] **Step 2:** `go test -p 2 ./internal/platform -run 'ExternalService' -count=1`: FAIL. **Step 3:** Implement. **Step 4:** Pass; the inventory test; the checks; `risk-reviewer` (HTTP, body cap, Named Credential delete). Commit `platform: Setup endpoints for External Services`.

### Task 30: Setup page

**Files:** Create `web/src/setup/{ExternalServices.vue,ExternalServiceDetail.vue,ExternalServiceEditor.vue,HttpCalloutEditor.vue,external-services-api.ts}` and tests; Modify `web/src/app/routes.ts`, `web/src/setup/SetupHome.vue`, `locales/messages/*.json`.

**Behaviour:** spec "Setup": list (name, label, Named Credential, source version, active operation count, status); detail as a full-page modal (operations with active switches, inputs, outputs, types, notes, warnings, downloads); New External Service (fields, JSON or YAML text, a media type mapping step only when needed, errors with locations, operation picker); New and Edit HTTP Callout with the inferred type preview (D105-14); delete refused while in use.

- [ ] **Step 1:** Failing tests: modals close only from X, Escape or a footer action; the mapping step appears only when needed; errors show pointers; locale keys in every catalog; keyboard and labels.
- [ ] **Step 2:** `npm test`: FAIL. **Step 3:** Implement. **Step 4:** `npm test`, `npm run build`; the checks. Commit `web: Setup for External Services`.

### Task 31: Client and browser coverage

**Files:** Create `compat/clients/node/src/candidate-external-services-steps.ts` and its test, `compat/clients/node/src/candidate-acceptance-contract-plan105.ts` (imported by `candidate-acceptance-contract.ts`), `web/test/external-services.spec.ts`; Modify `compat/clients/node/src/candidate-acceptance-service.ts` (`SALESCOMPEL_CALLOUT_ALLOW` names the local listener's address).

- [ ] **Step 1:** JSforce deploys a Named Credential, a 2.0 registration and a flow, retrieves the registration (same `<schema>`), and a REST invocation of the flow calls a local listener once (closes Plan 104's open journey); the dry run codes. Playwright, `en_US` and `iw`: list, create from a pasted document, an HTTP Callout, delete refused while in use.
- [ ] **Step 2:** `npm run typecheck`, `npm run format:check`, the new tests with the contract test. Commit `compat: External Service deploy, callout and Setup coverage`.

### Task 32: Documentation and final review

**Files:** `docs/compat/plan-105-external-services.md` (final decisions, changes met while building, the list of tests), `docs/compatibility.md` (what now works, the gaps), `docs/compat/contracts/external-services.yaml` (statuses stay `not_run`; link the record), `docs/compat/plan-104-named-credentials-callouts.md` (G104-15 closed by this plan), `docs/paths/README.md`, `openspec/changes/plan-105-external-services/tasks.md`.

- [ ] **Step 1:** Update the docs.
- [ ] **Step 2:** Whole-branch review by area (conversion and YAML; tables, metadata, revisions and snapshot; flow values and compile; records segments, callout and entry points; web, clients and docs), each reviewer with "Security analysis and Review Focus"; the final diff gets a `risk-reviewer` pass with particular care for `go.mod`, the privilege matrix, the `metadata.Snapshot` change, the revision bumps and the callout limiter. Fix what must be fixed.
- [ ] **Step 3:** All checks, then `npm --prefix compat/clients/node run check`. Commit `docs(plan-105): record and compatibility pages`. The pull request says `Closes #201`. Actions runs the acceptance.

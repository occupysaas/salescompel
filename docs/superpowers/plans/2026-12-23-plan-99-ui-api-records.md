# Plan 99 — UI API object info and records: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [x]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:** A client reads object info, picklist values, layouts and records through `/services/data/v65.0/ui-api/`, and creates, updates and deletes records there, under the same access rules and through the same write path as REST.

**Architecture:**
- **`internal/uiapi`** (new) holds everything that needs no database: request parsing, field-path checks against the caller's describe, the SOQL syntax tree for a record read, the response shapes and their builders, the `dataType` table, layout-mode filtering. It imports `records`, `layout`, `metadata`, `soql`, `fieldtype` and `recordid`, never `platform` (none of them imports `platform`).
- **`internal/platform`** gets the HTTP side only: `http_uiapi.go` (routing, ETags, error mapping) and one small file per resource group, which open the transaction and call `internal/uiapi`. Reads run in `s.within` as the caller; writes call `s.Create`, `s.Update` and `s.Delete`.
- Nothing new is stored: no migration, no web change.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, the Node acceptance client (JSforce). No new dependency.

**Spec:** [`2026-12-23-plan-99-ui-api-records-design.md`](../specs/2026-12-23-plan-99-ui-api-records-design.md) (the design; this plan does not repeat its decisions) ·
**Record:** `docs/compat/plan-99-ui-api-records.md` (Task 1) ·
**Brief:** [plan-99-ui-api-records.md](../../paths/plan-99-ui-api-records.md) ·
**Issue:** [#195](https://github.com/occupysaas/salescompel/issues/195) · **Builds on:** Plan 29 (SOQL engine), Plan 30 (ETags, `http_conditional.go`), Plan 33 and 34 (permissions and sharing), Plan 36 and 42 (layouts, recent views), Plan 77 (duplicate rules), Plan 76 (assignment rules).

## Sources (no authorized org)

Nothing here is `observed`. `developer.salesforce.com` refuses automated reads (403); the pages below were read on 2026-12-23 in a headless browser and are described in our own words in the record.

| Ref | Source | What it settles |
|---|---|---|
| REF | [User Interface API reference](https://developer.salesforce.com/docs/platform/user-interface/references/user-interface), v69.0 | Every resource, parameter and response key used here, and the version each resource appeared in (all at or before v65.0). |
| ERR | [Status codes and error responses](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-errors.html) | The error body, 201 on create, 204 on delete, 304, 400, 403, 404. |
| INTRO | [Get started](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-get-started-intro.html) | ETags and `If-None-Match`; field-level security and sharing apply. |
| IDEM | [Idempotent record writes](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-features-records-idempotent.html) | The answer where `Idempotency-Key` isn't supported. |
| REL | [Release notes](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-get-started-release-notes.html) | No change after v65.0 to the resources served here. |
| OBJ | [Supported objects](https://developer.salesforce.com/docs/atlas.en-us.uiapi.meta/uiapi/ui_api_get_started_supported_objects.htm) | Salesforce's own list; SalesCompel's rule is the design's "Supported objects". |
| DEP | [Dependent picklists](https://developer.salesforce.com/docs/atlas.en-us.uiapi.meta/uiapi/ui_api_features_records_dependent_picklist.htm) | The shape of `controllerValues`, `validFor`, `dependentFields` (served empty: no controller is stored). |

## What the code has today

From reading the code on 2026-12-23 (`upstream/main` at `5bc7c600`):

- **Routing.** `NewHandlerWithOptions` (`internal/platform/http.go:94`) splits the path under `apiBase` into decoded `parts` (`:258-266`), loads the catalog into `p.Catalog` (`:283-288`) and dispatches by `parts[0]`. Before dispatch it puts two headers into the context: `Sforce-Duplicate-Rule-Header` (`:150-152`, `duplicates.WithOptions`) and `Sforce-Auto-Assign` (`:289`); with no header, `autoAssignHeader` (`http_auto_assign.go:17`) returns `AutoAssignActive`. `http.go` has 498 lines. Composite subrequests route through `parseSubrequestURL` (`composite_route.go:65`), not `http.go`.
- **Record reads.** `(*Store).ReadStamped` (`scoped.go:48`) runs `refuseRetrieve`, then `records.Tx.Stamps` (no stamps for an object without audit columns) and `Tx.Read`. `Tx.Read` (`internal/records/write.go:125`) checks flat names and joins them into query text; it knows no relationship path. `Tx.QueryAST` (`internal/records/service.go:68`) runs a syntax tree as the caller and records views for a `ForView` query (`service.go:150`). `s.recordTx(p)` binds `policy.ForAPI(p, "65.0")`. `runListViewQuery` (`http_listviews.go:314`) maps every engine error to one fixed body.
- **SOQL paths.** At most 5 relationship hops (`internal/soql/limits.go:9`). A hop goes to the reference's `ReferenceTo[0]`, except where `metadata.NameTraversable` holds (`WhoId`, `WhatId`, `Note.ParentId`, `EmailMessage.RelatedToId`, `EmailMessageRelation.RelationId`), which reach only the fields of `metadata.NameObject(f)` (`internal/soql/bind_resolve.go:63-82`).
- **Writes.** `(*Store).Create`, `Update`, `UpdateIf`, `Delete` (`scoped.go:11-75`) each run one transaction through `records` `create`, `update`, `deleteRecord`.
- **Describe.** `records.Describe(p, object)` (`internal/records/validation.go:36`) gives the caller's describe: hidden fields left out, `createable` and `updateable` masked by the caller's permissions. `records.RecordTypeInfos` (`record_type.go:50`) adds record types. `Snapshot.ObjectByPrefix` (`internal/metadata/model.go:183`) finds an object by id prefix. `metadata.Field` has `DependentPicklist` but no controlling field.
- **Layouts.** `layout.Resolve` (`internal/layout/resolve.go:28`) picks the profile's layout; `layout.ForCaller` (`describe.go:80`) keeps only fields the caller can read, with `EditableForNew`/`EditableForUpdate` from the caller-masked describe. `handleDescribeLayouts` (`http_layouts.go`) checks the record type id (`recordid.Normalize("012", …)`, `sc_setup.record_types`) and answers 404 for a malformed one.
- **ETags.** `http_conditional.go`: `notModified`, `serveNotModified`, `writeDescribe(w, r, v, changed)` (hash tag, `If-None-Match`, `Last-Modified` from `changed`).
- **Errors.** `writeError` writes REST's array of `{errorCode, message}`; `problem(status, code, message)` and `invalid(code, message)` build them. REST's field errors name the field.
- **OpenAPI registration.** Plan 80 registered its operations in `test/candidate-openapi-contract.test.ts` (import `:55-57`, spread `:82`, x-source chain `:232`) and its own `test/candidate-openapi-inventory-plan80.ts`; `test/candidate-openapi-inventory.ts` was not touched. `go test ./api` (`TestCandidateOpenAPIMatchesSource`) checks the served copy.

## Global Constraints

- Clean room (`CLEAN_ROOM.md`): public documentation only, in our own words. No icon, style or product prose; `themeInfo` is `null`. No claim is `observed`.
- **One access path.** Every record read runs as the caller through `s.recordTx(p).QueryAST` inside `s.within`, after `refuseRetrieve`. A query is built as a syntax tree from checked paths only; no caller text is ever joined into SOQL. Every engine error is mapped to a fixed body, as `runListViewQuery` does. Every write goes through `s.Create`, `s.Update` or `s.Delete`. Object info is built only from `records.Describe` of the caller.
- **Hidden looks like missing.** A hidden object, record, field or record type gives the status and body that an unknown one gives, on every resource and in every batch entry. Error bodies of reads, id checks and lookups never echo a name or id from the request, so tests compare the two bodies byte for byte; a refusal by the write path keeps REST's status and body, other than a 404 (D99-47), and those tests compare the UI API answer with REST's; for a field named in a write body REST's message tells a hidden field from an unknown one (D99-04, D99-05, G99-15).
- **Fixed limits** (constants, not variables; tests pass larger input, which is refused before any query): 200 record ids per `records/batch` and `record-ui` (`assumed`), 2,000 object names per `object-info/batch` (`documented`), 5 relationship hops per path (SOQL's), 1,000 entries across `fields` and `optionalFields` (`assumed`).
- No source file over 500 lines (`sh scripts/check-file-size.sh`). Sizes on 2026-12-23:
  - Must not grow: `internal/platform/http.go` (498; Task 2 moves code out first), `candidate-acceptance-run.ts` (493), `candidate-openapi-traffic.ts` (496), `test/candidate-openapi-inventory.ts` (498), `test/candidate-openapi.test.ts` (554, allowlisted).
  - May grow by at most 6 lines: `test/candidate-openapi-contract.test.ts` (491), for the plan-99 import, spread and x-source entry (Task 5).
  - Watch: `candidate-openapi-operations.ts` (472), `candidate-acceptance-contract.ts` (460). If a task would take a file past 480 lines, a move-only commit comes first.
- No test compares elapsed time to a limit (`AGENTS.md`, "Timing in tests").
- Tests stay fast (`AGENTS.md`, brief): pure tests in `internal/uiapi` with `t.Parallel()`; database tests share one tenant per resource group, as subtests.
- New endpoints go into `api/candidate-openapi.yaml` with `x-source: docs/compat/plan-99-ui-api-records.md`, in the task that serves them, with entries in `test/candidate-openapi-inventory-plan99.ts` and `src/candidate-openapi-ui-api.ts`.
- Database tests need `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` on a throwaway PostgreSQL 17. A test skipped for want of them did not pass.
- **Checks before every commit** ("the checks" below):
  - Go: `gofmt -l .` prints nothing, `go vet ./...`, the task's tests with `-count=1`, `sh scripts/check-file-size.sh`; where the YAML changed, `go test -count=1 ./api` and `node --import tsx --test test/candidate-openapi*.test.ts` in `compat/clients/node`.
  - `compat/clients/node/` when touched: `npm run typecheck`, `npm run format:check`, the task's tests.
  - After each commit `scripts/check-dco.sh upstream/main HEAD`.
  - Before the push `npm --prefix compat/clients/node run check`. Full acceptance runs in Actions.
- "Run them" in a task means `go test -p 2 -count=1 <the task's packages> -run '<the task's tests>'`; a database package runs with the three URLs set.
- Tasks 2 to 11 touch HTTP files of `internal/platform` or access checks: each gets an independent review of its final diff before the commit.
- Every commit is made with `git commit -s`.

## Security analysis and Review Focus

A reviewer tries each attack and names the test that stops it.

1. **Reading a hidden field through a path.** `fields=Contact.Account.Owner.Email` with a hidden hop at the start, middle or end; a name-traversable hop (`Task.What.Name`) to a field outside its name object; six hops: `TestFieldPathChecks` (Task 3), `TestUIRecordHiddenPaths` (Task 5).
2. **Telling hidden from missing.** Hidden and unknown object, id prefix, record, field, picklist field and record type answer alike, also inside batches and on writes, except a field named in a write body (D99-04, D99-05, G99-15): `TestUIHiddenLooksMissing`, `TestUIHiddenLooksMissingBatch`, `TestUIHiddenLooksMissingRecordUI`, `TestUIHiddenLooksMissingWrites` (Tasks 5 to 11).
3. **Injecting SOQL.** A field or object name with quotes, spaces, `)` or keywords never reaches query text: paths are checked against the describe before the tree is built, and the id is a literal. `TestRecordQueryTree` (Task 4) and `FuzzParseFieldList` (Task 3).
4. **Another tenant's ids.** A well-formed id of another tenant answers 404 on every resource that takes one, and another tenant's record type id as an unknown one: `TestUITenantIsolation` (Tasks 5, 8, 9, 10, 11).
5. **Object info that leaks.** A hidden field is absent from `fields`, `nameFields` and `referenceToInfos[].nameFields`; a hidden lookup target is absent from record-ui's `objectInfos`: `TestObjectInfoHidesFields` (Task 7), `TestRecordUIHiddenTarget` (Task 11).
6. **Writes outside the write path.** Create, update and delete leave a history row and apply sharing and read-only refusals as REST does: `TestUIWritesUseWritePath` (Task 10).
7. **Headers that change a write unseen.** A UI API write ignores `Sforce-Auto-Assign` and `Sforce-Duplicate-Rule-Header`; only `useDefaultRule` and `allowSaveOnDuplicate` count, both default false: `TestUIWriteOptions` (Task 10).
8. **A false sense of safety.** `Idempotency-Key`, `If-Match`, `If-Modified-Since`, `If-Unmodified-Since` on a write, `childRelationships`, `pageSize` and `layoutTypes=Compact` answer 400 and write nothing: `TestUIRefusedOptions` (Task 5), `TestUIRefusedWriteOptions` (Task 10).
9. **A write lost to the read-back.** With `handleOwnerChange=false` the 404 after an owner change keeps the record: `TestUIOwnerChange` (Task 10).
10. **Resource use.** The fixed limits above, checked before any query: `TestLimits` (Task 3).
11. **Engine text in an answer.** A path that passes `CheckPaths` but fails the binder answers the fixed body: `TestUIEngineErrorsMapped` (Task 5, with a seam that feeds a failing tree).

---

### Task 1: Record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-99-ui-api-records.md`, `openspec/changes/plan-99-ui-api-records/{proposal.md,tasks.md,specs/ui-api/spec.md}`

- [x] **Step 1:** Write the record in the shape of the Plan 80 record: sources (the table above, with read dates), what each resource takes and returns, then D99-01… for every decision of the design and of "Global Constraints" (limits, supported objects, error bodies without echoes, header handling of writes) with its mark (`documented` only for what the page itself says; the rest `assumed`), and G99-01… for every gap (Compact and the other layout types, `Clone`, form factors, batch writes, `Idempotency-Key`, record defaults, child relationships for Plan 100, `displayValue` formatting, per-record-type picklist values, dependent picklists, conditional writes, `triggerUserEmail`/`triggerOtherEmail`, `layoutUserStates`, `ui-api` in Composite).
- [x] **Step 2:** Check the release notes [REL] for changes after v65.0 to the served resources; note the result in the record.
- [x] **Step 3:** The OpenSpec change: proposal (why, what changes, impact), requirements with scenarios for each resource and for "hidden looks like missing", and `tasks.md` mirroring Tasks 2 to 14.
- [x] **Step 4:** Check that every `D99-` and `G99-` number used in the plan, the change and the record exists in the record. Commit `docs(plan-99): record, decisions and OpenSpec change`.

### Task 2: Make room in the router (move only)

**Files:**
- Create: `internal/platform/http_sobjects.go`
- Modify: `internal/platform/http.go`

- [x] **Step 1:** Move the `sobjects` branch of the handler (`http.go:391-484`, from `if parts[0] != "sobjects"` to the `serveRecord` call) into `func serveSObjects(s *Store, ctx context.Context, p Principal, catalog metadata.Snapshot, w http.ResponseWriter, r *http.Request, parts []string)` unchanged, and call it from `http.go`. No behaviour change.
- [x] **Step 2:** Check the move with `git diff --color-moved=zebra`. The checks, with the whole package: `go test -p 1 -count=1 -timeout 60m ./internal/platform` in the background (about 27 minutes). Commit `platform: move the sobjects routes to their own file`.

### Task 3: Parameters, ids and field paths

**Files:**
- Create: `internal/uiapi/{doc.go,params.go,ids.go,paths.go}` and `params_test.go`, `ids_test.go`, `paths_test.go`

**Interfaces — Produces:**

```go
const MaxRecordIDs, MaxObjectNames, MaxFieldEntries, MaxHops = 200, 2000, 1000, 5
type Describer func(object string) (records.Object, bool) // the caller's describe; false = hidden or unknown
type Path struct{ Object string; Hops []string }          // the first segment of a requested name is always the object: "Contact.Account.Name" → Object Contact, Hops [Account Name]
type RecordParams struct{ Fields, Optional []string; LayoutTypes, Modes []string; UpdateMRU bool }
func ParseRecordParams(q url.Values) (RecordParams, error) // refuses childRelationships, pageSize, Compact, unknown modes, > MaxFieldEntries
func ParseIDs(raw string, max int) ([]string, error)       // 15/18 characters; malformed → 400 ILLEGAL_QUERY_PARAMETER_VALUE with a fixed message
func CheckPaths(objects []string, req, optional []string, d Describer) (paths map[string][]Path, failed map[string]error, err error)
// per object: an unknown or hidden name in req fails that object (400 INVALID_FIELD, fixed message); in optional it is dropped.
// err: malformed input, or a req name whose object isn't in objects (400 for the whole request).
```

- [x] **Step 1: Failing tests.** `TestParseRecordParams`: none of `fields`, `optionalFields`, `layoutTypes` → `INVALID_INPUT`; `Compact` → `ILLEGAL_QUERY_PARAMETER_VALUE`; `modes` without `layoutTypes` ignored; an unknown mode, `childRelationships`, `pageSize` refused. `TestParseIDs`: 15 and 18 characters, wrong length, bad character, bad checksum suffix, order kept. `TestFieldPathChecks` (Describer over a test catalog): `Contact.Name`, `Contact.Account.Name`, `Contact.Account.Owner.Email`; a hidden or unknown field at the first, middle and last hop; `Task.What.Name` allowed and `Task.What.Industry` refused (name-traversable hop: only `metadata.NameObject(f)` fields, as `bind_resolve.go:63-82`); six hops refused; a name whose first segment isn't one of `objects` gives `err` in `fields` and is dropped in `optionalFields`; in a two-object batch, `Contact.LastName` applies only to Contacts, and a hidden `Contact` field fails only `Contact` in `failed`; equal bodies for hidden and unknown. `FuzzParseFieldList`. `TestLimits`: `MaxRecordIDs+1` ids, `MaxObjectNames+1` names, `MaxFieldEntries+1` entries refused.
- [x] **Step 2:** Run them (`go test -count=1 ./internal/uiapi/...`). Expected: FAIL, package missing.
- [x] **Step 3:** Implement. `CheckPaths` walks the describe hop by hop: a hop uses the field's `RelationshipName`; the next object is `metadata.NameObject(f)` where `metadata.NameTraversable(object, field)` holds, else `ReferenceTo[0]` through the `Describer`.
- [x] **Step 4:** `go test -race -count=1 ./internal/uiapi/...`. Expected: PASS. The checks; review. Commit `uiapi: parameters, ids and field paths`.

### Task 4: Query tree, record shape, data types, layout fields

**Files:**
- Create: `internal/uiapi/{query.go,record.go,datatype.go,layoutpaths.go}` and a `_test.go` beside each

**Interfaces — Produces:**

```go
func RecordQuery(object string, ids []string, paths []Path, d records.Object, forView bool) *soql.Query // syntax tree only
type RecordTypeRef struct{ ID string; Info map[string]any }                                      // nil for an object without record types
type Record map[string]any                                                                       // the reference's Record keys
type Entry struct{ StatusCode int; Result any }                                                  // one batch entry
func BuildRecord(object string, row map[string]any, paths []Path, d Describer, rt *RecordTypeRef) Record
func DataType(describeType string) string
func LayoutPaths(l layout.DescribeLayout, object string, modes []string) []string // View: detail sections; Edit, Create: edit sections
```

- [x] **Step 1: Failing tests.** `TestRecordQueryTree`: the tree for a path set, bound with `soql.Bind` against a test catalog, selects exactly those columns and `Id`, plus `RecordTypeId` where the object has it and `SystemModstamp`, `LastModifiedById`, `LastModifiedDate` where it has them (one test object without audit columns); the ids are literals; a name with a quote never appears in the canonical text. `TestBuildRecord`: the key set of the reference's Record; a nested Record under the relationship name; `displayValue` for picklist and multi-select (labels joined with `;`), `null` otherwise; `childRelationships` `{}`; `recordTypeId` and `recordTypeInfo` for an object with record types and `null` for one without; `weakEtag` from `SystemModstamp` in milliseconds and absent stamps handled; `eTag` stable for equal input. `TestDataType`: every exported `fieldtype` kind's `DescribeType()` and every `Field.Type` in the seeded catalog (`metadata` seed) has a name; the table equals the one the record lists. `TestLayoutPaths`: View, Edit, both together (no duplicates), a layout without edit sections.
- [x] **Step 2:** Run them. Expected: FAIL.
- [x] **Step 3:** Implement. `RecordQuery` builds `soql.Query{Select, From, Where: Id IN (…), ForView}`; a field missing from the describe is never selected.
- [x] **Step 4:** `go test -race -count=1 ./internal/uiapi/...`. Expected: PASS. The checks; review. Commit `uiapi: query tree, record shape and data types`.

### Task 5: Read one record

**Files:**
- Create: `internal/platform/http_uiapi.go`, `http_uiapi_records.go`, `http_uiapi_records_test.go`; `compat/clients/node/test/candidate-openapi-inventory-plan99.ts`, `compat/clients/node/src/candidate-openapi-ui-api.ts`
- Modify: `internal/platform/http.go` (one `ui-api` branch; still under 500 after Task 2), `api/candidate-openapi.yaml`, `compat/clients/node/src/candidate-openapi-operations.ts` and its x-source check (`candidate-openapi-shell.ts`), `test/candidate-openapi-contract.test.ts` (import, spread and `?? plan99Sources[path]`, at most 6 lines)

**Interfaces — Produces:** `serveUIAPI(s, ctx, p, w, r, parts)`; `func (s *Store) uiRecordsTx(ctx context.Context, p Principal, ids []string, params uiapi.RecordParams) ([]uiapi.Entry, error)`, called on the transaction-bound store inside an `s.within` (Tasks 6, 10, 11); `func writeUITagged(w, r, v any, modified *time.Time)`: hash tag, 304 on `If-None-Match`, `Last-Modified` only when `modified` is set.

- [x] **Step 1: Failing tests** (one tenant, subtests): `GET records/{id}` with `fields`, with `optionalFields`, with `layoutTypes=Full&modes=View,Edit`; the shape against the reference's keys; `ETag` header, `Last-Modified` from `LastModifiedDate`, 304 on `If-None-Match`; `updateMru=true` adds a recent view (read with `recent`), without it none. `TestUIHiddenLooksMissing` (records): an unknown prefix, a hidden object's prefix, a hidden record and an unknown id give one identical 404 body; a hidden and an unknown field in `fields` give one identical 400 body. `TestUIRecordHiddenPaths`: an `optionalFields` path through a hidden hop is absent; the same path in `fields` is 400. `TestUIRefusedOptions` (reads): `childRelationships`, `pageSize`, `layoutTypes=Compact` → 400. `TestUIEngineErrorsMapped`. `TestUITenantIsolation`: another tenant's id → 404. Malformed id → 400; a flow view's record → 404 as REST. A Composite subrequest to `ui-api/records/{id}` still answers 404.
- [x] **Step 2:** Run them. Expected: FAIL, 404 for `ui-api`.
- [x] **Step 3:** Implement. `serveUIAPI` routes by `parts[1]` and refuses every other `ui-api` path with REST's 404. The object comes from `p.Catalog.ObjectByPrefix(id[:3])`; no object, or one the caller can't read, answers the not-found body. One `s.within`: `refuseRetrieve`, `uiapi.CheckPaths` with `records.Describe` as `Describer`, the layout fields from `layout.Resolve`, `layout.ForCaller` and `uiapi.LayoutPaths` (check `Layouts` isn't empty), `uiapi.RecordQuery`, `s.recordTx(p).QueryAST` (so `ForView` records the view), `uiapi.BuildRecord`. Every engine error becomes the fixed `INVALID_FIELD` or 500 body.
- [x] **Step 4:** The resource in `api/candidate-openapi.yaml` (Record, the error array) with `x-source`, the inventory and operations entries. Tests pass, also `go test ./api` and the Node OpenAPI tests. The checks; review. Commit `platform: read a record through the UI API`.

### Task 6: Read records in a batch

**Files:**
- Modify: `internal/platform/http_uiapi.go`, `http_uiapi_records.go`, `http_uiapi_records_test.go`, `api/candidate-openapi.yaml`, the plan-99 inventory and operations files

- [x] **Step 1: Failing tests:** `GET records/batch/{ids}` with records of two objects: order kept, one entry per id, `hasErrors`; `fields=Account.Name,Contact.LastName` applies each to its object; a hidden `Contact.Field` entry in `fields` → that object's entries fail alike for hidden and unknown; a hidden record's entry equals an unknown id's; `MaxRecordIDs+1` ids → 400 before any query; one malformed id → 400.
- [x] **Step 2:** Run them. Expected: FAIL.
- [x] **Step 3:** Implement on `uiRecordsTx`: one query per object.
- [x] **Step 4:** OpenAPI entry. Tests pass. The checks; review. Commit `platform: read records in a batch through the UI API`.

### Task 7: Object info

**Files:**
- Create: `internal/uiapi/objectinfo.go`, `objectinfo_test.go`; `internal/platform/http_uiapi_objects.go`, `http_uiapi_objects_test.go`
- Modify: `internal/platform/http_uiapi.go`, `api/candidate-openapi.yaml`, the plan-99 inventory and operations files

**Interfaces — Produces:** `func ObjectInfo(d records.Object, rts []metadata.RecordTypeInfo, describe Describer) map[string]any`; `func Directory(objects []records.Object) map[string]any`; `func (s *Store) objectInfoTx(ctx, p, object string) (map[string]any, error)` on the transaction-bound store (Task 11).

- [x] **Step 1: Failing tests.** Pure: every key of the reference's ObjectInfo and Field; `dependentFields` `{}`; `recordTypeInfos` keyed by id with the master `012000000000000AAA`; `createable`/`updateable` follow the caller's describe; `TestObjectInfoHidesFields`: a hidden field is absent from `fields`, `nameFields` and `referenceToInfos[].nameFields` (the target's describe). Database, one tenant: `GET object-info` lists only readable objects; `GET object-info/{object}`; a flow view has object info; `TestUIHiddenLooksMissing` (objects): `object-info/{hidden}` and `{unknown}` equal, and their batch entries equal; `GET object-info/batch/{a,b}` in order; `MaxObjectNames+1` → 400; ETag and 304.
- [x] **Step 2:** Run them. Expected: FAIL.
- [x] **Step 3:** Implement from `records.Describe` and `records.RecordTypeInfos` inside `s.within`; `writeUITagged` without `Last-Modified` (the answer depends on the caller, so the body hash is the tag).
- [x] **Step 4:** OpenAPI entries for the three resources. Tests pass. The checks; review. Commit `platform: object info through the UI API`.

### Task 8: Picklist values by record type

**Files:**
- Create: `internal/uiapi/picklist.go`, `picklist_test.go`; `internal/platform/http_uiapi_picklists.go`, `http_uiapi_picklists_test.go`
- Modify: `internal/platform/http_uiapi.go`, `http_layouts.go` (the record type check moves into a helper both call, REST's answers unchanged), `api/candidate-openapi.yaml`, the plan-99 inventory and operations files

**Interfaces — Produces:** `func PicklistValues(object, recordTypeID string, f metadata.Field) map[string]any`; `func (s *Store) recordTypeOf(ctx, p, object, raw string) (id string, err error)`: a malformed id is a distinct error (REST maps it to 404 as today, the UI API to 400); an unknown or another tenant's id is not found.

- [x] **Step 1: Failing tests.** Pure: only active values, in order; `defaultValue`; `controllerValues` `{}` and `validFor` `[]`, also for a field marked `DependentPicklist`. Database: the master id and an existing record type answer 200, also one the caller isn't assigned; an unknown and another tenant's id → 404; a malformed id → 400; `TestUIHiddenLooksMissing` (picklists): a hidden picklist field is absent from the map, and its single-field resource equals an unknown field's; a hidden object equals an unknown one; ETag and 304. REST's `describe/layouts/{malformed}` still answers 404.
- [x] **Step 2:** Run them, with `-run 'TestUIPicklist|TestDescribeLayouts'`. Expected: FAIL.
- [x] **Step 3:** Implement.
- [x] **Step 4:** OpenAPI entries. Tests pass. The checks; review. Commit `platform: picklist values through the UI API`.

### Task 9: Layouts

**Files:**
- Create: `internal/uiapi/layout.go`, `layout_test.go`; `internal/platform/http_uiapi_layout.go`, `http_uiapi_layout_test.go`
- Modify: `internal/platform/http_uiapi.go`, `api/candidate-openapi.yaml`, the plan-99 inventory and operations files

**Interfaces — Produces:** `func RecordLayout(l layout.DescribeLayout, mode, recordTypeID string, d, catalog records.Object) map[string]any`; `func (s *Store) layoutTx(ctx, p, d uiapi.Describer, object, recordTypeID, mode string) (map[string]any, error)` (an empty `recordTypeID` is the caller's default) on the transaction-bound store (Task 11).

- [x] **Step 1: Failing tests.** Pure: `View` from detail sections, `Edit` and `Create` from edit sections, or from the detail sections where the caller sees no edit section (D99-38); `Edit` keeps read-only items with `editableForUpdate: false`; `Create` leaves out only fields that no one can create (`Calculated`, auto-number, system fields), and keeps a field read-only for this caller with `editableForNew: false`; `layoutComponents` `{apiName, componentType: "Field", label}`; `saveOptions` `[]`; section and item keys of the reference. Database: `GET layout/{object}` default mode `View` and the caller's default record type; each mode; `recordTypeId` unknown, another object's, another tenant's → 404, malformed → 400; `layoutType=Compact`, an unknown mode or `formFactor` other than `Large` → 400; a hidden object equals an unknown one; a hidden field is absent from every mode; ETag and 304.
- [x] **Step 2:** Run them. Expected: FAIL.
- [x] **Step 3:** Implement on `layout.Resolve`, `layout.ForCaller` and `recordTypeOf`.
- [x] **Step 4:** OpenAPI entry. Tests pass. The checks; review. Commit `platform: layouts through the UI API`.

### Task 10: Create, update and delete

**Files:**
- Create: `internal/uiapi/write.go`, `write_test.go`; `internal/platform/http_uiapi_write.go`, `http_uiapi_write_test.go`
- Modify: `internal/platform/http_uiapi.go`, `api/candidate-openapi.yaml`, the plan-99 inventory and operations files

**Interfaces — Produces:** `func ParseWrite(r *http.Request, create bool) (WriteRequest, error)` (body, `includeFieldsInBody`, `handleOwnerChange`, `allowSaveOnDuplicate`, `useDefaultRule`; refuses the headers of Security item 8).

- [x] **Step 1: Failing tests.** Pure: body shapes; `apiName` required on create and refused on update; the refused headers. Database, one tenant: `POST records` → 201 and the Record with the `View` layout fields (and the body's fields with `includeFieldsInBody=true`); `PATCH` → 200; `DELETE` → 204. `TestUIWritesUseWritePath`: a history row after each write, a read-only field refused as REST refuses it, an object without create permission refused. `TestUIHiddenLooksMissing` (writes): `POST` with a hidden and an unknown `apiName`, `PATCH` and `DELETE` of a hidden and an unknown record, give equal bodies; a malformed id → 400. `TestUIWriteOptions`: a Lead created without `useDefaultRule` keeps the caller as owner, also with `Sforce-Auto-Assign: true`; with `useDefaultRule=true` the active rule assigns it; a duplicate under an alert rule without `allowSaveOnDuplicate` → `DUPLICATES_DETECTED`, also with `Sforce-Duplicate-Rule-Header: allowSave=true`; with it, saved. `TestUIOwnerChange`: owner changed to someone whose records the caller can't see: `handleOwnerChange=true` → 204, `false` → 404, and the record exists afterwards with the new owner. `TestUIRefusedOptions` (writes): `Idempotency-Key`, `If-Match`, `If-Modified-Since`, `If-Unmodified-Since` → 400 and nothing written. `TestUITenantIsolation` (writes).
- [x] **Step 2:** Run them. Expected: FAIL.
- [x] **Step 3:** Implement. Before the write, the context's options are replaced, not merged: `records.WithAutoAssign` with `AutoAssignActive` for `useDefaultRule=true`, else `AutoAssignNone`; `duplicates.WithOptions` from `allowSaveOnDuplicate` alone. The write runs through `s.Create`, `s.Update` or `s.Delete` and commits; the answer is read afterwards with `uiRecordsTx` in a new `s.within`. `triggerUserEmail` and `triggerOtherEmail` are accepted and ignored.
- [x] **Step 4:** OpenAPI entries. Tests pass. The checks; review. Commit `platform: write records through the UI API`.

### Task 11: record-ui

**Files:**
- Create: `internal/platform/http_uiapi_recordui.go`, `http_uiapi_recordui_test.go`
- Modify: `internal/platform/http_uiapi.go`, `api/candidate-openapi.yaml`, the plan-99 inventory and operations files

- [x] **Step 1: Failing tests** (one tenant): `GET record-ui/{ids}` with two records of two objects: `records` with the layout fields and `optionalFields`; `objectInfos` with both objects and the targets of their visible lookups; `layouts[object][recordTypeId]["Full"][mode]`; `layoutUserStates` `{}`; `eTag`. `TestRecordUIHiddenTarget`: a lookup whose target object is hidden, and a hidden lookup field, add no object info. One hidden id among visible ones → 404 for the whole request, equal to an unknown id's; `TestUITenantIsolation` (record-ui); `MaxRecordIDs+1` → 400; malformed → 400; ETag and 304.
- [x] **Step 2:** Run them. Expected: FAIL.
- [x] **Step 3:** Implement from Tasks 5, 7 and 9 in one `s.within`, calling `uiRecordsTx`, `objectInfoTx` and `layoutTx` on the transaction-bound store.
- [x] **Step 4:** OpenAPI entry. Tests pass. The checks; review. Commit `platform: record-ui through the UI API`.

### Task 12: Traffic validation

**Files:**
- Modify: the plan-99 inventory and operations files, `compat/clients/node/src/candidate-openapi-ui-api.ts` (response checks), their tests

- [x] **Step 1:** Each served operation has a traffic case that validates a real answer of the candidate against its schema, as the Plan 80 operations do; the 304 and error answers are declared.
- [x] **Step 2:** `npm run typecheck`, `npm run format:check`, `node --import tsx --test test/candidate-openapi*.test.ts`. Commit `compat: UI API traffic checks`.

### Task 13: Client coverage

**Files:**
- Create: `compat/clients/node/src/candidate-ui-api-steps.ts`, `compat/clients/node/test/candidate-ui-api-steps.test.ts`
- Modify: the gate that runs the JSforce record journey (find it at task start; Plan 80 called its steps from `candidate-email.ts`), `candidate-acceptance-contract.ts` and its test

- [x] **Step 1:** Steps with an unmodified JSforce connection (`conn.request`), names unique to the run: `ui-api/object-info` (Account object info, its picklist values for the master record type); `ui-api/write` (create an Account, read it with `layoutTypes=Full`, update it, read it with `record-ui`, delete it, read → 404). Each step checks only what the reference shows. Cleanup deletes what a failed step left.
- [x] **Step 2:** `npm run typecheck`, `npm run format:check`, the new test with the contract test. Commit `compat: UI API journey with JSforce`.

### Task 14: Documentation and final review

**Files:**
- `docs/compat/plan-99-ui-api-records.md`: final decisions, changes met while building, the test list
- `docs/compatibility.md` (the UI API and its gaps), `docs/compat/README.md`, `docs/packages.md` (`internal/uiapi`), `docs/paths/README.md`, `openspec/changes/plan-99-ui-api-records/tasks.md`, `CHANGELOG.md`

- [x] **Step 1:** Update the docs.
- [ ] **Step 2:** Whole-branch review by area (`internal/uiapi`; platform reads and writes; clients and docs), each reviewer with "Security analysis and Review Focus". Fix what must be fixed.
- [ ] **Step 3:** All checks, then `npm --prefix compat/clients/node run check`. Commit `docs(plan-99): record and compatibility pages`. The pull request says `Closes #195`; Actions runs the acceptance.

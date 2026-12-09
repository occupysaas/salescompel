# Plan 32 — Bulk API 2.0 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Bulk API 2.0 ingest and query jobs, with generic upsert by external ID, crash-safe workers inside `serve` and as `salescompel bulk worker`, and CSV files stored in Postgres, reachable through unmodified `sf`, JSforce and simple-salesforce.

**Architecture:** New package `internal/bulk` owns jobs, the state machine, the outbox events, CSV handling, the worker loop and housekeeping. `internal/bulk/bulkstore` holds the `Files` interface and its Postgres implementation. `internal/bulk` never imports `internal/platform`. Record writes and SOQL reads reach it through a `Records` interface that `internal/platform` implements over `records.Tx`, so bulk rows use the same write path as REST. HTTP handlers in `internal/platform/http_bulk_*.go` call `bulk.Service`.

**Tech Stack:** Go 1.25, PostgreSQL 17 with RLS, pgx v5, `encoding/csv`; Node TypeScript acceptance harness; Python probe.

**Spec:** `docs/superpowers/specs/2026-12-09-plan-32-bulk-api-design.md`

## Global Constraints

- CLEAN_ROOM.md: behavior comes from Salesforce documentation and trial-org wire observation only. Never read Salesforce CLI, plugin, JSforce or simple-salesforce source.
- No org identifiers in committed files. No record values in logs, errors or evidence.
- Observed Salesforce behavior wins over the spec. Record the difference as a D32-NN decision without asking, unless following it widens scope. Task 1 doesn't change trial-org settings or permissions.
- Paths: `/services/data/v65.0/jobs/ingest…` and `/jobs/query…` (`apiBase` in `internal/platform/http.go`).
- Job IDs: 18 characters with the `750` prefix, from `recordid.New("750")`.
- States: `Open`, `UploadComplete`, `InProgress`, `JobComplete`, `Failed`, `Aborted`.
- Delimiters: `BACKQUOTE`, `CARET`, `COMMA`, `PIPE`, `SEMICOLON`, `TAB`. Line endings: `LF`, `CRLF`. `contentType`: `CSV` only.
- Upload limit: 100 MB per upload request.
- Lock-conflict retries: 10 per chunk. Reclaim limit: 10 per job.
- Retention: delete finished jobs 7 days after they finish. Abort `Open` jobs untouched for 24 hours.
- Worker defaults: `serve --bulk-workers=2` (`0` disables), `salescompel bulk worker [--workers N]`.
- Files and rows live in schema `sc_bulk`, keyed by `tenant_id` first, with forced RLS like `sc_bin`. Migration `00NN_bulk_api.sql` takes its number at merge time.
- One write path: every bulk row goes through `records.Tx` `Create`, `Update`, `Delete`, `UpsertBy` and `EmptyRecycleBin`. There is no SQL into record tables from `internal/bulk`.
- Every bulk HTTP request counts in `sc_setup.api_usage` and carries `Sforce-Limit-Info`.
- No source file over 500 lines. `internal/platform/http.go` is at 495 lines: its only edit is a one-line dispatch to `serveJobs`.
- Every commit uses `git commit -s`, includes `Refs #22` and ends with the trailer `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- No wall-clock assertions in tests. Waits use deadlines of seconds.
- Acceptance, Playwright and the full Go suite run only in CI. Locally, run only:
  - the focused tests each task names;
  - `go vet ./...` and `gofmt -l .`;
  - the Node type check, when touched;
  - `sh scripts/check-file-size.sh` and `sh scripts/check-dco.sh`.
- Local database: container `sc-p32-pg` on port 55432 (memory "Local test database"). Export `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` in the same command as `go test`.

## Review Focus

- **Quoted cells holding the delimiter, a newline, `""` or multibyte UTF-8, and a leading UTF-8 BOM:** insert, then export, returns the same values byte for byte. Test in Task 5 (round trip through the reader and writer) and Task 10 (journey).
- **The same external ID twice in one upsert file:** the result matches Task 1's observation. Expected: the first row succeeds and the second fails with the observed code, and no duplicate record is created. Test in Task 6.
- **A header-only or zero-byte upload, then close:** the job ends as Task 1 observed (`JobComplete` with 0 processed, or `Failed` with the observed message) and never stays `UploadComplete`. Test in Task 6.
- **User B reads, aborts, deletes or downloads results of user A's job without View All Data:** B gets `NOT_FOUND`, exactly as for an unknown ID, and the job is unchanged. Test in Task 3.
- **A client polls `GET` while a job runs:** `numberRecordsProcessed` never decreases and never counts a row whose outcome isn't committed, including across a worker crash and reclaim. Test in Task 6.

---

### Task 1: Observation and records

**Files:**
- Create: `docs/compat/plan-32-bulk-api.md`
- Create: `openspec/changes/plan-32-bulk-api/{proposal.md,tasks.md,specs/bulk/spec.md}`
- Create: the redacted bodies in `internal/platform/testdata/bulk/` (names below)

**Interfaces:**
- Produces testdata that Tasks 2–9 assert against:
  - `ingest-create.json`, `ingest-info-open.json`, `ingest-info-complete.json`, `ingest-list.json`;
  - `query-create.json`, `query-info-complete.json`;
  - `errors.json`: one entry per observed error, each with `case`, `status`, `errorCode` and `message`. Cases:
    - `unknown-job`;
    - `bad-state-change`;
    - `upload-when-closed`;
    - `bad-delimiter`;
    - `bad-operation`;
    - `bad-object`;
    - `bad-external-id-field`;
    - `bad-soql`;
    - `child-subquery`;
    - `delete-open-job`;
    - `upload-too-large`, which is documented only.
  - `results-success.csv`, `results-failed.csv`, `results-unprocessed.csv`, `query-results.csv`;
  - `malformed.json`: per case, `stage` (`upload`, `job` or `row`) and the observed message. Cases:
    - `unknown-header`;
    - `duplicate-header`;
    - `missing-id-column`;
    - `wrong-line-ending`;
    - `short-row`;
    - `long-row`;
    - `unclosed-quote`;
    - `bom`;
    - `header-only`;
    - `empty-body`;
    - `duplicate-external-id`.
  - `upsert-multiple-match.json`, the REST `300` body;
  - `upsert-bad-field.json`.
- Every ID, name and host is synthetic. Every shape is exact.
- Produces decisions D32-NN and gaps G32-NN. Settle these questions as decisions:
  - multipart create;
  - whether more than one upload is allowed;
  - whether a pinned client uses `resultPages`;
  - aggregates in query jobs;
  - who sees whose jobs;
  - how `DailyBulkApiBatches` counts;
  - CSV value formats.

- [ ] **Step 1:** Review Salesforce release notes since v65.0 for Bulk API 2.0 and external-ID upsert.
- [ ] **Step 2:** Record wire traffic against the reference trial org (memory "Reference trial org", access-token sid). Use records created for the purpose and delete them afterwards.
  - Clients: the pinned `sf` 2.156.0 (`data import bulk`, `data export bulk`, `data upsert bulk`, `data delete bulk`), JSforce 3.11.0 `bulk2` (load and query), simple-salesforce 1.12.9 `bulk2` (insert, upsert, query), and direct calls.
  - Cover every item in the spec's "Task 1: observation" list.
  - REST upsert on a custom external-ID field: no match, one match, two matches (`300`), and a field that isn't an external ID.
  - Anything the org can't show without a settings change (hard delete permission, Open-job expiry) comes from the documentation and is logged as a gap marked "not observed".
- [ ] **Step 3:** Write the compat record in the style of `docs/compat/plan-30-record-lifecycle.md`: Observation, Decisions, Gaps, Evidence. List the S3 follow-up, the setup page, assignment rules and limit enforcement as gaps. Write the OpenSpec change with one requirement per section of the spec's Design.
- [ ] **Step 4:** Save the testdata. Run `grep -riE '00D|my\.salesforce|<username>|<instance host>' internal/platform/testdata/bulk docs/compat/plan-32-bulk-api.md` with the real values substituted. Expect no matches.
- [ ] **Step 5:** Commit with the message `docs(compat): Plan 32 observation`.

### Task 2: Generic upsert by external ID

**Files:**
- Create: `internal/records/upsert.go`, `internal/records/upsert_test.go`
- Modify: `internal/records/write.go:324-411`. `UpsertAccount` and `UpsertAccountIf` become thin callers of `UpsertBy`, and `LockAccountKeys` calls `LockExternalKeys`.
- Modify: `internal/records/batch.go:13`, `internal/platform/scoped.go:125-150`, the upsert branch in `internal/platform/http.go:454-475` (net line count must not grow), `internal/platform/composite_route.go:182,201`, `internal/platform/collections.go:109-120`, `internal/platform/http_collections.go:33`
- Test: `internal/platform/upsert_generic_test.go`. Existing Account upsert tests stay unchanged and green.

**Interfaces:**
- Produces:
  - `func (t *Tx) UpsertBy(ctx context.Context, object, field, value string, data map[string]any, check Precondition) (id string, created bool, err error)`
  - `func (t *Tx) LockExternalKeys(ctx context.Context, object, field string, values []string) error`
  - `type MultipleMatchError struct{ IDs []string }`, which implements `error`
  - `func IsExternalKey(o metadata.Object, field string) bool`: true for `Id`, or a field with `ExternalID` or `Unique` set (`internal/metadata/model.go:42,65`)
  - `func (s *Store) UpsertBy(ctx context.Context, p Principal, object, field, value string, data map[string]any, check records.Precondition) (string, bool, error)`
- `Store.Upsert` and `Store.UpsertIf` stay as Account wrappers.

- [ ] **Step 1: Write failing records tests in `upsert_test.go`.** Use a custom object with an external-ID text field.
  - `TestUpsertByCreatesWhenNoMatch`: `created == true`, the row exists, and the key value is stored.
  - `TestUpsertByUpdatesOneMatch`: `created == false`, the same id comes back, the data is applied, and the Plan 38 hook fires (an Opportunity stage rule on an external-ID field of Opportunity).
  - `TestUpsertByMultipleMatches`: returns `*MultipleMatchError` with both ids sorted, and nothing changes.
  - `TestUpsertByRejectsNonKeyField`: the error code and message equal `upsert-bad-field.json`.
  - `TestUpsertByIdField`: field `Id` with an existing id updates it. With an unknown id, the error is observed in Task 1.
  - `TestUpsertBySameKeyConcurrent`: two transactions upsert one new key, with a barrier and no sleeps. Exactly one creates and the other updates, leaving one row.
- [ ] **Step 2: Run the new tests.** Run: `TEST_DATABASE_URL=… TEST_RECORDS_URL=… TEST_IDENTITY_URL=… go test ./internal/records -run 'TestUpsertBy' -count=1`. Expected: FAIL (undefined `UpsertBy`).
- [ ] **Step 3: Implement `UpsertBy`, `LockExternalKeys`, `MultipleMatchError` and `IsExternalKey`.**
  - The key lock is a transaction advisory lock on `hashtextextended(tenant||object||field||lower(value),0)`, the same pattern `LockAccountKeys` uses.
  - Matching uses the field's column with the field's comparison rules (case-insensitive for text external IDs, as Salesforce does).
  - Then rewrite `UpsertAccount*` to call `UpsertBy(ctx, "Account", "Compat_Key__c", …)`.
- [ ] **Step 4: Run the records tests and the existing Account upsert tests.** Run: `go test ./internal/records -run 'Upsert' -count=1`. Expected: PASS.
- [ ] **Step 5: Write failing platform tests in `upsert_generic_test.go`.**
  - REST `PATCH /sobjects/{Custom}/{Field}/{value}`: `201` with `created:true`, then `200` with `created:false`.
  - Two matches: `300` with a body equal in shape to `upsert-multiple-match.json`.
  - A composite subrequest and a `PATCH /composite/sobjects/{Custom}/{Field}` collection upsert on the same object.
- [ ] **Step 6: Generalize the route matches.** In `http.go`, `composite_route.go`, `collections.go` and `http_collections.go`, match any object plus `IsExternalKey` field, then call `Store.UpsertBy`.
- [ ] **Step 7: Run the platform tests.** Run: `go test ./internal/platform -run 'Upsert|Composite|Collection' -count=1`. Expected: PASS.
- [ ] **Step 8: Commit** with the message `feat(records): upsert by external ID on every record object`.

### Task 3: Bulk storage, jobs and the outbox

**Files:**
- Create: `internal/migration/migrations/00NN_bulk_api.sql`
- Create: `internal/bulk/bulkstore/files.go`, `internal/bulk/bulkstore/postgres.go`, `internal/bulk/bulkstore/postgres_test.go`
- Create: `internal/bulk/job.go`, `internal/bulk/state.go`, `internal/bulk/service.go`, `internal/bulk/events.go`, `internal/bulk/service_test.go`, `internal/bulk/testutil_test.go`

**Interfaces:**
- Migration:
  - `sc_bulk.jobs` holds:
    - `tenant_id`, `id`;
    - `kind` (`ingest`|`query`), `object`, `operation`, `external_id_field`, `soql`;
    - `column_delimiter`, `line_ending`, `content_type`, `api_version`;
    - `options jsonb NOT NULL DEFAULT '{}'`;
    - `created_by_id` (nullable), `creator_role` (nullable), with CHECK exactly one non-null;
    - `state`;
    - `records_processed`, `records_failed`, `retries`, `reclaims`;
    - `total_processing_ms`, `api_active_processing_ms`;
    - `error_message`;
    - `created_date`, `system_modstamp`, `finished_date`;
    - `claimed_by`, `lease_until`.
  - Indexes: `(tenant_id, state, created_date)` and `(tenant_id, created_by_id)`.
  - `sc_bulk.job_events(tenant_id, seq bigint, job_id, state, at, published_at NULL)` with PK `(tenant_id, seq)`. A per-tenant sequence comes from `sc_bulk.event_counters(tenant_id, last_seq)`, updated in the same transaction.
  - `sc_bulk.files(tenant_id, job_id, name, seq int, data bytea)` with PK `(tenant_id, job_id, name, seq)`.
  - `sc_bulk.ingest_rows(tenant_id, job_id, row_no int, outcome text CHECK IN ('success','failed'), record_id, created bool, error text, line bytea)` with PK `(tenant_id, job_id, row_no)`.
  - Every table has forced RLS on `salescompel.tenant_id` and the grants `sc_bin` uses for the records role.
- `bulkstore`:
  - `type Key struct{ Tenant, Job, Name string }`.
  - `type Files interface { Put(ctx context.Context, tx pgx.Tx, k Key, seq int, data []byte) error; Open(ctx context.Context, tx pgx.Tx, k Key) io.Reader; Size(ctx context.Context, tx pgx.Tx, k Key) (int64, error); NextSeq(ctx context.Context, tx pgx.Tx, k Key) (int, error); DeleteJob(ctx context.Context, tx pgx.Tx, tenant, job string) error }`.
  - `Open` reads one chunk at a time, and only inside `tx`.
  - `type Postgres struct{}` implements it.
  - `const ChunkBytes = 1 << 20`.
- `bulk`:
  - `type Kind string` (`KindIngest`, `KindQuery`) and `type State string`, with the six state constants.
  - `type JobSpec struct{ Kind Kind; Object, Operation, ExternalIDField, Query, ColumnDelimiter, LineEnding, ContentType, AssignmentRuleID string }`.
  - `type Job struct` mirrors the row. `func (j Job) Info() map[string]any` builds the wire `JobInfo` with field names and order as in `ingest-info-*.json` and `query-info-complete.json`.
  - `type Service struct{ Pool *pgxpool.Pool; Files bulkstore.Files; Records Records; Clock func() time.Time }`.
  - Methods:
    - `Create(ctx, p policy.Principal, spec JobSpec) (Job, error)`
    - `Upload(ctx, p, id string, body io.Reader) error`
    - `SetState(ctx, p, kind Kind, id string, to State) (Job, error)`
    - `Get(ctx, p, kind, id) (Job, error)`
    - `List(ctx, p, kind, ListFilter) (ListPage, error)`
    - `Delete(ctx, p, kind, id) error`
  - `type ListFilter struct{ ConcurrencyMode, JobType string; IsPkChunkingEnabled *bool; Locator string }`.
  - `type ListPage struct{ Done bool; Records []Job; NextLocator string }`.
  - `func (s *Service) tenantTx(ctx, tenant string, fn func(pgx.Tx) error) error` sets the GUC as `metadeploy.Engine.scoped` does.
  - `func transition(ctx, tx pgx.Tx, j *Job, to State, now time.Time) error` is the only writer of `state`. It validates the move and inserts the `job_events` row.
  - `type Records interface` (the full definition is in Task 6): `Create` validates object and field access through it.
  - Errors are `*bulk.Error{Status int; Code, Message string}`, with codes and messages from `errors.json`.

- [ ] **Step 1: Write failing tests.** In `postgres_test.go`, `TestFilesRoundTrip`: 3 chunks are put, `Open` reads them in seq order, `Size` is their sum, `DeleteJob` removes them, and another tenant can't see them. In `service_test.go`:
  - `TestCreateIngestOpen`: the job comes back `Open`, and its `Info()` keys equal `ingest-info-open.json`'s keys.
  - `TestCreateRejects`: one subtest per `errors.json` case among `bad-delimiter`, `bad-operation`, `bad-object`, `bad-external-id-field`, `bad-soql`, `child-subquery`.
  - `TestTransitions`: a table of every from/to pair. Allowed moves succeed, and the rest return the `bad-state-change` error.
  - `TestEventsWrittenWithTransition`: every successful transition writes one event in order. A transition whose transaction rolls back writes none.
  - `TestUploadOnlyWhenOpen`: upload after close returns `upload-when-closed`.
  - `TestOtherUserNotFound`: user B, without View All or Modify All, calls `Get`, `SetState`, `Delete` and results on A's job. Each returns `unknown-job`, and A's job is unchanged.
  - `TestDeleteOnlyFinished`: deleting an Open job returns `delete-open-job`.
  - `TestRoleCreator`: a role-token principal creates a job, and `creator_role` is set.
- [ ] **Step 2: Run the new tests.** Run: `go test ./internal/bulk/... -count=1`. Expected: FAIL (the package doesn't exist).
- [ ] **Step 3: Write the code.** Write the migration, then `bulkstore`, then `bulk` job/state/service/events. The worker comes later. Create the `Records` interface with only the methods Create validation needs, and use a stub in tests.
- [ ] **Step 4: Run the tests.** Run: `go test ./internal/bulk/... ./internal/migration -count=1`. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(bulk): job storage, state machine and outbox`.

### Task 4: Job management over HTTP

**Files:**
- Create: `internal/platform/http_bulk.go` (dispatch, create, get, list, patch, delete), `internal/platform/http_bulk_upload.go`, `internal/platform/bulk_runtime.go`, `internal/platform/http_bulk_test.go`
- Modify: `internal/platform/http.go`. Add one line beside the `query` dispatch at `:319`: `if parts[0] == "jobs" { serveJobs(s, ctx, p, w, r, parts); return }`, compacted to keep the file at 500 lines or fewer.
- Modify: `internal/platform/runtime.go`, adding `func (s *Store) Bulk() *bulk.Service`, which is built once with `bulkstore.Postgres{}` and `Records` set to the platform implementation.

**Interfaces:**
- Consumes: `bulk.Service` from Task 3.
- Produces `func serveJobs(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string)`.
- Produces `func (s *Store) Bulk() *bulk.Service`.

- [ ] **Step 1: Write failing tests in `http_bulk_test.go`.** These go through the real handler, like the other `http_*_test.go` files.
  - Create (ingest and query): statuses and bodies match `ingest-create.json` and `query-create.json` in keys and fixed values.
  - Upload: `PUT …/batches` with `text/csv` returns `201`. A body over 100 MB is refused with the `upload-too-large` error, using a counting reader so the test streams instead of allocating.
  - `PATCH` close and abort.
  - `GET` one job, and the list with `nextRecordsUrl` paging past one page (shrink the page size in a test hook).
  - `DELETE` returns `204`.
  - Every error case from `errors.json` that is reachable over HTTP returns the same status and body.
  - Each response has `Sforce-Limit-Info`, and `api_usage` goes up by one per request.
- [ ] **Step 2: Run the tests.** Run: `go test ./internal/platform -run 'TestBulkHTTP' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement the handlers.** The upload handler calls `http.NewResponseController(w).SetReadDeadline(time.Now().Add(10*time.Minute))` before reading, and streams the body into `Service.Upload` through an `io.LimitReader` set to 100 MB + 1. If Task 1 recorded multipart create, `POST /jobs/ingest` with `multipart/form-data` creates the job and uploads in one request.
- [ ] **Step 4: Run the tests.** Same command. Expected: PASS. Also run `sh scripts/check-file-size.sh`, expecting no output.
- [ ] **Step 5: Commit** with the message `feat(bulk): job management endpoints`.

### Task 5: CSV dialects

**Files:**
- Create: `internal/bulk/csv.go` (reader), `internal/bulk/csv_write.go` (writer), `internal/bulk/values.go` (cell to field value, and back), `internal/bulk/csv_test.go`, `internal/bulk/values_test.go`

**Interfaces:**
- `func Delimiter(name string) (rune, error)` maps `COMMA` to `,`, `TAB` to `\t`, `PIPE` to `|`, `SEMICOLON` to `;`, `CARET` to `^`, `BACKQUOTE` to `` ` ``.
- `type Reader struct` is built with `func NewReader(r io.Reader, delimiter rune, lineEnding string) *Reader`.
- `(*Reader).Header() ([]string, error)` strips a leading BOM if Task 1 observed that Salesforce accepts it.
- `(*Reader).Next() (row []string, raw []byte, err error)`: `raw` is the row's original bytes for the result files.
- `*RowError{Code, Message string}` is a fault confined to the row. `*FileError{Message string}` is a fault for the rest of the file. Their messages come from `malformed.json`.
- `type Writer struct` is built with `func NewWriter(w io.Writer, delimiter rune, lineEnding string) *Writer`. It has `Write(cells []string) error` and `WriteRaw(prefix []string, raw []byte) error`. `WriteRaw` prepends the `sf__` cells to the original row bytes.
- `func CellToValue(f metadata.Field, cell string, op string) (value any, set bool, err *RowError)`: an empty cell means not set on update and empty on insert, and `#N/A` means null. Dates, date-times, booleans and numbers follow Task 1's formats.
- `func ValueToCell(f metadata.Field, v any) string` uses the query export formats from `query-results.csv`.

- [ ] **Step 1: Write failing tests.**
  - `TestReaderDialects`: every delimiter × line-ending pair parses the same 3 rows.
  - `TestReaderQuoted`: cells holding the delimiter, an embedded newline, `""` and multibyte UTF-8 come back exact, and `raw` equals the input bytes.
  - `TestReaderFaults`: one subtest per `malformed.json` row-stage or file-stage case returns the right error type and message.
  - `TestWrongLineEnding`: a CRLF file read as LF gives the observed `wrong-line-ending` outcome.
  - `TestWriterRoundTrip`: for every Reader fixture, writing it and reading it back gives the same cells.
  - `TestCellToValue`: one table entry per field type, for empty and `#N/A`.
  - `TestValueToCell`: matches `query-results.csv` per type.
- [ ] **Step 2: Run the tests.** Run: `go test ./internal/bulk -run 'TestReader|TestWriter|TestCell|TestValue|TestWrongLine' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement the reader, writer and value conversion.** Build the reader on `encoding/csv` with `LazyQuotes=false` and `FieldsPerRecord=-1`, so column-count faults come back as `RowError` and stop nothing. Wrap the input in a byte-counting reader so `raw` can be cut out.
- [ ] **Step 4: Run the tests.** Same command. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(bulk): CSV dialects and value conversion`.

### Task 6: Ingest processing and result files

**Files:**
- Create: `internal/bulk/ingest.go`, `internal/bulk/ingest_results.go`, `internal/bulk/ingest_test.go`, `internal/bulk/ingest_crash_test.go`
- Modify: `internal/platform/bulk_runtime.go` (the `Records` implementation), `internal/platform/http_bulk.go` (the three results routes)
- Test: `internal/platform/bulk_ingest_test.go` (the real record service, with hooks)

**Interfaces:**
- The full `Records` interface (`internal/bulk/records.go`):

```go
type Records interface {
	// Within runs fn in one tenant transaction acting as p (rebuilt from the
	// job's creator by the platform: user id, or role). bind wraps any
	// transaction, including a savepoint, in record operations.
	Within(ctx context.Context, p policy.Principal, fn func(tx pgx.Tx, bind func(pgx.Tx) RecordOps) error) error
	Describe(ctx context.Context, p policy.Principal, object string) (metadata.Object, error)
}
type RecordOps interface {
	Create(ctx context.Context, object string, data map[string]any) (string, error)
	Update(ctx context.Context, object, id string, data map[string]any) error
	Delete(ctx context.Context, object, id string) error
	UpsertBy(ctx context.Context, object, field, value string, data map[string]any) (string, bool, error)
	HardDelete(ctx context.Context, object, id string) error // Delete then EmptyRecycleBin([id])
	QueryEach(ctx context.Context, soql string, all bool, batch int, fn func(header []string, rows [][]string) error) error // Task 7
}
```

- `func (s *Service) ProcessIngest(ctx context.Context, j *Job, renew func() error) error` handles one claimed job.
- `const DefaultChunk = 200`.
- `func (s *Service) IngestResults(ctx, p, id string, which ResultKind, w io.Writer) error`, with `ResultSuccessful`, `ResultFailed` and `ResultUnprocessed`.
- `func creatorPrincipal(j Job) policy.Principal` returns `Principal{Tenant, User: created_by_id}` or `{Tenant, Role: creator_role}`. `Store.within` resolves access for it (`internal/platform/runtime.go:103-106`).
- An inactive user fails the job with the observed message.

- [ ] **Step 1: Write failing tests in `ingest_test.go`.** Use a fake `Records` that records calls and can be told to fail given rows.
  - `TestHeaderFaultFailsJob`: for each job-stage case in `malformed.json`, the job is `Failed` with the message, and nothing is written.
  - `TestRowOutcomes`: 5 rows, with row 3 failing. The successful file has 4 rows with `sf__Id,sf__Created` then the original columns. The failed file has row 3 with `sf__Id,sf__Error` and its original bytes. The headers equal `results-*.csv`.
  - `TestEmptyCellsAndNA`: on update, empty cells aren't passed and `#N/A` is passed as nil.
  - `TestHeaderOnlyAndEmptyBody`: the job ends as `malformed.json` says.
  - `TestDuplicateExternalIDInFile`: matches the `duplicate-external-id` observation, and the fake sees only one create.
  - `TestAbortBetweenChunks`: abort after chunk 1 with chunk size 2 and 5 rows. The job is `Aborted`, 2 rows are processed, and the unprocessed file holds rows 3–5.
  - `TestLockRetry`: the fake returns a deadlock error twice for a chunk. The chunk succeeds, and `retries == 2`. After 10 failures the rows fail with `UNABLE_TO_LOCK_ROW`.
  - `TestCountsMonotonic`: after each committed chunk, `Get` shows `records_processed` equal to the committed outcomes.
- [ ] **Step 2: Write a failing test in `ingest_crash_test.go`.** `TestResumeAfterCrash`: cancel the context from inside the fake during chunk 2's third row, then process again. Across both runs:
  - each row has exactly one outcome;
  - creates equal the row count;
  - `records_processed` equals the row count.
- [ ] **Step 3: Write failing tests in `bulk_ingest_test.go`.** These use the real platform.
  - Insert, update, upsert (custom external ID), delete (the record lands in the recycle bin) and hardDelete (not in the bin; a user without Modify All Data gets the observed error).
  - A bulk update that moves an Opportunity stage fires the Plan 38 stage rule and history, exactly as REST does.
  - A field the creator can't edit fails the job at the header, as Task 1 observed.
  - A record the creator can't see by sharing fails its row with the REST error code.
- [ ] **Step 4: Run the tests.** Run: `go test ./internal/bulk ./internal/platform -run 'TestHeader|TestRow|TestEmpty|TestDuplicate|TestAbort|TestLock|TestCounts|TestResume|TestBulkIngest' -count=1`. Expected: FAIL.
- [ ] **Step 5: Implement `ProcessIngest`, `Records`/`RecordOps` in the platform, and `IngestResults`.**
  - Each chunk is one `Records.Within`. Each row runs under `sp, _ := tx.Begin(ctx)`, which is a savepoint, and goes through `bind(sp)`.
  - The `ingest_rows` entries and the job counters are written in the chunk transaction.
  - Resume starts from `max(row_no)+1` of the committed rows.
  - The unprocessed file streams the upload and skips any `row_no` that has an outcome.
  - `renew` extends the lease after each chunk.
- [ ] **Step 6: Run the tests.** Same command. Expected: PASS.
- [ ] **Step 7: Commit** with the message `feat(bulk): ingest processing and result files`.

### Task 7: Query jobs

**Files:**
- Modify: `internal/soql/execute.go`, adding `Options.Each func(rows []map[string]any) error` and `Options.EachBatch int`
- Modify: `internal/soql/paging.go:30-104`. When `Each` is set, read in batches with no locator and no `maxLocatorIDs` cap.
- Create: `internal/soql/each_test.go`, `internal/bulk/query.go`, `internal/bulk/query_results.go`, `internal/bulk/query_test.go`
- Modify: `internal/platform/bulk_runtime.go` (`QueryEach`), `internal/platform/http_bulk.go` (the results route, plus `resultPages` if Task 1 recorded it)

**Interfaces:**
- `soql.Options.Each`: the engine calls it once per batch of up to `EachBatch` rows, in the query's order, and returns the callback's error.
- `Records` gains `Snapshot(ctx context.Context, p policy.Principal, fn func(ops RecordOps) error) error`. It is `Within` with the transaction begun as `pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}`, so the isolation is set before the GUC and access queries run. Extend `records.WithTenantTx` to accept transaction options. `ProcessQuery` reads through `Snapshot`, and writes its pages in separate short tenant transactions, because the snapshot transaction is read-only.
- `func (s *Service) ProcessQuery(ctx context.Context, j *Job, renew func() error) error` writes pages named `query-page-<n>`.
- `const PageRows = 50000`.
- `func (s *Service) QueryResults(ctx, p, id, locator string, maxRecords int, w io.Writer) (next string, n int, err error)`. `next == ""` is written as the header `Sforce-Locator: null`.
- Locator format: base64 of `page:row`.

- [ ] **Step 1: Write a failing test in `each_test.go`.** `TestEachPastLocatorCap`: lower the cap through the test hook `setLocatorCapForTest(t, 10)` and insert 25 rows. `Each` with `EachBatch` 7 sees batches of 7, 7, 7 and 4, in `ORDER BY` order, with no locator stored. Without `Each`, the same query still fails over the cap, which is unchanged behavior.
- [ ] **Step 2: Write failing tests in `query_test.go`.**
  - `TestQueryJobPages`: 120 rows with `PageRows` set to 50 in the test. There are 3 pages; following the locators returns every row once; the header and value formats equal `query-results.csv`.
  - `TestMaxRecordsSplitsPage`: `maxRecords=20` on a 50-row page gives locators that resume mid-page.
  - `TestQueryAllIncludesDeleted`: a deleted record appears only under `queryAll`.
  - `TestQuerySnapshot`: rows inserted by another transaction after the job's snapshot began are absent. A barrier holds the job between batches.
  - `TestQueryAbort`: abort between pages leaves the job `Aborted`.
  - `TestGzip`: with `Accept-Encoding: gzip`, the results response is gzip and decodes to the same bytes.
- [ ] **Step 3: Run the tests.** Run: `go test ./internal/soql ./internal/bulk ./internal/platform -run 'TestEach|TestQueryJob|TestMaxRecords|TestQueryAll|TestQuerySnapshot|TestQueryAbort|TestGzip' -count=1`. Expected: FAIL.
- [ ] **Step 4: Implement `Each`, `QueryEach`, `ProcessQuery` and `QueryResults`.** Download handlers extend the write deadline with `SetWriteDeadline(time.Now().Add(10*time.Minute))`.
- [ ] **Step 5: Run the tests.** Same command. Expected: PASS. Also run `go test ./internal/soql -count=1` to cover the existing paging behavior.
- [ ] **Step 6: Commit** with the message `feat(bulk): query jobs and paged results`.

### Task 8: Workers, housekeeping and the commands

**Files:**
- Create: `internal/bulk/worker.go`, `internal/bulk/housekeeping.go`, `internal/bulk/worker_test.go`, `internal/bulk/housekeeping_test.go`
- Create: `cmd/salescompel/bulk.go`, `cmd/salescompel/bulk_test.go`
- Modify: `cmd/salescompel/main.go:83-140`, adding the `--bulk-workers` flag (default 2), `case "bulk":`, and starting and stopping the pool with the server's shutdown

**Interfaces:**
- `type Worker struct{ Service *Service; Name string; Lease time.Duration; Poll time.Duration; last string }`.
- The defaults are `Lease` 2 minutes and `Poll` 1 s. `Name` is host:pid:n.
- `func (w *Worker) RunOnce(ctx context.Context) (bool, error)`: rotates tenants from `public.tenants` after `last`, like `metadeploy.Engine.RunOnce`. It prefers tenants with no running job. In each tenant transaction it claims with `FOR UPDATE SKIP LOCKED` either the oldest `UploadComplete` job or an `InProgress` job with `lease_until < now`.
- A reclaim adds to `reclaims`. Past 10, the job fails with the observed retry-limit message.
- `func (w *Worker) Run(ctx context.Context) error`.
- `func RunPool(ctx context.Context, s *Service, n int) error`.
- `func (s *Service) Housekeep(ctx context.Context, now time.Time) (HousekeepCounts, error)` runs under `pg_try_advisory_lock(hashtextextended('sc_bulk.housekeep',0))`. `Run` calls it at most once an hour.
- `type HousekeepCounts struct{ Aborted, Deleted int }`.

- [ ] **Step 1: Write failing tests.**
  - `TestClaimSkipsLocked`: two workers and two jobs. Each claims a different job, and a third `RunOnce` finds nothing.
  - `TestTenantRotation`: tenant A has 3 jobs and B has 1. With one worker, B's job runs second, not fourth.
  - `TestReclaimExpiredLease`: a job is `InProgress` with an expired lease and a fake clock. It is claimed, `reclaims == 1`, and it finishes.
  - `TestReclaimLimit`: a job whose `reclaims` is already 10 is `Failed`.
  - `TestInactiveCreatorFails`.
  - `TestHousekeep`: an Open job untouched for 24 hours plus 1 minute is aborted, and one at 23 hours is not. A job finished 7 days plus 1 minute ago is deleted with its files, rows and events, and one at 6 days stays. A second concurrent `Housekeep` returns zero counts.
  - `cmd/salescompel/bulk_test.go`: `bulk` with no subcommand errors with a usage line. `bulk worker --workers 0` is refused.
  - A `serve` flag parse test: `--bulk-workers=0` is accepted.
- [ ] **Step 2: Run the tests.** Run: `go test ./internal/bulk ./cmd/salescompel -run 'TestClaim|TestTenant|TestReclaim|TestInactive|TestHousekeep|TestBulk' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement the worker loop, housekeeping and the commands.**
  - On SIGTERM, `serve` cancels the pool's context. The pool lets the current chunk's transaction finish, then returns.
  - `bulk worker` uses the records database URL that `serve` uses. It needs no owner URL.
- [ ] **Step 4: Run the tests.** Same command. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(bulk): workers, housekeeping, serve and bulk worker`.

### Task 9: Limits and OpenAPI

**Files:**
- Create: `internal/bulk/usage.go`, `internal/bulk/usage_test.go`
- Modify: `internal/platform/http_limits.go` (read real usage for the three Bulk keys), `api/candidate-openapi.yaml`, the OpenAPI traffic test, and `compat/clients/node/src/candidate-openapi-bulk.ts` (new)

**Interfaces:**
- `type Usage struct{ QueryJobs, Batches, QueryStorageMB int }`.
- `func UsageFor(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) (Usage, error)`:
  - query jobs created in the last 24 hours;
  - batches as Task 1 decided (default: `ceil(rows/10000)` per ingest job finished in the last 24 hours);
  - stored query page bytes, rounded up to whole MB.

- [ ] **Step 1: Write failing tests.** `TestUsageFor` covers each count, with jobs just inside and just outside 24 hours. The `/limits` test shows `Remaining` = max − usage for the three keys. The OpenAPI test validates the Task 4 and Task 7 responses against the new schemas `JobInfo`, `QueryJobInfo`, `JobList` and the CSV media types.
- [ ] **Step 2: Run the tests.** Run: `go test ./internal/bulk ./internal/platform -run 'TestUsage|TestLimits|OpenAPI' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement the usage counts and the OpenAPI additions.** Add the paths and schemas to `api/candidate-openapi.yaml` and wire `UsageFor` into `/limits`.
- [ ] **Step 4: Run the tests.** Same command. Expected: PASS.
- [ ] **Step 5: Commit** with the message `feat(bulk): limits usage and OpenAPI`.

### Task 10: Acceptance journeys

**Files:**
- Create: `compat/clients/node/src/candidate-bulk.ts` (JSforce and raw HTTP), `compat/clients/node/src/candidate-bulk-cli.ts` (`sf`)
- Modify: `compat/clients/python/probe.py` (simple-salesforce `bulk2`)
- Modify: `compat/clients/node/src/candidate-acceptance-oauth-steps.ts`, `compat/clients/node/src/candidate-oauth-worker.ts` (register the steps, as `lifecycleSteps` is registered), `compat/clients/node/src/candidate-acceptance-service.ts` (starting a standalone worker for one step)

**Interfaces:**
- `export const bulkSteps = ["bulk/ingest-sf-cli", "bulk/export-sf-cli", "bulk/jsforce", "bulk/simple-salesforce", "bulk/failures-and-abort", "bulk/standalone-worker"]`.
- Failure notes hold the step, the check and a code only, like `candidate-lifecycle.ts`.

- [ ] **Step 1: Write the journeys.**
  - `sf data import bulk` of a CSV with quoted delimiters, newlines and multibyte text, then `sf data export bulk` of the same rows. The exported cells equal the imported ones.
  - `sf data upsert bulk` on a custom external-ID field, run twice. The second run reports updates, not creates.
  - `sf data delete bulk`.
  - JSforce `bulk2.loadAndWaitForResults` for insert and update, and `bulk2.query` of more than 50,000 rows, seeded through bulk insert. This exercises paging past the locator cap.
  - simple-salesforce `bulk2` insert, upsert and query.
  - Failures: a partial failure (`successfulResults` and `failedResults` contents), an abort, a malformed file (the job-level message), and another user's job returning `NOT_FOUND`.
  - `bulk/standalone-worker`: restart the candidate with `--bulk-workers=0`, start `salescompel bulk worker` with `spawnOwned`, run one load, then restore the default.
- [ ] **Step 2: Check the journeys locally without running them.** Run `npm --prefix compat/clients/node run typecheck` (or the project's tsc command) and `python3 -m py_compile compat/clients/python/probe.py`. Expected: no errors. Don't run the journeys locally: they run in CI.
- [ ] **Step 3: Commit** with the message `test(acceptance): Bulk API 2.0 journeys`.

### Task 11: Documentation and records

**Files:**
- Modify:
  - `docs/compat/plan-32-bulk-api.md`: final decisions and gaps, Evidence with the test names, and the follow-ups (S3 behind `bulkstore.Files`, setup page, assignment rules, limit enforcement in Plan 48, events publisher).
  - `README.md` and `docs/compat/README.md`: the Bulk API 2.0 line.
  - `docs/paths/README.md`: Plan 32 marked in progress, with a link to the plan.
  - `docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md`: the Plan 32 implementation record, written at merge.
  - The operator docs for `--bulk-workers` and `salescompel bulk worker`, wherever `serve` flags are documented (find them with `grep -rn "access-token-ttl" docs README.md`).
  - `openspec/changes/plan-32-bulk-api/tasks.md`: tick the tasks.

- [ ] **Step 1:** Write the docs. Then run `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`, `gofmt -l .` and `go vet ./...`. Expected: no output, and exit code 0.
- [ ] **Step 2:** Commit with the message `docs(bulk): Plan 32 records`.

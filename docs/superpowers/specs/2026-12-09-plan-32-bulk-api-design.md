# Plan 32 — Bulk API 2.0: design

Issue: [#22](https://github.com/occupysaas/salescompel/issues/22).
Brief: [docs/paths/plan-32-bulk-api.md](../../paths/plan-32-bulk-api.md).
Roadmap: §3, Plan 32; §6, "Transactional job outbox".

## Intent

Data loaders, backup tools and migration scripts move records in bulk through
Bulk API 2.0, not row by row through REST. Today SalesCompel has no Bulk API at
all, so `sf data import bulk`, `sf data export bulk`, JSforce `bulk2` and
simple-salesforce `bulk2` all fail. Plan 32 adds Bulk API 2.0 ingest and query
jobs, the background workers that run them, and the files they read and write.

Plan 32 also unblocks track D: Plan 45 (data load) and Plan 46
(reconciliation and export) build on its job machinery, and Plan 47's
extractor can later move from paged REST to Bulk.

Success: unmodified `sf data import bulk`, `sf data export bulk`, JSforce
`bulk2` and simple-salesforce `bulk2` create, update, delete and export
records against SalesCompel, including partial failures, aborts and a
malformed file, and get the same states, result files and errors Salesforce
documents.

## Goals

- Ingest jobs: `insert`, `update`, `upsert`, `delete`, `hardDelete` on every
  record object the user can write, with CSV upload, close, abort, delete,
  status, list, and the three result files (successful, failed,
  unprocessed).
- Query jobs: `query` and `queryAll` over the existing SOQL engine, with
  status, abort, delete, list and paged CSV results (`locator`,
  `maxRecords`).
- Row-level partial success: one bad row fails that row only and lands in
  the failed results with Salesforce's error code and message.
- Malformed input handled as Salesforce does: header and file-level faults
  fail the job with `errorMessage`; row-level faults fail the row.
- Workers that survive crashes and restarts without losing or repeating a
  row, run inside `serve` by default and as a separate process when wanted.
- Job and result retention: jobs and their files are removed 7 days after
  they finish.
- `/limits` reports real usage for the Bulk entries it already lists
  (`DailyBulkApiBatches`, `DailyBulkV2QueryJobs`,
  `DailyBulkV2QueryFileStorageMB`).
- The job table works as a transactional outbox: every state change writes
  an event row in the same transaction, ready for a later events plan.

## Non-goals

- Bulk API 1.0 and the SOAP-based async API (roadmap §5).
- Platform Events, Pub/Sub and CDC (roadmap §5). Plan 32 writes the outbox
  rows; nothing consumes them yet.
- S3-compatible storage. Files live in Postgres behind a storage interface;
  S3 is a recorded follow-up (maintainer, 2026-12-09).
- PK chunking and Bulk 1.0 headers (`Sforce-Enable-PKChunking`): they are
  1.0 features.
- Enforcing Bulk limits (refusing jobs over the daily counts). Plan 32 counts
  and reports, like Plan 30 does for API requests; enforcement is Plan 48.
- A web page for bulk jobs (Salesforce's "Bulk Data Load Jobs" setup page).
  Recorded as a gap.
- Assignment rules (`assignmentRuleId`): accepted and ignored, recorded as a
  gap, because SalesCompel has no assignment rules.

## Anti-goals

- A second write path. Every bulk row goes through the same `internal/records`
  create, update and delete operations REST uses, so Plan 38 hooks (stage
  rules, history), validation, sharing, field permissions and the recycle bin
  behave exactly as they do for REST. A bulk insert that skips a hook is a
  failure even if the rows land.
- Holding a whole upload or result set in memory. Workers stream: memory use
  stays bounded by chunk size, not file size.
- A job that can sit forever in `UploadComplete` or `InProgress` because no
  worker is running or a worker died.
- Blocking other tenants: one tenant's large job must not stop another
  tenant's job from starting.
- Leaking data across tenants or users: workers act as the job's creator,
  under RLS, with the creator's permissions.

## Constraints

- Go 1.25, PostgreSQL 17, RLS on `salescompel.tenant_id`; `sc_*` schemas.
- `serve` sets `ReadTimeout` 20 s and `WriteTimeout` 30 s on every request.
  Uploads (up to 100 MB) and result downloads need longer, per request.
- Migration numbers are taken at merge time.
- No source file over 500 lines; no wall-clock assertions in tests.
- CLEAN_ROOM: behavior comes from Salesforce's public documentation and from
  observed wire traffic, never from Salesforce CLI, plugin or JSforce source.
- Full candidate acceptance runs only in CI.

## Approaches

**Where files live** (uploaded CSV, ingest results, query result pages):

1. *Postgres only* (chosen): chunked `bytea` rows in an `sc_bulk` schema. No
   new service for small self-hosted installs or CI, and the files commit in
   the same transaction as job state and record writes. The cost is database
   growth, kept in check by 7-day retention. The Metadata API worker already
   stores deploy zips this way.
2. *S3-compatible only* (MinIO in CI): what the roadmap expected. Scales
   better but makes object storage a required service for every install.
3. *Both behind one interface*: most to build and test now.

The maintainer chose 1, behind a small storage interface so S3 can be added
later as an upgrade.

**How the worker runs:**

1. *Inside `serve` only*: one process, but import load competes with API
   traffic and cannot be moved off the web process.
2. *A separate `salescompel bulk worker` only*: isolates load, but every
   install needs a second process, and jobs hang if nobody starts it.
3. *Both, one code path* (chosen): `serve` starts a worker pool by default
   (`--bulk-workers=2`, `0` turns it off); `salescompel bulk worker` runs the
   same loop standalone. Jobs are claimed with row locks and leases, so any
   mix of processes is safe and a crashed worker's job is picked up again.

The maintainer chose 3.

## Design

### Wire surface

All under `/services/data/vNN.N/jobs/`, for every API version SalesCompel
serves, with the existing OAuth bearer auth, error envelope and
`Sforce-Limit-Info` header. Every request counts in `sc_setup.api_usage`.

Ingest:

| Request | Result |
| --- | --- |
| `POST /jobs/ingest` | create a job (`Open`), or create and upload in one multipart request if Task 1 observes clients using it |
| `PUT /jobs/ingest/{id}/batches` (`text/csv`) | store an upload, `201` |
| `PATCH /jobs/ingest/{id}` `{"state":"UploadComplete"}` | close: queue for processing |
| `PATCH /jobs/ingest/{id}` `{"state":"Aborted"}` | abort |
| `GET /jobs/ingest/{id}` | job info with counts and timings |
| `GET /jobs/ingest` | list, with `isPkChunkingEnabled`, `jobType`, `concurrencyMode`, `queryLocator`; paged by `nextRecordsUrl` |
| `GET /jobs/ingest/{id}/successfulResults/` | `sf__Id`, `sf__Created`, then the uploaded columns |
| `GET /jobs/ingest/{id}/failedResults/` | `sf__Id`, `sf__Error`, then the uploaded columns |
| `GET /jobs/ingest/{id}/unprocessedrecords/` | the uploaded columns of rows never attempted |
| `DELETE /jobs/ingest/{id}` | delete a finished or aborted job and its files |

Query:

| Request | Result |
| --- | --- |
| `POST /jobs/query` | create (`UploadComplete`), validated by parsing the SOQL first |
| `GET /jobs/query/{id}` | job info |
| `GET /jobs/query` | list, paged |
| `GET /jobs/query/{id}/results?locator=&maxRecords=` | CSV page; `Sforce-Locator` (`null` on the last page) and `Sforce-NumberOfRecords` headers |
| `GET /jobs/query/{id}/resultPages` | only if Task 1 shows a pinned client uses it |
| `PATCH /jobs/query/{id}` `{"state":"Aborted"}` | abort |
| `DELETE /jobs/query/{id}` | delete |

Job options: `object`, `operation`, `externalIdFieldName`, `contentType`
(`CSV` only), `columnDelimiter` (`BACKQUOTE`, `CARET`, `COMMA`, `PIPE`,
`SEMICOLON`, `TAB`), `lineEnding` (`LF`, `CRLF`), `assignmentRuleId`
(ignored). Job IDs are 18-character IDs with the `750` key prefix. Job info
fields, states (`Open`, `UploadComplete`, `InProgress`, `JobComplete`,
`Failed`, `Aborted`), error codes (`NOT_FOUND`, `INVALIDJOBSTATE`,
`INVALIDJOB`, `INVALID_FIELD`, `API_ERROR` and others) and messages follow
Task 1's observation; the public docs are the starting point.

Results downloads accept `Accept-Encoding: gzip`. Upload and download
handlers raise their own read and write deadlines with
`http.ResponseController`, so the server-wide 20 s and 30 s limits stay for
every other route. An upload over 100 MB is refused with Salesforce's error.
Whether a job accepts more than one upload is settled by Task 1.

### Storage

New schema `sc_bulk`, every table keyed by `tenant_id` first, with forced RLS
like `sc_bin`:

- `sc_bulk.jobs`: id, kind (ingest or query), object, operation, options,
  SOQL text, creator, state, counts (`numberRecordsProcessed`,
  `numberRecordsFailed`, `retries`), timings, `errorMessage`, created,
  modified and finished times, and the lease (`claimed_by`, `lease_until`).
- `sc_bulk.job_events`: append-only, one row per state change, written in the
  same transaction as the change (the outbox; see below).
- `sc_bulk.files`: (tenant, job, name, seq) → `bytea` chunk. Names are
  `upload`, `query-page`. Chunks are around 1 MB so no single value grows
  large.
- `sc_bulk.ingest_rows`: (tenant, job, row number) → outcome
  (`success`, `failed`), record id, created flag, error, plus the row's
  original bytes. Rows never attempted have no entry; the unprocessed file is
  the upload minus attempted rows.

Code reaches files only through a `bulkstore.Files` interface (put a chunk,
read a stream, delete a job's files). The Postgres implementation is the only
one in Plan 32. S3-compatible storage is a follow-up that implements the same
interface.

### Ingest processing

A worker that claims an ingest job:

1. Parses the header row with the job's delimiter and line ending. A header
   fault (unknown field, duplicate column, missing `Id` for `update`/`delete`,
   missing external ID column for `upsert`, a field the user cannot write,
   wrong line ending) fails the job with Salesforce's `errorMessage` and
   attempts no rows.
2. Streams rows in chunks (default 200). Each chunk is one database
   transaction acting as the job's creator. Each row runs under a savepoint,
   so a failed row rolls back alone and is recorded as `failed` with its
   error code and message.
3. Writes the chunk's `ingest_rows` entries and the job's new counters in
   the same transaction as the record writes, then commits. A crash
   mid-chunk loses the whole chunk, records and outcomes together, and the
   next claim resumes at the first row without an outcome. No row is lost or
   repeated.
4. Checks for abort between chunks. An aborted job keeps the rows already
   committed, as Salesforce does; the rest are unprocessed.
5. A row-level fault in the CSV (wrong column count, unclosed quote) fails
   that row. A fault that makes the rest of the file unreadable fails the
   remaining rows. Task 1 records which Salesforce does for each case.

Values follow Salesforce's CSV rules: an empty cell leaves the field
unchanged on update and empty on insert; `#N/A` sets null; dates and
date-times in ISO 8601; booleans `true`/`false`; relationship columns by
external ID (`Account.ExternalKey`) resolve through the same lookup REST uses
where it exists, otherwise the row fails with Salesforce's error.

Operations map to the record service:

- `insert`, `update`, `delete`: the existing create, update and delete
  operations. Delete moves records to the recycle bin with Plan 30's cascade.
- `upsert`: a generic upsert by external ID in the record service (see
  "Generic upsert").
- `hardDelete`: delete, then purge the bin roots the job created, inside the
  same chunk transaction, using Plan 30's purge path. Needs Modify All Data
  (SalesCompel has no separate "Bulk API Hard Delete" permission; recorded as
  a gap).

Lock conflicts (deadlock, serialization failure, lock timeout) retry the
chunk up to 10 times and count in `retries`. A row that still fails is
recorded with `UNABLE_TO_LOCK_ROW`.

### Generic upsert

REST upsert works only for Account today (`UpsertAccount`). Bulk upsert is
how most loads run, so Plan 32 adds upsert by external ID to the record
service for every record object, and REST
`PATCH /sobjects/{Object}/{Field}/{value}` and Composite use it too (maintainer,
2026-12-09: "add it if you need it"). `Id` and any field marked External ID or
unique are valid keys. Matching follows Salesforce: no match creates, one
match updates, several matches fail with `DUPLICATE_EXTERNAL_ID` (REST `300`
with the matching IDs). Concurrent upserts of the same key are serialized with
a key lock, as `LockAccountKeys` does for Account. The Account path becomes a
caller of the generic one.

### Query processing

A worker that claims a query job runs the SOQL through the same engine as
REST `query`/`queryAll`, as the job's creator, in one read-only
`REPEATABLE READ` transaction, so the result is one consistent snapshot. It
writes CSV pages of up to 50,000 rows into `sc_bulk.files`, with column
headers and value formats as Task 1 observes (relationship columns as
`Account.Name`, null as empty, date-times with milliseconds and `Z`).
Plan 29's 50,000-ID locator cap must not apply to query jobs: the worker reads
through the engine's paging without a locator, or the builder adds an
internal keyset path. Child subqueries are refused at job creation, as
Salesforce does for Bulk query. Aggregates follow Task 1.

`results?locator=` maps the locator to a page and row offset. `maxRecords`
splits a stored page; the next locator points into it.

### Workers

One loop, in `internal/bulk`, used by both entry points:

- `salescompel serve --bulk-workers=N` (default 2; 0 disables).
- `salescompel bulk worker [--workers N]`, which runs until interrupted.

Claiming: a worker picks the next `UploadComplete` job, or an `InProgress`
job whose lease has expired, with `FOR UPDATE SKIP LOCKED`, sets its lease
(for example 2 minutes) and renews it after every chunk. Picking rotates
across tenants, as the Metadata API worker does, and prefers tenants with no
job already running, so one tenant cannot hold every worker while others
wait. An expired-lease reclaim counts as a retry; past 10 retries the job
fails with Salesforce's retry-limit message.

The worker acts as the job's creator: it loads that user's principal
(profile, permission sets, sharing) at claim time. A creator who has been
deactivated fails the job.

Housekeeping, in the same loop, behind an advisory try-lock so only one
worker does it at a time: once an hour, abort `Open` jobs untouched for 24
hours (my call: an abandoned upload must not stay in Postgres forever; Task 1
records Salesforce's rule if it can be seen), and delete finished jobs older
than 7 days with their files, rows and events.

Shutdown: `serve` stops claiming on SIGTERM, lets the current chunk commit,
and exits. A job left `InProgress` is reclaimed when its lease expires.

### Job submitters other than HTTP (my call)

The HTTP handlers call a Go service in `internal/bulk` (create, upload, close,
abort, status, results), so later plans, Plan 45 first, can submit jobs
without going through HTTP. Jobs carry an `options` JSONB column for
per-job write options. Plan 32 defines no options beyond the wire ones and
builds no hook suppression, preset IDs or audit-field setting: those are
Plan 45's, added through this seam without a schema change.

### Who the worker acts as (my call)

The job stores the creator as the request principal had it: the user id for a
user session, or the role for a provisioned role token (which has no user
row). The worker rebuilds the same principal at claim time, through the same
access resolution REST uses. The deactivation rule applies only to user
creators.

### The outbox

`sc_bulk.job_events` gets a row for every state change (`Open`,
`UploadComplete`, `InProgress`, `JobComplete`, `Failed`, `Aborted`, deleted),
in the same transaction as the change, with a monotonic sequence per tenant
and a nullable `published_at`. Nothing reads it in Plan 32. A later events
plan adds a publisher that reads unpublished rows, without touching the job
code. Housekeeping removes events with their job.

### Limits

`DailyBulkV2QueryJobs` counts query jobs created in the last 24 hours;
`DailyBulkApiBatches` counts ingest batches as Salesforce defines them
(Task 1 confirms: one per 10,000 rows processed); `DailyBulkV2QueryFileStorageMB`
reports the stored query result size. Plan 30's `/limits` reads them; the
maximums stay as configured.

### Access

- Creating, reading, aborting and deleting a job needs API Enabled. A user
  sees only their own jobs, unless they have View All Data or Modify All
  Data (Task 1 confirms Salesforce's rule).
- Row writes and query reads apply the creator's object, field and sharing
  access, exactly as REST does, through the record service and SOQL engine.

### OpenAPI

`api/candidate-openapi.yaml` gains the jobs paths, `JobInfo`,
`QueryJobInfo`, the list shapes and the CSV media types, kept in step with
the traffic test like Plan 30's additions.

### Code layout

- `internal/bulk`: job model, state machine, CSV reader and writer, worker
  loop, housekeeping, limits counters.
- `internal/bulk/bulkstore`: the `Files` interface and its Postgres
  implementation.
- `internal/platform/http_bulk_*.go`: handlers, split to stay under 500
  lines.
- `cmd/salescompel/bulk.go`: `salescompel bulk worker`; the `serve` flag.
- Migration `00NN_bulk_api.sql`: `sc_bulk` tables, RLS, grants.

### Tests and acceptance

- Unit and database tests for: the CSV dialects and faults; each operation's
  row outcomes; crash in the middle of a chunk (resume without duplicates or
  gaps, checked by row counts and outcomes, not timing); abort between
  chunks; lease expiry reclaim; tenant rotation; hooks running for bulk
  writes (a Plan 38 stage rule fires on bulk update); permission denials;
  retention.
- Candidate acceptance journeys in `compat/clients/node/src/candidate-bulk*.ts`
  and the Python probe: `sf data import bulk` and `sf data export bulk`,
  JSforce `bulk2` load and query, simple-salesforce `bulk2` insert and query,
  a partial failure with results downloads, an abort, and a malformed file.
  The acceptance service starts `serve` with its default workers; one journey
  also runs `salescompel bulk worker` with `--bulk-workers=0` on `serve`.
- Limits and OpenAPI traffic tests extended.

### Task 1: observation (trial org)

Against the reference trial org, record wire traffic from the pinned clients
(`sf` 2.156.0, JSforce 3.11.0, simple-salesforce 1.12.9) and direct calls:

- the exact requests each client sends (multipart create, number of uploads,
  `resultPages`, polling, headers);
- job info fields and values in each state, list shapes, error codes and
  messages for bad state changes, unknown jobs, bad options;
- CSV result headers, value formats, empty and null cells, and where failed
  rows' errors appear;
- each malformed-file case: does the upload fail, the job fail, or the row
  fail;
- whether a second upload is allowed;
- who can see whose jobs.

Observed Salesforce behavior wins over this design wherever they differ
(my call, in line with the maintainer's "match Salesforce" rulings): the
builder follows the observation and records it as a decision, without coming
back to the maintainer, unless it would widen the plan's scope. Task 1 does
not change the trial org's settings or permissions; anything that would need
that (for example the hard delete permission) follows the public
documentation and is marked as not observed.

Record findings in `docs/compat/plan-32-bulk-api.md` (decisions D32-nn, gaps
G32-nn), with no org identifiers or record values.

## Follow-ups (recorded, not built)

- S3-compatible storage behind `bulkstore.Files` (maintainer, 2026-12-09).
- Bulk jobs setup page in the web app.
- Assignment rules for bulk loads.
- Enforcement of Bulk daily limits (Plan 48).
- An events publisher reading `sc_bulk.job_events`.

## Left to the builder

- Chunk size, page size, lease length and worker poll interval, within the
  rules above.
- The exact table columns and indexes.
- How the query worker gets past Plan 29's locator cap.
- File chunk size in `sc_bulk.files`.
- Generic upsert's internals (key lock, duplicate detection), within the
  rules in "Generic upsert". The REST and Composite switch-over is part of
  the plan, with their existing Account upsert tests kept green.

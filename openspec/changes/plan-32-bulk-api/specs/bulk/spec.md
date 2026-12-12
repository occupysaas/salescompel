# Bulk

## ADDED Requirements

### Requirement: Ingest job wire surface

SalesCompel SHALL serve, under `/services/data/vNN.N/jobs/` at every served API version, `POST /ingest` (create, `Open`; also `multipart/form-data` with parts `job` and `content`, returning `UploadComplete`), `PUT /ingest/{id}/batches` (one `text/csv` upload, `201`, chunked or with `Content-Length`), `PATCH /ingest/{id}` with `UploadComplete` or `Aborted`, `GET /ingest/{id}`, `GET /ingest`, `GET /ingest/{id}/successfulResults`, `failedResults` and `unprocessedrecords`, and `DELETE /ingest/{id}` (`204`). Job ids SHALL be 18 characters with the `750` key prefix. Job options SHALL be `object`, `operation`, `externalIdFieldName`, `contentType` (`CSV`), `columnDelimiter`, `lineEnding` and `assignmentRuleId` (accepted, ignored). Info bodies, error codes and messages SHALL be those recorded in `internal/platform/testdata/bulk`. A second upload on a job SHALL be `400 BULK_API_ERROR`. Results of an `Open` job SHALL be `204`.

#### Scenario: Second upload

- **WHEN** a client sends a second `PUT` to an `Open` job
- **THEN** the answer is `400` with `errorCode` `BULK_API_ERROR` and the first upload is kept.

### Requirement: Query job wire surface

SalesCompel SHALL serve `POST /query` (state `UploadComplete`), `GET /query/{id}`, `GET /query`, `GET /query/{id}/results?locator=&maxRecords=` with `Sforce-Locator` (`null` on the last page) and `Sforce-NumberOfRecords`, `PATCH /query/{id}` with `Aborted`, and `DELETE /query/{id}`, for `query` and `queryAll`. A query SHALL be parsed when the job is created; `COUNT()`, `GROUP BY` aggregates, child subqueries and `OFFSET` SHALL be refused with the recorded `400` messages. `resultPages` SHALL NOT be served.

#### Scenario: Child subquery

- **WHEN** a query job is created with `SELECT Id, (SELECT Id FROM Contacts) FROM Account`
- **THEN** the answer is `400 API_ERROR` "Aggregate Relationships not supported in Bulk V2 Query with CSV content type" and no job exists.

### Requirement: Storage

Job state, rows, events and files SHALL live in a schema `sc_bulk` with `tenant_id` first in every table and forced row-level security: `jobs`, `job_events` (append-only), `files` (chunked `bytea` by tenant, job, name and sequence) and `ingest_rows` (outcome, record id, created flag, error and the row's original bytes). Code SHALL reach files only through a `bulkstore.Files` interface whose Postgres implementation is the only one in this change.

#### Scenario: Tenant isolation

- **WHEN** tenant B asks for tenant A's job id
- **THEN** the answer is `404 NOT_FOUND` and no row of A is read.

### Requirement: Ingest processing

A worker SHALL parse the header with the job's delimiter and line ending and fail the job with the recorded `errorMessage`, attempting no row, on an unknown or duplicate field, a missing `Id` for `delete`, a wrong line ending, a BOM, an unreadable file or an unclosed quote. It SHALL then process rows in chunks, each chunk one transaction acting as the job's creator with one savepoint per row, writing the chunk's outcomes and counters in the same transaction. A row fault (wrong width, bad value, validation error) SHALL fail that row only with `CODE:message:fields --`. Abort SHALL be checked between chunks and keeps committed rows. Lock conflicts SHALL retry the chunk up to 10 times and count in `retries`. Result files SHALL follow the recorded formats: `sf__Id`, `sf__Created` or `sf__Error` first, uploaded header names unquoted, quoted cells, the job's delimiter and line ending. A bulk write SHALL use the same record-service operations as REST, so hooks, validation, sharing, field permissions and the recycle bin apply.

#### Scenario: Partial failure

- **WHEN** a three-row insert has one row without a required field
- **THEN** the job ends `JobComplete` with `numberRecordsProcessed` 3 and `numberRecordsFailed` 1, the failed file holds that row with `REQUIRED_FIELD_MISSING:Required fields are missing: [Name]:Name --`, and the other two rows are in the successful file.

#### Scenario: Crash mid-chunk

- **WHEN** a worker dies in the middle of a chunk
- **THEN** the chunk's records and outcomes are all absent and the next claim resumes at the first row without an outcome, with no row lost or repeated.

### Requirement: Generic upsert

The record service SHALL upsert by external ID on every record object, keyed by `Id`, a field marked External ID or unique, or an indexed standard lookup field. No match SHALL create, one match SHALL update, several SHALL fail with `DUPLICATE_EXTERNAL_ID` (REST `300` with record URLs). Concurrent upserts of one key SHALL be serialized by a key lock. REST `PATCH /sobjects/{Object}/{Field}/{value}` and Composite SHALL use it, and an update SHALL answer `200` with `created` false.

#### Scenario: Two matches

- **WHEN** two Contacts share an e-mail and an upsert is made on `Email`
- **THEN** REST answers `300` with a JSON array of both record URLs, and a bulk row fails `DUPLICATE_EXTERNAL_ID`.

### Requirement: Query processing

A worker SHALL run the SOQL through the same engine as REST `query` and `queryAll` as the job's creator, in one read-only `REPEATABLE READ` transaction, and write CSV pages of up to 50,000 rows into `sc_bulk.files` with the recorded header and value formats. Plan 29's locator cap SHALL NOT apply to query jobs. `maxRecords` SHALL split a stored page and the next locator SHALL point into it.

#### Scenario: Paging

- **WHEN** a job holds 48 rows and a client reads `maxRecords=10` and follows `Sforce-Locator`
- **THEN** it receives pages of 10, 10, 10, 10 and 8 rows, the last with `Sforce-Locator: null`.

### Requirement: Workers

`serve` SHALL start `--bulk-workers` workers (default 2, 0 disables) and `salescompel bulk worker [--workers N]` SHALL run the same loop. A worker SHALL claim the next `UploadComplete` job or an `InProgress` job whose lease expired with `FOR UPDATE SKIP LOCKED`, renew the lease after every chunk, rotate across tenants and prefer tenants with no job running. An expired-lease reclaim SHALL count as a retry and past 10 retries the job SHALL fail. Housekeeping, behind an advisory try-lock, SHALL abort `Open` jobs untouched for 24 hours and delete finished jobs with their files, rows and events 7 days after they finish. On SIGTERM `serve` SHALL stop claiming and let the current chunk commit.

#### Scenario: Crashed worker

- **WHEN** a worker dies and its lease expires
- **THEN** another worker claims the job and finishes it.

### Requirement: Job submitters other than HTTP

The HTTP handlers SHALL call a Go service in `internal/bulk` (create, upload, close, abort, status, results) so later plans can submit jobs without HTTP. Jobs SHALL carry an `options` JSONB column for per-job write options, with none defined beyond the wire ones.

#### Scenario: Service submission

- **WHEN** Go code creates, uploads and closes a job through the service
- **THEN** it runs exactly like one created over HTTP.

### Requirement: Job principal

A job SHALL store its creator as the request principal had it, a user id or a provisioned role. The worker SHALL rebuild that principal at claim time through the access resolution REST uses. A job whose user creator has been deactivated SHALL fail.

#### Scenario: Deactivated creator

- **WHEN** the creator is deactivated before a worker claims the job
- **THEN** the job ends `Failed` and no row is written.

### Requirement: Outbox

Every job state change (`Open`, `UploadComplete`, `InProgress`, `JobComplete`, `Failed`, `Aborted`, deleted) SHALL write a `sc_bulk.job_events` row in the same transaction, with a per-tenant monotonic sequence and a nullable `published_at`. Nothing SHALL read it in this change. Housekeeping SHALL remove events with their job.

#### Scenario: Rolled back change

- **WHEN** a state change transaction rolls back
- **THEN** no event row exists for it.

### Requirement: Limits

`/limits` SHALL report `DailyBulkV2QueryJobs` as the query jobs accepted in the last 24 hours, `DailyBulkApiBatches` as ingest batches (one per 10,000 rows of a closed job, minimum one) and `DailyBulkV2QueryFileStorageMB` as the stored query result size. The maxima SHALL be the tenant's; what happens to a job over them is in the Plan 48 change.

#### Scenario: Query job counted

- **WHEN** a query job is accepted and a second is refused for bad SOQL
- **THEN** `DailyBulkV2QueryJobs` `Remaining` falls by one.

### Requirement: Job access

Creating, reading, aborting and deleting a job SHALL need API Enabled. A user SHALL see only their own jobs unless they have View All Data or Modify All Data; another user's job SHALL answer `404 NOT_FOUND`. Row writes and query reads SHALL apply the creator's object, field and sharing access exactly as REST does. `hardDelete` SHALL need Modify All Data and otherwise be refused at create with `400 FEATURENOTENABLED`.

#### Scenario: Other user's job

- **WHEN** a user without View All Data reads a job created by another user
- **THEN** the answer is `404 NOT_FOUND`.

### Requirement: OpenAPI

`api/candidate-openapi.yaml` SHALL describe the jobs paths, `JobInfo`, `QueryJobInfo`, the list shapes and the CSV media types, kept in step with the traffic test.

#### Scenario: Traffic test

- **WHEN** the traffic test replays the recorded bulk requests
- **THEN** every request and response is described by the candidate OpenAPI document.

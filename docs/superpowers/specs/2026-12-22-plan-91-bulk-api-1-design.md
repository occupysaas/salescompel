# Plan 91 — Bulk API 1.0: design

Issue: [#187](https://github.com/occupysaas/salescompel/issues/187). Brief:
[plan-91-bulk-api-1.md](../../paths/plan-91-bulk-api-1.md). Task 1 source: the
public [Bulk API Developer Guide](https://resources.docs.salesforce.com/216/latest/en-us/sfdc/pdf/api_asynch.pdf)
(api_asynch.pdf, 119 pages), read under [CLEAN_ROOM.md](../../../CLEAN_ROOM.md).
No Salesforce session was available, so nothing is `observed`; the record
marks each decision `documented` or `assumed`.

## Problem

Bulk API 1.0 (`/services/async/{version}/`) is a gap (G32-16): Data Loader's
Bulk mode, Informatica, Jitterbit and older scripts use it. SalesCompel has
Bulk API 2.0 (`internal/bulk`, `/services/data/v65.0/jobs/...`) but refuses
`/services/async/`.

## Approach: a 1.0 facade over the 2.0 engine, no migration

A 1.0 job is a `sc_bulk.jobs` row marked in `options` JSON; each 1.0 batch is
a separate ordinary 2.0 job row that the existing worker runs. Nothing in the
schema changes.

- **Job row (the parent):** `options` holds
  `{"api":"1.0","v1":{"role":"job","concurrencyMode":"Serial|Parallel","closed":bool}}`.
  It stores the 1.0 operation (`insert`, `update`, `upsert`, `delete`,
  `hardDelete`, `query`, `queryall`), object, content type (CSV, XML, JSON),
  external ID field and assignment rule. It is never processed: it stays
  `Open` until it is Aborted or until it is closed and every batch is
  terminal, then becomes `JobComplete`. It does not consume a daily Bulk
  allowance.
- **Batch row (the child):** `options` holds
  `{"api":"1.0","v1":{"role":"batch","parent":"<job id>","seq":N,"hold":bool}}`,
  its id is a `751`-prefixed record id (the 1.0 batch id), and its kind,
  operation, object and creator mirror the parent. Its upload is the batch
  payload; ingest rows, query pages and result files come from the 2.0 engine.

Why this mapping:

- 1.0 batches are processed independently and can carry their own errors; the
  2.0 worker already has the chunking, retries, leases, row results, query
  paging and permissions.
- No migration: the `options` column, files and `ingest_rows` already hold
  everything a batch needs.

## Isolation between the two APIs

- 2.0 `Get`, `SetState`, `Delete`, `Upload`, result downloads and lists refuse
  or skip rows whose `options.api` is `1.0`; a 1.0 id answers 404 on 2.0 paths.
- 1.0 handlers use the unscoped loader, and 1.0 paths refuse 2.0 rows.
- **Decision:** 1.0 batches and jobs count toward the same daily Bulk limits
  (`DailyBulkApiBatches`, `DailyBulkV2QueryJobs`) because each batch is an
  ordinary 2.0 job, but 1.0 jobs don't appear in 2.0 job lists.

## Serial and parallel

Parallel (the 1.0 default): a batch becomes runnable as soon as it is
uploaded.

Serial: batch rows are created held (`v1.hold=true`); the worker's claim skips
held rows. A batch is promoted (hold cleared) when no sibling of the same
job is active, and the next held batch is promoted when one finishes. The
parent row lock serializes promotions, so two concurrent batch posts cannot
both promote.

## Wire contract (from the guide; not observed)

- Auth: `X-SFDC-Session` (the OAuth token), or `Authorization: Bearer`.
  Only `/services/async/65.0/` is served (ruling R3).
- Job: `POST /job` creates (XML or JSON jobInfo), `GET /job/{id}`, `POST
  /job/{id}` with `{"state":"Closed"}` or `{"state":"Aborted"}`.
- Batch: `POST /job/{id}/batch` (CSV, XML or JSON payload matching the job's
  content type), `GET /job/{id}/batch`, `GET /job/{id}/batch/{batchId}`,
  `GET .../{batchId}/request`, `GET .../{batchId}/result`,
  `GET .../{batchId}/result/{resultId}`.
- XML uses the namespace `http://www.force.com/2009/06/asyncapi/dataload`.
  Job and batch states, fields and the `numberBatches*` counters follow the
  guide's JobInfo and BatchInfo references.
- Response format: JSON when the job's content type is JSON, XML otherwise;
  bulk query result data is CSV for a CSV job. Ingest results are
  `"Id","Success","Created","Error"` (CSV), `<results>` (XML) or a result array
  (JSON). A query batch's `/result` is a `<result-list>` of result ids and
  each id returns one stored page.
- Batch payloads: CSV header plus rows; XML `<sObjects><sObject>...`;
  JSON array of objects. XML/JSON records are converted to the CSV the 2.0
  engine reads; nested relationship objects are sent as a JSON cell (gap).

## Decisions

| ID | Question | Decision | Status |
| --- | --- | --- | --- |
| D91-01 | How 1.0 jobs are stored | Parent and batch rows in `sc_bulk.jobs` marked in `options`; no migration | assumed (SalesCompel choice) |
| D91-02 | 1.0 jobs in 2.0 lists and limits | Hidden from 2.0 lists; batches count toward the same limits | assumed |
| D91-03 | Serial mode | Held batch rows promoted under the parent lock | assumed |
| D91-04 | Job state | Open/Closed/Aborted/Failed from the parent and its batches; a failed batch does not fail the job | documented (state list); assumed (aggregation) |
| D91-05 | Batch state | Queued, InProgress, Completed, Failed, Not Processed, from the child job's state | documented |
| D91-06 | Content types | CSV, XML and JSON; ZIP types refused | documented |
| D91-07 | API version | Only 65.0, like every route (R3) | SalesCompel choice |
| D91-08 | Delete job | DELETE of a terminal job (not in the guide) | extension |

## Gaps

Recorded in [docs/compat/plan-91-bulk-api-1.md](../../compat/plan-91-bulk-api-1.md):
no live observation, PK chunking, binary attachments/ZIP payloads, batch
retry and line-ending headers, assignment rules on non-Lead objects, 15 GB
query limit, and the 10,000-record batch cap's exact error.

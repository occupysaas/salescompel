# Plan 91 — Bulk API 1.0: observation and decisions

Status: 2026-12-22. Design in the
[spec](../superpowers/specs/2026-12-22-plan-91-bulk-api-1-design.md). Issue
[#187](https://github.com/occupysaas/salescompel/issues/187). Brief:
[plan-91-bulk-api-1.md](../paths/plan-91-bulk-api-1.md).

## Summary

No Salesforce session was available in this environment, so nothing here is
`observed`. Task 1 read the public
[Bulk API Developer Guide](https://resources.docs.salesforce.com/216/latest/en-us/sfdc/pdf/api_asynch.pdf)
(216, `api_asynch.pdf`, 119 pages) under
[CLEAN_ROOM.md](../../CLEAN_ROOM.md): job, batch, request, result and query
chapters, the JobInfo and BatchInfo references and the headers. The guide is
public documentation, not implementation code. Every claim below is
`documented` (from that guide) or `assumed` (a SalesCompel choice or an
inference), and each one is marked.

The 1.0 API is a facade over the 2.0 engine: a 1.0 job is a marked
`sc_bulk.jobs` row that is never processed, and each 1.0 batch is an ordinary
2.0 job row run by the existing worker. The schema, the worker and the 2.0
wire shapes do not change.

## Evidence

- Public guide, sections "Work with Jobs", "Work with Batches", "Bulk Query",
  "JobInfo", "BatchInfo" and "Headers" (read 2026-12-22). The local extraction
  is not committed.
- Related records: [Plan 32](plan-32-bulk-api.md) (Bulk API 2.0, G32-16 names
  this gap) and [Plan 76](plan-76-lead-assignment-rules.md) (assignment rules).

## Decisions

| ID | Question | Decision | Status |
| --- | --- | --- | --- |
| D91-01 | How 1.0 jobs are stored | A parent row and one ordinary job row per batch in `sc_bulk.jobs`, marked in `options` (`api: "1.0"`, `role: "job"` or `"batch"`, `parent`, `seq`, `hold`, `concurrencyMode`, `closed`); no migration | SalesCompel choice |
| D91-02 | 1.0 jobs in the 2.0 API and limits | Hidden from every 2.0 path (list, get, state, delete, upload, results: 404); batches count toward the same daily Bulk limits (each batch is a 2.0 job), the parent counts for nothing | SalesCompel choice |
| D91-03 | Serial mode | Batches are created held; the worker's claim skips held rows; under a per-parent advisory lock the oldest held batch is released when no sibling is active. The batch's sequence number is assigned and its row inserted under the parent's row lock, so concurrent adds are ordered and a Close cannot complete the job between its check and the insert | documented (Serial guarantees one at a time); assumed (mechanism) |
| D91-04 | Job state | `Open`, `Closed`, `Aborted`, `Failed` from the parent and its closed flag; a closed job with batches still running shows `Closed`; a job with failed batches is still `Closed` (batch errors are reported per batch) | documented (the state list); assumed (aggregation) |
| D91-05 | Batch state | `Queued` (held, Open, or unclaimed UploadComplete), `InProgress`, `Completed`, `Failed`, `Not Processed` (Aborted), from the batch row | documented |
| D91-06 | Content types | `CSV`, `XML` (the 1.0 default) and `JSON`; `ZIP_CSV`, `ZIP_JSON` and `ZIP_XML` (binary attachments) are refused | documented (types); assumed (refusal) |
| D91-07 | API version | Only `/services/async/65.0/`; other versions answer 404, like every route (R3) | SalesCompel choice |
| D91-08 | Delete job | `DELETE /job/{id}` on a terminal job deletes it and its batches; the guide has no delete job operation | extension |
| D91-09 | Batch ids | 18 characters with the guide's `751` prefix; child job ids otherwise | documented (prefix shape); SalesCompel choice |
| D91-10 | Response format | JSON when the job's content type is JSON; XML (`text/xml`) for CSV and XML jobs; result data (ingest records, query pages) in the job's content type | documented |
| D91-11 | Ingest results | CSV `"Id","Success","Created","Error"`, XML `<results><result>...`, JSON array; the row number is the result id | documented (CSV); assumed (XML/JSON details, row-number ids) |
| D91-12 | Query results | `/result` is a `<result-list>` of page numbers and `/result/{id}` one stored page; JSON is `{"result":[...]}` | documented (XML); assumed (JSON) |
| D91-13 | Authentication | `X-SFDC-Session` (or a Bearer token), same scopes, API-enabled check and request counting as REST; every refusal on a 1.0 path (authentication, API enabled, request limit, scope, throttle) answers as a 1.0 fault in XML (JSON when asked) | documented (the header); assumed (fault body) |
| D91-14 | Processing | Each batch runs on the 2.0 worker and record service: hooks, validation, sharing, field permissions and the recycle bin apply as the batch's creator | SalesCompel choice |
| D91-15 | Batch payload conversion | CSV is kept (its line ending is detected); XML `sObjects` and JSON arrays of objects become a CSV header of the field names in first-appearance order; nested relationship values become a JSON cell; an explicit null (XML `xsi:nil="true"`, JSON `null`) becomes `#N/A` so update and upsert clear the field, while an absent member stays empty | documented (formats); assumed (conversion) |
| D91-16 | Line endings | The 2.0 engine reads the payload's own line ending (LF or CRLF); `Sforce-Line-Ending` is not served | documented (the header); assumed (detection) |
| D91-17 | Batch size limit | A batch body is at most 10,000,000 bytes (the guide's character limit, counted in bytes); over it answers 413 `ExceededQuota` | documented (the limit); assumed (fault code) |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G91-01 | No live observation: every status code, the fault body and the batch-create status (201) are from the guide or assumed | a Developer Edition org and a session id (the guide's own examples, 2026-12-21 design noted the trial org expires 2027-01-03) |
| G91-02 | PK chunking (`Sforce-Enable-PKChunking`, the extra batches, the `Not Processed` original batch) is not served | a client that uses it; a later plan |
| G91-03 | Binary attachments and the ZIP content types are not served | a client that loads attachments in bulk |
| G91-04 | `Sforce-Disable-Batch-Retry` and `Sforce-Line-Ending` are not served; the line ending comes from the payload | a client that sets them |
| G91-05 | No job listing (`GET /job`): the guide does not document it | the real list shape |
| G91-06 | `spec` and the other job sub-resources of newer guides are not served | a client that uses them |
| G91-07 | Response compression and request `Content-Encoding: gzip` are not served | a client that sends or needs them |
| G91-08 | Nested relationship objects in XML/JSON payloads become a JSON cell instead of a relationship lookup | a mapping decision |
| G91-09 | Ingest results are addressed by row number, not by record id | a client that fetches results by id |
| G91-10 | XML and JSON query results are rendered from the stored CSV page; the guide shows CSV only | the XML/JSON query result samples |
| G91-11 | Assignment rules run only for Lead (G76-04), as in 2.0 | Case rules with roadmap item 14 |
| G91-12 | A batch payload is buffered in memory (bounded by the 10,000,000-byte 1.0 limit, D91-17) while XML/JSON is converted | a streaming converter |
| G91-13 | Only API version 65.0 answers (R3), so a client must pin it | platform-wide version routing |
| G91-14 | The exact refusal text for a batch over 10,000 records is SalesCompel's (`ExceededQuota`) | a real 10,001-record batch |
| G91-15 | The 1.0 error body (`error/exceptionCode/exceptionMessage`) is assumed from the client toolkit, not shown in the guide | an observed error response |
| G91-16 | A batch that fails to parse the CSV (for example an unclosed quote) fails the child job with the 2.0 `errorMessage`, so the batch reports `Failed` with that text | none needed; the text is the 2.0 one by design |

## Operator guide

- Bulk API 1.0 clients send `X-SFDC-Session: <access token>` and use
  `/services/async/65.0/`. OAuth Bearer tokens work on the same paths.
- 1.0 batches are processed by the normal Bulk workers (`serve
  --bulk-workers` or `salescompel bulk worker`); a serial job needs at least
  one worker.
- Held (serial) batches are released by the worker after each batch.
  Housekeeping aborts an Open 1.0 job only after 24 hours with no activity
  and no unfinished batches; a closed job, or one whose batches still run,
  is left alone.
- 1.0 jobs are not shown in Bulk API 2.0 job lists; the same daily limits
  apply to their batches.

## Follow-ups

PK chunking (G91-02), binary attachments (G91-03), the remaining headers
(G91-04), job listing (G91-05), and streaming conversion (G91-12).

## Test evidence

Go tests:

- `internal/bulk`: `TestV1ToCSV`, `TestV1ToCSVFaults`,
  `TestV1TooManyRecords` (no database); `TestV1JobAggregatesAndIsolation`,
  `TestV1BatchSeqIsUnique`, `TestV1SerialBatches`, `TestV1QueryBatch`,
  `TestV1BatchContentType`, `TestHousekeepKeepsV1JobsWithUnfinishedBatches`
  (with `TEST_DATABASE_URL` and `TEST_RECORDS_URL`).
- `internal/platform`: `TestV1JobAggregates`, `TestV1BatchState`,
  `TestV1SplitError`, `TestV1CSVToXMLAndJSON`, `TestV1FaultBody`,
  `TestV1BatchBodyLimit` (no database); `TestV1IngestJourney`,
  `TestV1XMLJobAndJSONJob`, `TestV1QueryJourney`, `TestV1AbortAndStates`,
  `TestV1Errors`, `TestV1RefusalsUseV1Faults`, `TestBulk1OpenAPI` (with a
  database, and Node for the traffic check).

The traffic check validates the 1.0 exchanges against the
`/services/async/65.0/` entries of `api/candidate-openapi.yaml`.

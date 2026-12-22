# Bulk API 1.0

## ADDED Requirements

### Requirement: Job wire surface

SalesCompel SHALL serve, under `/services/async/65.0/`, `POST /job` (create,
state `Open`, XML or JSON `jobInfo`), `GET /job/{id}`, `POST /job/{id}` with
`state` `Closed` or `Aborted`, and `DELETE /job/{id}` (an extension: a terminal
job and its batches). JobInfo SHALL carry `id`, `operation`, `object`,
`createdById`, `createdDate`, `systemModstamp`, `state`, `concurrencyMode`,
`contentType`, `numberBatchesQueued`, `numberBatchesInProgress`,
`numberBatchesCompleted`, `numberBatchesFailed`, `numberBatchesTotal`,
`numberRecordsProcessed`, `numberRetries`, `apiVersion`, `numberRecordsFailed`,
`totalProcessingTime`, `apiActiveProcessingTime` and `apexProcessingTime`, and
`externalIdFieldName` or `assignmentRuleId` when set. Operations SHALL be
`insert`, `update`, `upsert`, `delete`, `hardDelete`, `query` and `queryall`;
content types `CSV`, `XML` and `JSON`; concurrency `Parallel` (default) and
`Serial`. Job states SHALL be `Open`, `Closed`, `Aborted` and `Failed`.

#### Scenario: Create and close

- **WHEN** a client posts a jobInfo for an insert into Account and later posts `{"state":"Closed"}`
- **THEN** the answers are `200` with state `Open` and then `Closed`, and no more batches can be added.

### Requirement: Batch wire surface

`POST /job/{id}/batch` SHALL add a batch whose payload content type matches the job's (`text/csv`, `application/xml` or `application/json`) and answer its `batchInfo`: `id`, `jobId`, `state`, `createdDate`, `systemModstamp`, `numberRecordsProcessed`, `numberRecordsFailed`, `totalProcessingTime`, `apiActiveProcessingTime`, `apexProcessingTime` and `stateMessage` when failed. `GET /job/{id}/batch` SHALL list them in `batchInfoList` form. Batch states SHALL be `Queued`, `InProgress`, `Completed`, `Failed` and `Not Processed`. `GET .../request` SHALL return the payload as uploaded. A payload over 10 MB (10,000,000 characters, counted in bytes) or over 10,000 records SHALL be refused.

#### Scenario: Two batches

- **WHEN** two CSV batches are added to a parallel job and the job is closed
- **THEN** both batches run and each reports `Completed` with its own record counts.

### Requirement: Serial concurrency

In a `Serial` job a batch SHALL be processed only when no sibling batch is active, in the order the batches were added, and the next held batch SHALL be promoted when one finishes.

#### Scenario: Serial order

- **WHEN** three batches are added to a serial job
- **THEN** at most one is in progress at a time, in add order.

### Requirement: Results

For an ingest batch, `GET .../result` SHALL return one entry per attempted record in the job's content type: CSV `"Id","Success","Created","Error"`, XML `<results>`, or a JSON array; `GET .../result/{row}` SHALL return one entry. For a query batch, `GET .../result` SHALL return a `<result-list>` of result ids and each id SHALL return one stored result page as CSV, XML or JSON matching the job. A batch that has not finished SHALL be refused.

#### Scenario: Partial failure

- **WHEN** a two-row batch has one bad row
- **THEN** the result has one success row with its record id and one failure row with the 1.0 error text.

### Requirement: Authentication and isolation

Requests SHALL authenticate with `X-SFDC-Session` (or a Bearer token), with the same scopes, API-enabled check and request counting as the REST routes. 1.0 rows SHALL NOT appear in Bulk API 2.0 lists or be readable through 2.0 paths, and 2.0 rows SHALL NOT be readable through 1.0 paths. A 1.0 user SHALL see only their own jobs, as in 2.0.

#### Scenario: Hidden from 2.0

- **WHEN** a 1.0 job id is requested under `/services/data/v65.0/jobs/ingest/{id}`
- **THEN** the answer is `404 NOT_FOUND`.

### Requirement: Record processing

Batches SHALL run on the existing 2.0 worker and record service, so hooks, validation, sharing, field permissions and the recycle bin apply, and the creator's access limits each batch. XML and JSON payloads SHALL be converted to the CSV the engine reads. Query batches SHALL run the SOQL through the same engine as REST, for `query` and `queryall`.

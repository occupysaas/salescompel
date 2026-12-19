# Plan 32 — Bulk API 2.0: observation and decisions

Status: 2026-12-09. Merged to `main` in [#68](https://github.com/occupysaas/salescompel/pull/68)
after CI acceptance passed. Observation (Task 1), decisions, gaps and operator guide of
[Plan 32](../superpowers/plans/2026-12-09-plan-32-bulk-api.md); design in the
[spec](../superpowers/specs/2026-12-09-plan-32-bulk-api-design.md). Issue
[#22](https://github.com/occupysaas/salescompel/issues/22).

## Summary

The reference trial org (Base Edition, 15,000 daily API requests) was probed
on 2026-12-09 with direct REST calls (`sf api request rest`) and with the three
pinned clients. Every client request went through a local logging proxy, so
the request line, headers and bodies below are what was sent, not what a
client's logs say. Probe records were named `P32 Obs ...` (Accounts and
Contacts, e-mail addresses at `example.invalid`). About 1,300 requests were
made, plus 475 object describes to look for external-ID fields.

Clients and versions:

- `sf` 2.156.0: `data import bulk`, `data export bulk`, `data upsert bulk`,
  `data delete bulk`.
- JSforce 3.11.0 `bulk2`: `loadAndWaitForResults`, step-by-step
  `createJob`/`open`/`uploadData`/`close`/`poll`/`check`/result getters/
  `delete`, and `query`.
- simple-salesforce 1.12.9 `bulk2`: `insert`, `upsert`, `query`.

What the org could not show (all recorded as gaps, "not observed"):

- **Custom External ID fields.** A custom `External ID` text field was created
  through the Tooling API, but the creating admin cannot see it until
  field-level security is granted, and granting it is a permission change.
  The field was removed again (metadata destructive deploy). Upsert was
  observed on `Contact.Email`, an indexed `idLookup` standard field that the
  org accepts as an upsert key (D32-22), and on `Id` (G32-10).
- **hardDelete.** Refused at job creation for this user (D32-25).
- **Aborting a running job, Open-job expiry, 7-day retention, job visibility
  between users.** Jobs of up to 30 rows finish in a few seconds, so no abort
  caught a job `InProgress`; the org has one user with the permissions
  needed (G32-06 to G32-09).
- **Documentation.** The Salesforce developer pages answered 403 to the fetch
  tool; only web search summaries were readable. Those are marked `documented
  (search summary)` and carry a source in the Evidence section. Release notes
  since v65.0 could not be read, and no Bulk API 2.0 change since then was
  found. The observed traffic at v68.0 (the version `sf` uses by default) has
  the same shapes as at v65.0, except `apiVersion`.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The clients were run as black
boxes; no client source was read. No org id, instance host, username, user id,
record id, job id or token appears here or in the test data. Ids in the test
data are synthetic with the real shapes (job ids `7505g00000Ab...EAA`).
Raw logs stay outside the repository.

Status words: `observed` (seen on the wire 2026-12-09), `documented (search
summary)`, `assumed` (recalled or inferred).

## Observation (2026-12-09)

### What each client sends

Recorded in `clients.json`. In every case:

- The job is created with `POST /services/data/vNN.N/jobs/ingest`, JSON body,
  `Content-Type: application/json` (`sf`: `application/json; charset=utf-8`).
  No client uses a multipart create.
- Data is sent with **one** `PUT .../jobs/ingest/{id}/batches`,
  `Content-Type: text/csv` (simple-salesforce: `text/csv; charset=UTF-8`).
  `sf` and JSforce send the body with `Transfer-Encoding: chunked` and no
  `Content-Length`; simple-salesforce sends `Content-Length`. The response is
  `201` with an empty body.
- Then `PATCH .../jobs/ingest/{id}` with `{"state":"UploadComplete"}` (the
  response is the short job form, below), then repeated `GET .../jobs/ingest/{id}`
  until `JobComplete`/`Failed`/`Aborted`.
- Results are downloaded from `.../successfulResults`, `.../failedResults`,
  `.../unprocessedrecords`, with no trailing slash and no query string.
  `sf data import bulk` downloads them only when the job failed or had failed
  rows; `sf data upsert bulk` downloaded all three.
- `sf ... --json` output (observed against the candidate, 2026-12-09):
  `data import bulk` prints only `jobId`, `processedRecords`,
  `successfulRecords` and `failedRecords`; `data upsert bulk` and
  `data delete bulk` print `jobInfo` (the job info) and `records`;
  `data export bulk` prints `totalSize` and `filePath`.
- Query: `POST .../jobs/query` with `{"query":..., "operation":"query"}` plus
  `lineEnding` (`sf`) or `columnDelimiter` and `lineEnding` (simple-salesforce),
  poll `GET .../jobs/query/{id}`, then `GET .../jobs/query/{id}/results`.
  simple-salesforce adds `?maxRecords=N` and follows `Sforce-Locator` with
  `&locator=...` until it is `null`. `sf` and JSforce send no query string.
  **No client calls `resultPages`.**
- `sf` takes the org's newest API version (v68.0) unless `--api-version` is
  given, and issues `GET /services/data/v68.0` before downloading results.
  JSforce and simple-salesforce used the version set by the probe (v65.0).
  SalesCompel therefore has to serve the Bulk paths at every version it
  serves, including v68.0.
- `sf` sends `Sforce-Call-Options: client=sfdx toolbelt:`. The other two send
  none. All accept `gzip`; the server gzips JSON info bodies and results when
  asked.

### Job info: fields in each state

Ingest (`ingest-create.json`, `ingest-info-open.json`,
`ingest-info-complete.json`). Status: observed.

| Where | Fields |
| --- | --- |
| `POST` create response (`200`, state `Open`) | `id`, `operation`, `object`, `createdById`, `createdDate`, `systemModstamp`, `state`, [`externalIdFieldName` when set], `concurrencyMode` (`Parallel`), `contentType` (`CSV`), `apiVersion` (number, `65.0`), `contentUrl` (`services/data/v65.0/jobs/ingest/{id}/batches`, no leading slash), `lineEnding`, `columnDelimiter` |
| `PATCH` response (`UploadComplete`, `Aborted`) | `id`, `operation`, `object`, `createdById`, `createdDate`, `systemModstamp`, `state`, [`externalIdFieldName`], `concurrencyMode`, `contentType`, `apiVersion`. No `lineEnding`, `columnDelimiter`, counts or `contentUrl`. |
| `GET` while `Open`, before any upload | the create fields plus `jobType` (`V2Ingest`), `retries` 0, `totalProcessingTime` 0, `apiActiveProcessingTime` 0, `apexProcessingTime` 0, `isPkChunkingSupported` false. No `numberRecords*`. |
| `GET` while `Open`, after the upload | the same plus `numberRecordsProcessed` 0 and `numberRecordsFailed` 0 |
| `GET` `InProgress` | `id`, `operation`, `object`, `createdById`, `createdDate`, `systemModstamp`, `state`, [`externalIdFieldName`], `concurrencyMode`, `contentType`, `apiVersion`, `jobType`, `lineEnding`, `columnDelimiter`, `numberRecordsProcessed`, `numberRecordsFailed`, `retries`, `totalProcessingTime`, `apiActiveProcessingTime`, `apexProcessingTime`, `isPkChunkingSupported`. No `contentUrl`. |
| `GET` `JobComplete` | the same with real counts and times (`totalProcessingTime` about 200 ms for 3 rows) |
| `GET` `Failed` | the same as `JobComplete` with `state` `Failed`, `errorMessage` (for example `InvalidBatch : Field name not found : Bogus__c`) and both counts 0 |
| `GET` `Aborted` | the same with `Aborted`; counts 0 for a job aborted while `Open` |

`state` moves `Open` -> `UploadComplete` -> `InProgress` -> `JobComplete` or
`Failed`. `UploadComplete` is visible for under a second: the first `GET`
after the close already said `InProgress` in every run. The error code and
message text for `errorMessage` fields have no `errorCode`.
`apiVersion` is a JSON number (`65.0`, `68.0`).

Query (`query-create.json`, `query-info-complete.json`): create answers
`200` with state `UploadComplete` and `id`, `operation`, `object`,
`createdById`, `createdDate`, `systemModstamp`, `state`, `concurrencyMode`,
`contentType`, `apiVersion`, `lineEnding`, `columnDelimiter`; there is no
`query` echo. `GET` adds `jobType` (`V2Query`), `numberRecordsProcessed`,
`retries`, `totalProcessingTime` and `isPkChunkingSupported`; there are no
`numberRecordsFailed`, `apiActiveProcessingTime` or `apexProcessingTime`. A
query job went `UploadComplete` -> `InProgress` -> `JobComplete` in about a
second (`sf` saw `InProgress` once). `isPkChunkingSupported` was `true` for
some objects/queries (Contact, empty result, queryAll) and `false` for others
(Account with `Owner.Name`), with no visible rule (D32-29). The object of a
query job is the `FROM` object. `queryAll` jobs have `operation` `queryAll`.

### Lists

`ingest-list.json`, `query-list.json`. Status: observed.

- `GET .../jobs/ingest` -> `{"done":true,"records":[...]}` and **no**
  `nextRecordsUrl` key when no filter is given; with `jobType=V2Ingest` or
  `isPkChunkingEnabled=false` it is `{"done":true,"nextRecordsUrl":null,"records":[...]}`.
  `GET .../jobs/query` always has `nextRecordsUrl: null`. Filters
  `isPkChunkingEnabled=true` and `jobType=Classic` return an empty list.
  `queryLocator=zzz` -> `400 INVALID_QUERY_VALUE`. A real `nextRecordsUrl`
  was not seen (51 ingest jobs, one page).
- A list item has `id`, `operation`, `object`, `createdById`, `createdDate`,
  `systemModstamp`, `state`, [`externalIdFieldName`], `concurrencyMode`,
  `contentType`, `apiVersion`, `jobType`, `lineEnding`, `columnDelimiter`. No
  counts, times or `retries`. Order is not by creation time.

### Uploads

- A second `PUT` on an `Open` job is refused `400 BULK_API_ERROR` ("Found
  multiple contents for job: <id15>, please 'Close' / 'Abort' / 'Delete' the
  current Job then create a new Job and make sure you only do 'PUT' once on a
  given Job."). The first upload stays. Status: observed (`errors.json`
  `second-upload`).
- A `PUT` whose `Content-Type` is not `text/csv` (`application/json`,
  `application/xml`, `text/plain`) -> `409 BULK_API_ERROR`.
- A `PUT` after the close -> `400 BULK_API_ERROR`, "Failed to create batch,
  since the Job is not Open. Current job state is 'InProgress'" (or
  `'JobComplete'`).
- Closing a job with no upload -> `400 INVALIDJOB` ("Could not find content
  for job: <id15>, try doing 'PUT' ..."); the job stays `Open`.
- Multipart create: `POST .../jobs/ingest` with `multipart/form-data` parts
  `job` (JSON) and `content` (`text/csv`) was accepted: `200`, job returned
  already `UploadComplete`, and it ran to `JobComplete`. No pinned client
  uses it. Status: observed (`ingest-create.json`, variant `multipart`).
- Results of an `Open` job: `204` with no body for all three files.

### Job management errors

`errors.json` holds one entry per case, with the request. The notable ones:

- Unknown job, malformed id, deleted job, any verb or sub-resource:
  `404 NOT_FOUND "The requested resource does not exist"`. Query jobs too.
- `PATCH` state errors: from `Open` to `JobComplete`/`InProgress`/`Failed`/`Open`:
  `400 INVALIDJOBSTATE "Job State cannot be update to 'JobComplete"` (the
  closing quote is missing, reproduced); closing a closed job:
  `400 CLIENTINPUTERROR "You can only update 'Open' jobs to have
  'UploadComplete' status."`; an unknown state name `400 API_ERROR "Value does
  not match expected type at [line:1, column:2]"`; aborting a completed job
  `400 INVALIDJOBSTATE "Aborting already Completed Job not allowed"`
  (ingest and query); `{}` -> `400 INVALIDJOB "Job state not specified"`;
  an unknown property -> `400 API_ERROR 'Unrecognized field "foo" at
  [line:1, column:30]'`.
- Abort of an `Open` job: `200`, state `Aborted`. `DELETE` of an `Open` job:
  `400 API_ERROR "Error encountered when deleting the job because the job is not
  terminated"`. `DELETE` of an aborted or finished job: `204`, no body, no
  content type; the job and its results then answer `404`.
- Job options: bad `columnDelimiter` or `lineEnding` (any case difference
  too): `400 API_ERROR "Value does not match expected type at [line:1,
  column:44]"` (the column is the position in the request body); bad or
  differently cased `operation`: `400 API_ERROR "Invalid value: 'merge'
  supplied for property: 'operation'"`; missing `operation`/`object`: `400
  INVALIDJOB "InvalidJob : Operation not specified"` / `"... Object not
  specified"`; unknown object: `400 INVALIDJOB "InvalidJob : Unable to find
  object: Nope__c"`; a non-writable object: `"InvalidJob : No create access for
  object:AccountHistory"`; `contentType` `JSON`: `400 UNSUPPORTEDCONTENTTYPE
  "UnsupportedContentType : JSON is not a valid Content-Type"`; upsert
  without a field: `INVALIDJOB "InvalidJob : External ID was blank for
  Contact. An External ID must be specified for upsert."`; a field that does
  not exist: `"... Field name provided, Nope__c does not match an External ID
  for Contact"`; an existing field that is not a key: `"... LastName does not
  match an External ID, Salesforce Id, or indexed field for Contact"`; an
  unknown JSON property (`foo`): `400 API_ERROR 'Unrecognized field "foo" at
  [line:1, column:54]'`; invalid JSON: `400 API_ERROR "Unrecognized token
  'not': was expecting ..."`; a request `Content-Type` of `text/plain`: `400
  API_ERROR "MediaType of 'text/plain' is not supported by this resource"`.
- The object name is case-insensitive (`account` was accepted and shown as
  `Account`). `externalIdFieldName` on an `insert` job was accepted and
  ignored. An invalid `assignmentRuleId` is validated: `400 INVALIDJOB
  "InvalidJob : Invalid assignment rule id: ..."`.
- `hardDelete`: `400 FEATURENOTENABLED "FeatureNotEnabled : hardDelete
  operation requires special user profile permission, please contact your
  system administrator"`.
- Upload over the limit: not sent (D32-13).

### Result files

`results-success.csv`, `results-failed.csv`, `results-unprocessed.csv`,
`results-values.csv`. Status: observed.

- `Content-Type: text/csv; charset=UTF-8`, chunked, gzip when asked. The file
  uses the job's `columnDelimiter` and `lineEnding` (a `PIPE` job gives pipe
  separated results; a `CRLF` job gives `\r\n`).
- `successfulResults` header: `"sf__Id","sf__Created",` then the uploaded
  header names **unquoted and in the uploaded order**: `"sf__Id","sf__Created",Name,Description`.
  Every data cell is quoted, empty cells are `""`: `"0015g00000Ab..EAA","true","P32 Obs C1","x"`.
  `sf__Created` is `"true"` for an insert or an upsert that created, `"false"` for update,
  delete and an upsert that updated. For update and delete `sf__Id` is the
  record id and the `Id` column repeats it.
- Cells echo the value after conversion, not the uploaded text: `1e3` came
  back as `"1000.0"`, and the `#N/A` null marker came back as `""`. Strings
  keep embedded commas, quotes (doubled) and newlines inside quotes; non-ASCII
  text is returned as UTF-8.
- `failedResults` header: `"sf__Id","sf__Error",` then the uploaded columns.
  `sf__Id` is `""`. `sf__Error` is `<ERROR_CODE>:<message>:<field names> --`
  when a field is involved (`REQUIRED_FIELD_MISSING:Required fields are
  missing: [Name]:Name --`) and `<ERROR_CODE>:<message>:--` when none is
  (`MISSING_ARGUMENT:Id not specified in an update call:--`). The row's
  uploaded cells follow, quoted. A row that failed because its width did not
  match the header comes back with **empty** cells.
- Rows in `failedResults` were not in upload order (four contact rows; the
  failing ones came back as rows 3, 2, 4). Row order inside either file is
  unspecified (D32-30).
- `unprocessedrecords` header is the uploaded header row **as uploaded**
  (no `sf__` columns, no quoting added); rows are the uploaded rows of the
  rows never attempted, verbatim. For a job that failed before processing it
  is the whole upload, header included. For a completed job it is the
  header only.
- A job that failed on the header: `successfulResults` and `failedResults`
  are the header line only (`"sf__Id","sf__Created",Name,Bogus__c`).
- Error code and message texts seen on rows: `REQUIRED_FIELD_MISSING`,
  `MISSING_ARGUMENT`, `MALFORMED_ID` ("Account ID: id value of incorrect type:
  <value>:Id --"), `INVALID_FIELD` (for a bad date, "Failed to deserialize
  field at col 2. Due to, '1/2/1990' is not a valid value for the type
  xsd:date:Birthdate --"; for a bad boolean, "... 'yes' is not valid for type
  xsd:boolean, should be '0', '1', 'true' or 'false':HasOptedOutOfEmail --"; the
  `col` number is not the column's position), `INVALID_EMAIL_ADDRESS`
  ("Email: invalid email address: bad-email:Email --"),
  `INVALID_FIELD_FOR_INSERT_UPDATE` (a read-only or formula field, same text as
  REST), `DUPLICATE_EXTERNAL_ID` ("Email: more than one record found for
  external id field: [id1, id2]:Email --"), `DUPLICATE_VALUE` ("Duplicate
  external id specified: <value>:Email --", on **both** rows when one file
  holds the same key twice), and for a relationship column
  `INVALID_FIELD:Foreign key external ID: <value> not found for field Email in
  entity Contact:--` or `INVALID_FIELD:Field name provided, Name is not an
  External ID or indexed field for Account:--`.

### Malformed uploads

`malformed.json` has the stage and the results for 22 cases. `stage` is
`upload` when the `PUT`/`PATCH` is refused (none was), `job` when the job ends
`Failed` with an `errorMessage` and no row attempted, `row` when the job ends
`JobComplete` with failed rows, `none` when the file was fine.

| Case | Stage | Observed |
| --- | --- | --- |
| unknown header | job | `Failed`, `InvalidBatch : Field name not found : Bogus__c` |
| duplicate header | job | `InvalidBatch : Duplicate field 'Name' found at col: 1` |
| update without `Id` | row | `JobComplete`, the row fails `MISSING_ARGUMENT:Id not specified in an update call:--` |
| delete with a non-`Id` column | job | `InvalidBatch : The 'delete' batch must contain only ids` |
| CRLF file, job `LF` (and the reverse) | job | `ClientInputError : LineEnding is invalid on user data. Current LineEnding setting is LF` (`... CRLF`); the results files are empty (0 bytes), and `unprocessedrecords` answers `500 UNKNOWN_EXCEPTION` with an ErrorId |
| row shorter than the header | row | `INVALID_FIELD:Number of fields in header is different from the row. header = 2 row = 1:--`; other rows load |
| row longer than the header | row | same text with `row = 3` |
| unclosed quote | job | `InvalidBatch : Failed to parse CSV. EOF reached before closing an opened quote`; no row loaded |
| UTF-8 BOM | job | `InvalidBatch : Field name not found : <BOM>Name` (the BOM is part of the name) |
| field over 131,072 characters, row over 400,000 characters or 5,000 fields, header over 32,000 characters (Plan 48, D48-19) | job | SalesCompel's own text, for example `InvalidBatch : Row 3 has a field with more than 131072 characters`; not observed |
| header only | none | `JobComplete`, 0 processed |
| empty body | none | `JobComplete`, 0 processed; the success and failed files are empty, `unprocessedrecords` is a single newline |
| wrong delimiter | job | `Field name not found : Name|Description` |
| blank line between rows | none | skipped |
| no final newline | none | last row loaded |
| read-only (`CreatedDate`) or formula field | row | `INVALID_FIELD_FOR_INSERT_UPDATE` |
| unknown relationship key | row | `INVALID_FIELD:Field name provided, Name is not an External ID or indexed field for Account:--` |
| upsert without the key column | row | `MISSING_ARGUMENT:Email not specified:--` |
| same external id twice | row | both rows `DUPLICATE_VALUE` |
| `CRLF` file in a `CRLF` job | none | works; results use `\r\n` |
| `PIPE` file in a `PIPE` job | none | works |

The BOM case's `unprocessedrecords` showed an extra stray `n` line between the
header and the first row; the body is kept as observed in `malformed.json`
(not reproduced, D32-18).

### Query results

`query-results.csv`, `query-results-contact.csv`, `query-paging.json`.
Status: observed.

- `GET .../results` -> `200`, `Content-Type: text/csv`, headers
  `Sforce-NumberOfRecords` and `Sforce-Locator` (`null` on the last page).
  `Sforce-Limit-Info` is present. The path also answers with a trailing
  slash.
- Header names and every cell are quoted: `"Id","Name"`. Columns are in the
  `SELECT` order with the names as written, relationship columns as
  `Owner.Name`. A null is `""`. Booleans `"false"`/`"true"`, integers `"42"`,
  currency/double `"1000.0"`, `"-5.25"`, dates `"1990-02-03"`, date-times
  `"2026-12-09T08:37:55.000Z"` (milliseconds, `Z`). Multi-line text keeps its
  newline inside the quotes. An empty result is the header row only, with
  `Sforce-NumberOfRecords: 0`.
- `maxRecords=10` returned 10 rows, `Sforce-Locator` an opaque base64 string
  (it decodes to `<offset>:<internal locator>`); passing it back (with
  `maxRecords`) returned the next 10. Without `maxRecords` the page held all
  rows (48 here). A bad locator: `400 INVALID_QUERY_VALUE "Query parameter
  'locator' has invalid value: zzzz"`; `maxRecords=0`: `400
  INVALID_QUERY_VALUE "'maxRecords' needs to be greater than 0 but was <0>"`.
- `GET .../resultPages` exists and returns `{"done":true,"nextRecordsUrl":null,
  "resultPages":[{"resultUrl":"/services/data/v65.0/jobs/query/{id}/results?locator=..."}]}`.
  No pinned client calls it.
- `queryAll` includes deleted rows (`IsDeleted`), `query` does not.
- Refused at creation (`400`): `COUNT()` ("COUNT not supported in Bulk Query"),
  aggregate functions with `GROUP BY` ("Aggregate Relationships not supported
  in Bulk Query"), child subqueries ("Aggregate Relationships not supported in
  Bulk V2 Query with CSV content type"), `OFFSET` ("SOQL OFFSET clause is
  not supported in Bulk Query"). Parse errors: `400 INVALIDJOB "Query parsing
  error: unexpected token: 'SELEC'"`; unknown field/object: `400 API_ERROR`
  with the REST `MALFORMED_QUERY` text (row, column, caret). An operation other
  than `query`/`queryAll`: `400 INVALIDOPERATION "insert is not a supported
  operation"`; no query: `400 INVALIDJOB "'query' not specified"`.
- Abort of a completed query job `400 INVALIDJOBSTATE`; results of an aborted or
  completed job stay readable; `DELETE` -> `204`, then `404`.

### REST upsert

`upsert-multiple-match.json`, `upsert-bad-field.json`, observed on
`Contact/Email` (see Summary). Status: observed.

- No match: `201`, `{"id":..,"success":true,"errors":[],"created":true}` and a
  `Location` header. One match: `200` (not `204`), the same body with
  `"created":false`. Two matches: `300` with a JSON array of **record URLs**
  (`/services/data/v65.0/sobjects/Contact/<id>`).
- A key field that does not exist, or exists but is not a key field
  (`Phone`, `LastName`): `404 NOT_FOUND "Provided external ID field does not
  exist or is not accessible: <name>"`. The key field also in the body:
  `400 INVALID_FIELD "The Email field should not be specified in the sobject
  data."`. A malformed value on the `Id` key: `400 MALFORMED_ID "Id in upsert is
  not valid"`.
- A duplicate rule blocked creating the second contact with the same e-mail
  (`400 DUPLICATES_DETECTED`); `Sforce-Duplicate-Rule-Header: allowSave=true`
  allowed it. SalesCompel has no duplicate rules.
- Bulk upsert on `Email`: updates the match (`sf__Created` false), creates
  without a match, fails a multi-match row with `DUPLICATE_EXTERNAL_ID`. On
  `Id`: an `Id` that exists updates; an empty `Id` creates.

### Limits

`GET /limits` before and after the probes. Status: observed.

- `DailyBulkV2QueryJobs`: `Max` 10,000; 13 query jobs created (accepted
  creations only), `Remaining` fell by exactly 13. Rejected creations did not
  count.
- `DailyBulkApiBatches`: `Max` 15,000; 49 ingest jobs were closed with an
  upload (47 logged and 2 earlier `sf` runs) and `Remaining` fell by 45. Every
  job had under 10,000 rows. The 4 missing are not explained by job outcome
  (failed, empty and header-only jobs do not line up with the gap).
  The documented rule is one batch per 10,000 records processed (D32-27).
- `DailyBulkV2QueryFileStorageMB`: `Max` 976,562, `Remaining` unchanged by
  small result files.

### Visibility and deletion

All probes ran as one user, who created every job in the list (the query list also
held earlier jobs from 2026-12-08, created by the same user). Whether other users' jobs are listed or
readable was not observed (G32-08). Deleting probe records through REST
`composite/sobjects` worked; `hardDelete` is refused, so the probe records sit
in the org's Recycle Bin until the 15-day purge (about 2026-12-24). Probe job
records were left to expire (retention is 7 days). The probe custom field was
deleted and sits in the deleted-fields list for 15 days.

## Decisions

| ID | Question | Decision | Status |
| --- | --- | --- | --- |
| D32-01 | Multipart create | Accept `multipart/form-data` on `POST /jobs/ingest` (parts `job` JSON and `content` `text/csv`): create, store the upload and return the job `UploadComplete`. Lowest priority; no pinned client needs it | observed |
| D32-02 | More than one upload | No: a second `PUT` on a job is `400 BULK_API_ERROR` with the observed text; the first upload stays. The spec's "settled by Task 1" is settled | observed |
| D32-03 | `resultPages` | Not built: no pinned client calls it. Shape recorded for a later plan | observed (no client use) |
| D32-04 | Aggregates and subqueries in query jobs | Refused at creation with the observed messages (`COUNT()`, `GROUP BY` aggregates, child subqueries, `OFFSET`). The spec said "aggregates follow Task 1": they are refused | observed |
| D32-05 | Who sees whose jobs | A user sees and changes only the jobs they created. A user with View All Data or Modify All Data sees all (assumed; single-user org). `404 NOT_FOUND` for a job the user may not see | assumed |
| D32-06 | Job info shapes | Exactly the field sets in "Job info", per state and per call (create, PATCH, GET, list). Counters and times are numbers; `apiVersion` a number | observed |
| D32-07 | State timing | The first poll after `UploadComplete` may already say `InProgress`; both orders are legal for clients. `UploadComplete` is returned by the close and by a query job's create | observed |
| D32-08 | List shape | `{"done":true,"records":[...]}`; `nextRecordsUrl` key omitted for an unfiltered ingest list and `null` when a filter is given or for query jobs. Filters `jobType`, `isPkChunkingEnabled`; bad `queryLocator` -> `400 INVALID_QUERY_VALUE`. The record is the list item shape above | observed |
| D32-09 | Upload accepts | One `PUT` per job, `text/csv` (any charset parameter), chunked or with `Content-Length`; other content types `409` | observed |
| D32-10 | Results of an `Open` job | `204`, no body | observed |
| D32-11 | Result file format | `sf__Id`/`sf__Created` or `sf__Id`/`sf__Error` first, uploaded header names unquoted, all data cells quoted, job delimiter and line ending, `sf__Error` as `CODE:message:fields --` | observed |
| D32-12 | Echoed values | Success rows echo converted values (`1e3` -> `1000.0`, `#N/A` -> empty); failed rows echo the uploaded text, except a width mismatch, which echoes empty cells | observed |
| D32-13 | Upload too large | A body over 100 MB (the documented ceiling is 150 MB of base64 content) is refused `413` with `errorCode` `BULK_API_ERROR` and a message naming the limit. Salesforce's exact status and text were not seen | documented (search summary); status and text assumed |
| D32-14 | Header faults | Job `Failed`, `errorMessage` as in "Malformed uploads", no row attempted, `numberRecordsProcessed` 0; success and failed files hold only the header; `unprocessedrecords` the whole upload | observed |
| D32-15 | Row faults | Width mismatch fails that row only with the observed text; other rows load | observed |
| D32-16 | Unclosed quote | The job fails with the observed message; no row is attempted | observed |
| D32-17 | Wrong line ending | The job fails; the success and failed files are empty. `unprocessedrecords` returns `200` with the upload, not Salesforce's `500 UNKNOWN_EXCEPTION` | observed; the 500 is not copied |
| D32-18 | BOM | Not stripped: the first header is `<BOM>Name` and the job fails `Field name not found`. The stray `n` line in Salesforce's unprocessed body is not reproduced | observed |
| D32-19 | Empty and header-only | Both `JobComplete` with 0 processed; header-only keeps the header lines in the result files, an empty body makes the success and failed files empty and `unprocessedrecords` one newline | observed |
| D32-20 | Blank lines, final newline | Blank lines are skipped; a missing final newline is fine | observed |
| D32-21 | Job option errors | Codes and messages as in "Job management errors" (`errors.json`), including the typo-ed `INVALIDJOBSTATE` text without a closing quote | observed |
| D32-22 | Upsert keys | `Id`, a field marked External ID or unique, and an indexed standard `idLookup` field (observed on `Contact.Email`). A field that is none of these: `INVALIDJOB` "does not match an External ID, Salesforce Id, or indexed field". Blank key on an `Id` upsert creates | observed |
| D32-23 | REST upsert | Update is `200` with the `created:false` body and a `Location` header; create `201`; several matches `300` with record URLs; messages as in `upsert-bad-field.json`. Task 2 moves the REST and Composite upsert to this observed shape for every object, keeping the existing Account upsert tests green | observed |
| D32-24 | Duplicate external id in a file | Every row carrying the repeated key fails `DUPLICATE_VALUE` | observed |
| D32-25 | `hardDelete` | A user without Modify All Data gets `400 FEATURENOTENABLED` at create. A user with it may run it (SalesCompel has no separate permission, spec). Whether a permitted run works was not observed | observed (refusal); assumed (permitted) |
| D32-26 | Query CSV | All header names and cells quoted, `SELECT` order, `Rel.Field` columns, null empty, ISO date-times with milliseconds and `Z`, doubles as `1000.0`, header-only when empty, `Sforce-Locator` `null` on the last page, `Sforce-NumberOfRecords` | observed |
| D32-27 | `DailyBulkApiBatches` | One batch per 10,000 rows of a job that was closed with an upload, rounded up, minimum 1; a job that failed before processing counts 1 too (the org's 4-batch gap is unexplained). `DailyBulkV2QueryJobs`: one per accepted query job. Plan 32 only reported them; Plan 48 enforces both when a job is created ([D48-25](plan-48-security-review.md#decisions)) | observed (query); documented (search summary) for 10,000 per batch |
| D32-28 | Locators | The locator is opaque base64; with `maxRecords` the next call must pass it back. A bad one `400 INVALID_QUERY_VALUE`. `maxRecords` below 1 `400` | observed |
| D32-29 | `isPkChunkingSupported` | Always `false` (Salesforce varies it without a visible rule; clients ignore it) | observed (variable); choice |
| D32-30 | Result row order | Rows in upload order. Salesforce's failed-row order was not stable; tests must not depend on it | observed |
| D32-31 | Version coverage | Salesforce answers the Bulk routes at every served API version, including v68.0 which `sf` uses by default (observed). SalesCompel serves them under v65.0 only, like every other route (ruling R3), so `sf` must pin `--api-version 65.0` (G32-28) | observed (Salesforce); SalesCompel choice (R3) |
| D32-32 | Delete | `204` with no body for a finished or aborted job; `400 API_ERROR` for an `Open`, `UploadComplete` or `InProgress` job (assumed for the last two) | observed (`Open`) |
| D32-33 | Abort | Allowed on `Open`, `UploadComplete`, `InProgress`; a completed job `400 INVALIDJOBSTATE`. Rows already committed stay (documented behavior, not observed) | observed (`Open`, completed) |
| D32-34 | Retention | Jobs and files removed 7 days after they finish (the spec; the documented figure) | documented (search summary) |
| D32-35 | Open-job expiry | An `Open` job untouched for 24 hours is aborted (the spec's choice; documented as the maximum open time) | documented (search summary) |
| D32-36 | Error ids | `UNKNOWN_EXCEPTION` bodies carry an ErrorId in Salesforce; SalesCompel does not produce them for these cases | observed |
| D32-37 | Upsert keys | `Id`, an External ID field or a Unique field only. SalesCompel has no `idLookup` flag, so indexed standard fields such as `Contact.Email` are not keys (G32-22). A request that names another field is refused `INVALIDJOB` | SalesCompel choice |
| D32-38 | Marking fields External ID or Unique | A custom field can be External ID or Unique through a deploy (`<externalId>`, `<unique>`) or `salescompel schema field --external-id` / `--unique`. Unique is allowed on Text, Number and Email; External ID on those and Auto Number. Neither flag can change on an existing field | SalesCompel choice |
| D32-39 | Unknown `Id` upsert key | A well-formed `Id` that matches no record answers `404 NOT_FOUND` | not observed |
| D32-40 | Upsert allOrNone and duplicates | A multiple-match `300` in Composite does not halt `allOrNone`; Collections answer `DUPLICATE_EXTERNAL_ID` for a repeated key | not observed |
| D32-41 | Role-token creator | A job created with a role token shows `createdById: null`. Go-level job submitters (a future Plan 45) must check API Enabled themselves; the service does not | SalesCompel choice |
| D32-42 | SalesCompel's own texts | The inactive-creator failure message, `UNABLE_TO_LOCK_ROW` for a row that stays locked after retries, the blank-`Id` delete message, the retry-limit text `InternalServerError : Retried more than 10 times`, and `InternalServerError : The job failed because of an internal error` for a job whose run hit an internal fault (a panic; the job fails at once instead of being retried) | SalesCompel choice; not observed |
| D32-43 | Query job result errors | Results of an unfinished query job answer `400 INVALIDJOBSTATE`; a non-numeric `maxRecords` answers `400 INVALID_QUERY_VALUE`. A `Failed` query job with no pages answers `200` with an empty body | not observed |
| D32-44 | Compound fields in query jobs | Written as a JSON cell. Salesforce refuses compound fields in Bulk query (G32-23) | SalesCompel choice |
| D32-45 | Batch window | `DailyBulkApiBatches` uses the job's last-change time as its window, and deleted jobs stop counting. Since Plan 48 the same counts decide whether a new job is refused (D48-25) | SalesCompel choice |
| D32-46 | Workers | `serve --bulk-workers=N` (default 2, `0` off) runs workers on their own database pool of 2N+2 connections. `salescompel bulk worker [--workers N]` uses the same `DATABASE_URL`, and the same `SALESCOMPEL_SMTP_*` variables for flows that send email. A lease lasts 2 minutes on the app clock, so clocks must be in sync across hosts. Each claim carries a random token that fences every write. A running job renews its lease every 40 seconds (a third of the lease) on a timer as well as between chunks. A job is reclaimed at most 10 times, then fails | SalesCompel choice |
| D32-47 | Housekeeping | Aborts `Open` jobs after 24 hours and deletes finished jobs after 7 days, with no Deleted event | SalesCompel choice |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G32-01 | S3-compatible storage behind `bulkstore.Files` (maintainer follow-up) | a later plan |
| G32-02 | The "Bulk Data Load Jobs" setup page in the web app | a later plan |
| G32-03 | Assignment rules: an invalid `assignmentRuleId` is `400 INVALIDJOB` in Salesforce; SalesCompel accepts any value and ignores it. **Closed for Lead by [Plan 76](plan-76-lead-assignment-rules.md) (D76-10):** an ID that names no Lead rule of the tenant is now `400 INVALIDJOB` at job creation, and a valid one is applied to the rows of Lead `insert` and `upsert` jobs. Any non-blank `assignmentRuleId` on a job for another object is now refused with `400 INVALIDJOB` (D76-10). Other objects still have no assignment rules (G76-04) | done for Lead (Plan 76); Case rules with roadmap item 14 |
| G32-04 | Narrowed by Plan 48: new jobs over the daily counts are refused (D48-25); what can still pass is G48-12 and G48-13 | see those rows |
| G32-05 | An events publisher reading `sc_bulk.job_events` | an events plan |
| G32-06 | Aborting a running job was not observed (jobs finished in seconds): the exact `numberRecords*`, the contents of the three result files and the time to reach `Aborted` are assumed | a job large enough to be caught `InProgress`; for example 200,000 rows |
| G32-07 | Open-job expiry and 7-day retention were not observed (the clock) | a day-old job in the org |
| G32-08 | Job visibility between users was not observed (one user); the View All Data rule is assumed | a second user in the org |
| G32-09 | `hardDelete` with the permission; the permission's name and error text for a user with it | the maintainer enabling "Bulk API Hard Delete" for the probe user |
| G32-10 | Upsert on a custom External ID field (two matches, case sensitivity, relationship columns by custom external id) was not observed; `Contact.Email` stands in, and `Id` | field-level security for a probe field |
| G32-11 | `resultPages` is not implemented | a client that uses it |
| G32-12 | Upload over the limit: the status and message are assumed | a 150 MB upload against the org |
| G32-13 | `nextRecordsUrl` of a job list with more than one page; the page size | an org with more than 1,000 jobs |
| G32-14 | `DailyBulkApiBatches` counting differs by 4 from the closed jobs: the rule for failed and empty jobs is unknown | repeated single-job probes with `/limits` between them |
| G32-15 | Salesforce's `500 UNKNOWN_EXCEPTION` for `unprocessedrecords` after a line-ending failure is not reproduced (D32-17) | none needed; a deliberate difference |
| G32-16 | Bulk API 1.0 and the SOAP async API | roadmap section 5 |
| G32-17 | The probe records stay in the org's Recycle Bin (hard delete refused) until about 2026-12-24; the probe jobs expire on their own | none; they carry `P32 Obs` names |
| G32-18 | Locator contents and `isPkChunkingSupported` rules are not understood | not needed |
| G32-19 | Compressed uploads (`Content-Encoding: gzip` on the `PUT`) were not tried | a client that sends them |
| G32-20 | The release notes since v65.0 were not readable (403) | the maintainer reading the Bulk API 2.0 release notes |
| G32-21 | Query jobs aborted while running, and `queryAll` over very large sets, were not observed | a large export |
| G32-22 | Indexed standard `idLookup` fields (for example `Contact.Email`) are not upsert keys; a client upserting on them gets `INVALIDJOB` (R8) | an `idLookup` flag in the catalog |
| G32-23 | Compound fields (address, geolocation) in query jobs are a JSON cell; Salesforce refuses them | a decision to refuse |
| G32-24 | Relationship columns by external ID in ingest (`Account.Ext__c`) are not supported | a later plan |
| G32-25 | Every idle worker polls each tenant once a second (a claim query per tenant), so idle load grows with the number of tenants | a wake-up signal (for example `LISTEN`/`NOTIFY`) or a queue table across tenants |
| G32-26 | The duplicate-key first pass of an upsert keeps a hash per distinct key (R16; since Plan 48, F48-16, about ten bytes each instead of the key's text): a 100 MB upload of nothing but short distinct keys can still hold about 170 MB (measured with 21 million keys; about 960 MB before) | a spill to disk or a database-side duplicate check |
| G32-27 | A job failed at the reclaim limit still serves the result pages (query) or result rows (ingest) its attempts committed | a decision to drop partial results of failed jobs |
| G32-28 | The Bulk routes, like every route, are served under v65.0 only (R3); `sf` defaults to v68.0, so it must pin `--api-version 65.0` | platform-wide version routing |
| G32-29 | Collections upsert by `Id` (`PATCH .../composite/sobjects/{object}/Id`) is refused as an invalid request | a client that needs it |
| G32-30 | JSforce 3.11 `bulk2.query` over more than one result page joins the pages into one CSV stream: each later page's header row becomes a record, and `toArray` can fail (`CSV_INVALID_CLOSING_QUOTE`, write after end). Reproduced with a stub serving valid pages that each carry the header, as Salesforce's do (query-paging fixture), so the candidate does not imitate it; acceptance follows the locators over HTTP | a JSforce release that pages correctly |

## Evidence

- Commands: `sf api request rest` against `/jobs/ingest`, `/jobs/query`,
  `/limits`, `/sobjects/{Object}/describe`, `/sobjects/Contact/Email/...`,
  `/composite/sobjects` and the Tooling API (one field create, removed by a
  destructive deploy); the pinned clients as listed in the Summary. A
  `DELETE` through the CLI needs a body file (`{}`) or it fails locally
  before sending. Raw output and the proxy logs stay outside the repository.
- Test data in [`internal/platform/testdata/bulk/`](../../internal/platform/testdata/bulk):
  `ingest-create.json`, `ingest-info-open.json`, `ingest-info-complete.json`,
  `ingest-list.json`, `query-create.json`, `query-info-complete.json`,
  `query-list.json`, `query-paging.json`, `errors.json`, `malformed.json`,
  `clients.json`, `upsert-multiple-match.json`, `upsert-bad-field.json`,
  `results-success.csv`, `results-failed.csv`, `results-unprocessed.csv`,
  `results-values.csv`, `query-results.csv`, `query-results-contact.csv`.
  Each JSON entry has `request` and `response` (`status`, `headers`, `body`),
  plus `variants` where more than one shape exists. Ids are synthetic; the
  org's owner name is replaced with `Admin User`.
  Entries in `errors.json` carry `observed`; `upload-too-large` is `false`.
- Documentation read through web search summaries (page fetches were 403):
  [Bulk API and Bulk API 2.0 limits](https://developer.salesforce.com/docs/atlas.en-us.228.0.api_bulk_v2.meta/api_bulk_v2/bulk_api_2_limits.htm)
  (150 MB of base64 content per upload, about 100 MB raw; one batch per
  10,000 records; 150,000,000 records per 24 hours; results kept 7 days after
  completion; an ingest job open at most 24 hours).
- OpenSpec change: [openspec/changes/plan-32-bulk-api](../../openspec/changes/plan-32-bulk-api).

## Operator guide

- **`serve --bulk-workers=N`** runs N Bulk API workers inside `salescompel
  serve` (default 2, `0` turns them off) on their own database pool of 2N+2
  connections (D32-46), plus up to 2 more once flows in their jobs send email.
- **`salescompel bulk worker [--workers N]`** runs the same workers as a
  separate process, using the same `DATABASE_URL`. For flows that send email
  in its jobs, give it the same `SALESCOMPEL_SMTP_URL`,
  `SALESCOMPEL_SMTP_PASSWORD` and `SALESCOMPEL_SMTP_ENVELOPE_FROM` as
  `serve`; it prints whether email is on at its start. Leases last 2 minutes on
  the app clock, so keep host clocks in sync. A job is reclaimed at most 10
  times. Housekeeping aborts `Open` jobs after 24 hours and deletes finished
  jobs after 7 days (D32-47).
- A running job renews its lease on a timer (every 40 seconds) as well as
  between chunks, so long stretches with no chunk (the upload's first pass, a
  query's first fetch) keep the lease. A worker that finds its job reclaimed
  stops that run.
- Uploads and result downloads hold no database connection while the client
  is slow: each ~1 MB chunk is its own short transaction. An upload is stored
  under a staging name and becomes the job's upload only when it is complete;
  a failed upload leaves nothing. A query job holds the catalog lock only
  until its query is planned, so metadata changes are not blocked by long
  exports.
- The upgrade runs migration 0021 (`0021_bulk_api.sql`). It is forward-only.

## Follow-ups

S3-compatible storage behind `bulkstore.Files` (G32-01), a bulk jobs setup page
(G32-02), assignment rules (G32-03, done for Lead in Plan 76), limit enforcement (done in Plan 48), and an events
publisher reading `sc_bulk.job_events` (G32-05).

## Test evidence

Main Go tests (`func Test` in each file):

- `internal/bulk`: `TestCSVValidate`, `TestReaderDialects`, `TestReaderFaults`,
  `TestWrongLineEnding`, `TestWriterResultFiles`, `TestCellToValue`,
  `TestValueToCell`, `TestTransitions`, `TestEventsWrittenWithTransition`,
  `TestInfoShapes`, `TestHeaderFaultFailsJob`, `TestRowOutcomes`,
  `TestDuplicateExternalIDInFile`, `TestLockRetry`, `TestResumeAfterCrash`,
  `TestQueryJobPages`, `TestMaxRecordsSplitsPage`, `TestQueryResultErrors`,
  `TestClaimSkipsLocked`, `TestReclaimExpiredLease`, `TestReclaimLimit`,
  `TestLeaseFencingIngest`, `TestLeaseFencingQuery`, `TestHousekeep`,
  `TestUsageFor`, `TestRoleCreator`, `TestInactiveCreatorFails`.
- `internal/platform` (`bulk_*_test.go`, `http_bulk*_test.go`):
  `TestBulkIngestOperations`, `TestBulkIngestFieldAccess`,
  `TestBulkIngestSharing`, `TestBulkIngestInactiveCreator`,
  `TestBulkIngestHTTPResults`, `TestQueryJobFormats`,
  `TestQueryAllJobIncludesDeleted`, `TestQuerySnapshot`, `TestBulkQueryGzip`,
  `TestBulkHTTPCreate`, `TestBulkHTTPUploadChunked`,
  `TestBulkHTTPMultipartCreate`, `TestBulkHTTPListPaging`,
  `TestBulkHTTPLimitInfoAndUsage`, `TestBulkHTTPVisibility`,
  `TestBulkHTTPObservedErrors`, `TestBulkOpenAPI`.
- Upsert: `internal/records/upsert_test.go` (`TestUpsertByMultipleMatches`,
  `TestUpsertBySameKeyConcurrent`) and `internal/platform/upsert_generic_test.go`
  (`TestRESTUpsertCustomObject`, `TestCompositeUpsertCustomObject`,
  `TestCollectionsUpsertCustomObject`, `TestDeployedExternalIDUpsertEndToEnd`).
- `internal/soql/each_test.go`: `TestEachPastLocatorCap`,
  `TestEachRefusesAggregates`.

## Acceptance evidence (CI)

Candidate acceptance runs once per finished plan in GitHub Actions only.

| Step (`bulkSteps`) | Client | Result |
| --- | --- | --- |
| `bulk/ingest-sf-cli` | `sf data import bulk`, `sf data upsert bulk`, `sf data delete bulk` | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48377639148)) |
| `bulk/export-sf-cli` | `sf data export bulk` | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48377639148)) |
| `bulk/jsforce` | JSforce Bulk API 2.0 | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48377639148)) |
| `bulk/simple-salesforce` | simple-salesforce bulk | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48377639148)) |
| `bulk/failures-and-abort` | failed rows, abort, BOM upload | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48377639148)) |
| `bulk/standalone-worker` | `salescompel bulk worker` beside serve | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48377639148)) |

CI run: https://github.com/occupysaas/salescompel/actions/runs/48377639148 (all acceptance groups passed). Merged: [#68](https://github.com/occupysaas/salescompel/pull/68), 2026-12-09.

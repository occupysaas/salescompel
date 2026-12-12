# Plan 30 — Record lifecycle: observation and decisions

Status: 2026-12-09. Merged to `main` in [#67](https://github.com/occupysaas/salescompel/pull/67)
after green CI ([run](https://github.com/occupysaas/salescompel/actions/runs/48238801341)). Observation (Task 1), decisions, gaps and operator guide of
[Plan 30](../superpowers/plans/2026-12-08-plan-30-record-lifecycle.md); design in
the [spec](../superpowers/specs/2026-12-08-plan-30-record-lifecycle-design.md).
Issue [#20](https://github.com/occupysaas/salescompel/issues/20).

## Summary

The reference trial org (Base Edition, 15,000 daily API requests) was probed
through the REST API at v65.0 with the Salesforce CLI's `sf api request rest`
as the transport. Probe records were named `P30 Probe ...` (Accounts, Contacts,
an Opportunity, a Case, a Campaign, a CampaignMember, an
OpportunityContactRole and a Task). All of them were deleted afterwards. About
250 API requests were used.

What the org could not show:

- **SOAP.** The CLI sends `Authorization: Bearer` and masks the session id, and
  the partner SOAP API reads only `SessionHeader`. A hand-written `undelete`
  envelope answered the `INVALID_SESSION_ID` fault (kept as
  `soap-undelete-fault.xml`). So no `undelete`, `emptyRecycleBin`,
  `getDeleted` or `getUpdated` call was made, and **undelete behavior was not
  observed at all** (G30-01, G30-02).
- **Documentation.** The Salesforce developer documentation pages answered 403
  to the fetch tool. Anything recalled from those pages (the SOAP envelopes,
  the 15-day retention, error codes of calls not made) is `assumed`. Only text
  read from installed client typings and docstrings and the CLI's `--help` is
  `documented`.
- **Emptying the bin.** Bulk API 2.0 `hardDelete` is refused for this user
  (D30-31), so the probe records stay in the org's Recycle Bin until the 15-day
  purge (about 2026-12-23). They hold only the `P30 Probe` names.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The CLI was a black box. JSforce
and simple-salesforce were read only as installed public API surfaces (type
declarations, docstrings). No org id, instance host, username, user id, record
id or token appears here or in the test data; ids in the test data are
synthetic with the real shapes. Raw outputs stay outside the repository.

Every row is one of:

- `observed`: seen on the wire on 2026-12-08.
- `documented`: text I read this session states it: an installed client's typings or docstrings, or the CLI's `--help`. Recall of Salesforce documentation pages is `assumed`, because those pages answered 403.
- `assumed`: recalled or inferred. A gap says what would settle it.

## Observation (2026-12-08)

### Audit fields in describe

`GET /sobjects/Account/describe`, the same on every record object checked:

| Field | type | createable | updateable | filterable | sortable | nillable | defaultedOnCreate | reference |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `IsDeleted` | boolean | false | false | true | true | false | true | |
| `CreatedDate` | datetime | false | false | true | true | false | true | |
| `CreatedById` | reference, length 18 | false | false | true | true | false | true | `referenceTo ["User"]`, `relationshipName CreatedBy` |
| `LastModifiedDate` | datetime | false | false | true | true | false | true | |
| `LastModifiedById` | reference, length 18 | false | false | true | true | false | true | `referenceTo ["User"]`, `relationshipName LastModifiedBy` |
| `SystemModstamp` | datetime | false | false | true | true | false | true | |

All six have `calculated false`, `autoNumber false`, `permissionable false`;
`soapType` is `xsd:boolean`, `xsd:dateTime` or `tns:ID`. Order in the
describe's `fields` array: `IsDeleted` right after `Id`/`MasterRecordId`, the
five audit fields after the object's own fields, in the order
`CreatedDate, CreatedById, LastModifiedDate, LastModifiedById, SystemModstamp`.
Object flags on Account: `deletable`, `undeletable`, `replicateable`,
`retrieveable`, `queryable` all true. Status: observed.

### Writing an audit field

POST and PATCH on `/sobjects/Account[/id]` with any of `CreatedDate`,
`CreatedById`, `LastModifiedDate`, `SystemModstamp`, `IsDeleted` (and
`LastModifiedById` by the same rule) answer HTTP 400:

```json
[{"message": "Unable to create/update fields: CreatedDate. Please check the security settings of this field and verify that it is read/write for your profile or permission set.", "errorCode": "INVALID_FIELD_FOR_INSERT_UPDATE", "fields": ["CreatedDate"]}]
```

With several, the names are joined with `, ` in the message in request order
and listed in `fields`. The record is not written. Status: observed
(`audit-field-not-writable.json`).

### Timestamps

| Fact | Status |
| --- | --- |
| Created: `CreatedDate`, `LastModifiedDate` and `SystemModstamp` are equal, to the second; the user columns are the running user | observed |
| JSON form `2026-12-08T22:56:28.000+0000`; resolution one second | observed |
| Deleting a record sets its `LastModifiedDate` and `SystemModstamp` to the delete time (Contact created 22:56:41, deleted 22:58:41: both 22:58:41); `LastModifiedById` unchanged | observed |
| A cascaded child gets the same delete time as its root (all rows 23:02:08) | observed |
| A live row whose lookup is cleared by a parent's delete (`Contact.ReportsToId`, SetNull) gets `LastModifiedDate` and `SystemModstamp` moved to the delete time | observed |
| Adding a CampaignMember: the Campaign's `NumberOfContacts` goes 0 to 1 and its `SystemModstamp` moves (23:01:47 to 23:01:51), its `LastModifiedDate` stays 23:01:47 | observed |
| Deleting the Account that held the member: the Campaign's `NumberOfContacts` goes back to 0 and its `SystemModstamp` moves again (23:02:08), `LastModifiedDate` stays | observed |
| Deleting a child (Contact) does not touch the parent Account's timestamps; an Account PATCH sets both timestamps to the PATCH time | observed |

### Account delete

| Fact | Status |
| --- | --- |
| Account with a Contact, an open Opportunity, an OpportunityContactRole (Opportunity-Contact), a CampaignMember (via the Contact) and a Task (`WhatId` the Account): `DELETE` answers 204 and every one of them is deleted at the same instant (`IsDeleted true` in `queryAll`) | observed |
| Account with a child Account (`ParentId`): `DELETE` of the parent answers 204; the child stays live with `ParentId` null and its timestamps moved to the delete time | observed |
| Account with a closed-won Opportunity: 400 `DELETE_FAILED`, message `Your attempt to delete <Account Name> could not be completed because some opportunities in that account were closed won. The opportunities that could not be deleted are shown below.: <Opportunity Name>\n` | observed |
| Account with a Case: 400 `DELETE_FAILED`, message `Your attempt to delete <Account Name> could not be completed because it is associated with the following cases.: <CaseNumber>\n` (CaseNumber is the 8-digit auto number) | observed |
| After the closed-won Opportunity (deletable by itself, 204) or the Case is deleted, the Account deletes (204) | observed |
| A Contract could not be tried: `Contract` is not a resource in this org (404) | observed |
| Both error bodies have `"fields": []` | observed |
| Contact deleted alone: 204, the Account is untouched, `queryAll` shows the Contact with `AccountId` still set | observed |
| A Contact's lookup `ReportsToId` to a Contact that is deleted: the live Contact's `ReportsToId` is cleared | observed |
| Deleted Task row read through `queryAll`: `WhatId` null | observed |
| Campaign totals follow the CampaignMember delete (see above) | observed |
| AccountShare with `Manual` row cause could not be created: the org's Account sharing default is Public Read/Write, and `Read` is "below organization levels" (400). So whether a manual share survives delete/undelete was not observed | observed |

### Deleted records on read

| Request on a deleted record | Result | Status |
| --- | --- | --- |
| `GET /sobjects/Contact/{id}` | 404 `NOT_FOUND`, `The requested resource does not exist` | observed |
| `PATCH /sobjects/Contact/{id}` | 404 `ENTITY_IS_DELETED`, message `entity is deleted`, `fields []` | observed |
| `DELETE /sobjects/Contact/{id}` | 404 `ENTITY_IS_DELETED`, same body | observed |
| `POST /sobjects/Contact` with `AccountId` or `POST /sobjects/Opportunity` with `AccountId` of a deleted Account | 400 `ENTITY_IS_DELETED`, same body | observed |
| `GET /query?q=SELECT Id FROM Contact WHERE Id='<deleted>'` | 200, `totalSize 0` | observed |
| `GET /query` with `WHERE IsDeleted=true` | 200, `totalSize 0` | observed |
| `GET /queryAll` the same | the deleted row, `IsDeleted true`, `AccountId` still set | observed |
| `GET /queryAll?q=SELECT COUNT() FROM Account` | counts live and deleted rows (15) | observed |
| `queryAll` with `(SELECT Id FROM Contacts)` under an Account | the subquery returns the deleted Contact | observed |
| `queryAll` with a parent path (`Account.Name`) from a deleted Contact whose Account is live | the parent object is returned | observed |

### queryAll paging and errors

| Fact | Status |
| --- | --- |
| `GET /services/data/v65.0/queryAll?q=` returns `{totalSize, done, nextRecordsUrl, records}`, key order as `query` | observed |
| `Sforce-Query-Options: batchSize=200`: the first page has 200 rows, the next page 2,000 | observed |
| `nextRecordsUrl` is `/services/data/v65.0/query/<locator>-<offset>` even for a `queryAll` (not under `/queryAll/`); following it keeps the all-rows mode | observed |
| `GET /queryAll/<locator>-<offset>` also works and returns a `nextRecordsUrl` under `/query/` | observed |
| `GET /queryAll/` with a trailing slash and a query works | observed |
| Bad locator: 400 `INVALID_QUERY_LOCATOR`, `bad id nonsense` | observed |
| No `q`: 400 `MALFORMED_QUERY`, `A query string has to be specified` | observed |
| Unknown object: 400 `INVALID_TYPE` with the usual three-line SOQL message | observed |
| JSforce `query.scanAll(true)` and simple-salesforce `include_deleted=True` (which follows a locator through `/queryAll/<locator>`) and `sf data query --all-rows` all target this call | documented (simple-salesforce docstrings, JSforce typings and `sf data query --help`, all read) |

### updated and deleted

`GET /sobjects/{Object}/updated/?start=&end=` and `.../deleted/?start=&end=`:

| Fact | Status |
| --- | --- |
| `updated` body: `{"ids": [...], "latestDateCovered": "..."}` | observed (`updated.json`) |
| `deleted` body: `{"deletedRecords": [{"deletedDate", "id"}], "earliestDateAvailable", "latestDateCovered"}`; each entry has `deletedDate` before `id` | observed (`deleted.json`) |
| Entries are sorted by id ascending, not by date | observed |
| `deleted` lists cascaded rows (Contact, Opportunity, OpportunityContactRole, CampaignMember and Task each listed on their own object) with the delete time of the root | observed |
| `updated` omits deleted records and includes a live row changed by a SetNull clear | observed |
| Date forms accepted: `2026-12-08T22:00:00Z`, `...00%2B00:00`, with or without seconds | observed |
| `latestDateCovered` = `end` cut down to the minute (`04:54:30` gives `04:54:00`, `12:07:31` gives `12:07:00`). With `end` after 2026-12-08T04:55 the answer was always `04:55:00` while rows up to `end` were still returned; the cap is unexplained (G30-04); it is not reproduced and the test data does not copy it. The `23:03` `latestDateCovered` in the fixtures is synthetic, chosen per D30-19 | observed (G30-04) |
| Time format `YYYY-MM-DDThh:mm:ss.000+0000`; the SOAP forms use `Z` (recalled only; SOAP not captured) | observed (REST) / assumed (SOAP) |
| `earliestDateAvailable` was the org's creation time about 11 days before the probe, on the half hour (the value is replaced by a synthetic one in the test data) | observed |
| `end` in the future: 200 | observed |
| `start` after `end` or `start` equal `end`: 200 with empty `ids` / `deletedRecords` | observed |
| `User` (not recyclable here): 200, `ids []` | observed |
| Unknown object: 404 `NOT_FOUND`, `The requested resource does not exist` | observed |

Errors, all HTTP 400 with the usual array:

| Case | `errorCode` | `message` |
| --- | --- | --- |
| `start` missing | `MISSING_ARGUMENT` | `Missing 'start' date argument. This operation requires properly formatted 'start' and 'end' date/time parameters to be specified. Please consult the documentation for the format of these date/time fields.` |
| `end` missing | `MISSING_ARGUMENT` | the same with `'end'` |
| unparsable | `INVALID_DATE_FORMAT` | `Error parsing the 'start' date string. This operation requires properly formatted ...` (same tail; `'start'` is checked first) |
| `start` more than 30 days before now (also when `end` is later) | `INVALID_REPLICATION_DATE` | `startDate cannot be more than 30 days ago` |
| `start` before `earliestDateAvailable` (and within 30 days) | `INVALID_REPLICATION_DATE` | `startDate before org replication enabled date` |

`updated-range-error.json` is the first `INVALID_REPLICATION_DATE` body. Status: observed.

### Conditional headers

On `GET /sobjects/Account/{id}` the response carries `ETag` and
`Last-Modified` (RFC 1123, GMT, the record's `LastModifiedDate` to the
second); the `Opportunity` row carried `Last-Modified` and no `ETag`.

| Request | Result | Status |
| --- | --- | --- |
| ETag form | `"<44 base64 characters>="`, quoted, strong; when the response is gzip the CLI saw `--gzip` before the closing quote (`"...=--gzip"`); `Accept-Encoding: identity` shows the plain tag | observed |
| Tag stability | The tag changes with each change of the record; two different records with the same history had the same tag (not a function of the id) | observed |
| `GET` `If-None-Match: <etag>` | 304, empty body, `ETag` and `Last-Modified` present; also with the tag with the `--gzip` suffix removed | observed |
| `GET` `If-None-Match: *` | 304 | observed |
| `GET` `If-None-Match: W/<etag>` or another tag | 200 | observed |
| `GET` `If-Modified-Since` equal to `Last-Modified` or later (within the past) | 304, only `Last-Modified` | observed |
| `GET` `If-Modified-Since` one second before `Last-Modified` or older | 200 | observed |
| `GET` `If-Modified-Since` later than the server clock, or not a date | 200 (ignored) | observed |
| `GET` with `If-Match` or `If-Unmodified-Since` | 200 (ignored) | observed |
| `PATCH` `If-Match: "abc"` | 412 `MATCH_PRECONDITION_FAILED`, `entity failed If-Match test on update`, `fields []`; the record is not changed | observed (`precondition-failed.json`) |
| `PATCH` `If-Match: <current etag>` | 204 | observed |
| `PATCH` `If-None-Match: *` | 412 `MATCH_PRECONDITION_FAILED`, `entity failed If-None-Match test on update` | observed |
| `PATCH` `If-Unmodified-Since` earlier than `Last-Modified` | 412 `ENTITY_FAILED_IFLASTMODIFIED_ON_UPDATE`, `entity failed If-Unmodified-Since test on update` | observed |
| `PATCH` `If-Unmodified-Since` later than the server clock | 400 `[{"errorCode": "BAD_HEADER", "message": "[If-Unmodified-Since]"}]` (key order `errorCode` first) | observed |
| `PATCH` `If-Unmodified-Since` between `Last-Modified` and now | not tried (G30-06) | gap |
| `DELETE` `If-Match: "abc"` | 204: the Contact was deleted; the header is ignored on DELETE | observed |
| `DELETE` `If-Unmodified-Since` | not tried (the probe record was already deleted by the previous call) | gap (G30-06) |
| `GET /sobjects/Account/describe` | `ETag: "8924025a"` (8 hex digits, quoted) and `Last-Modified` (the org's metadata change time); `If-None-Match` equal gives 304; `If-Modified-Since` at or after gives 304, older gives 200 | observed |
| `HEAD` on a record | not captured (CLI error) | gap (G30-06) |

### Limits

`GET /services/data/v65.0/limits` answers 200 with 65 keys, in alphabetical
order, each `{"Max": n, "Remaining": n}` except `PermissionSets`, which also
has `"CreateCustom": {"Max", "Remaining"}`. The keys:

`AnalyticsExternalDataSizeMB`, `CdpAiInferenceApiMonthlyLimit`,
`ConcurrentAsyncGetReportInstances`, `ConcurrentEinsteinDataInsightsStoryCreation`,
`ConcurrentEinsteinDiscoveryStoryCreation`, `ConcurrentSyncReportRuns`,
`ContentDistBandwidthLimitMB`, `ContentDistViewLimit`, `ContentPublicationLimit`,
`DailyAnalyticsDataflowJobExecutions`, `DailyAnalyticsUploadedFilesSizeMB`,
`DailyApexCursorLimit`, `DailyApexCursorRowsLimit`, `DailyApexPCursorLimit`,
`DailyApiRequests`, `DailyAsyncApexExecutions`, `DailyAsyncApexTests`,
`DailyBulkApiBatches`, `DailyBulkV2QueryFileStorageMB`, `DailyBulkV2QueryJobs`,
`DailyDataCloudCursorLimit`, `DailyDataCloudCursorRowsLimit`,
`DailyDataCloudFlexCredits`, `DailyEinsteinDataInsightsStoryCreation`,
`DailyEinsteinDiscoveryOptimizationJobRuns`, `DailyEinsteinDiscoveryPredictAPICalls`,
`DailyEinsteinDiscoveryPredictionsByCDC`, `DailyEinsteinDiscoveryStoryCreation`,
`DailyFunctionsApiCallLimit`, `DailyMetadataRetrievesWithDependencies`,
`DailyServiceEmailAgentforceCalls`, `DailyStreamingApiEvents`, `DailyWorkflowEmails`,
`DataStorageMB`, `ExternalServicesActiveObjects`, `ExternalServicesActiveOperations`,
`ExternalServicesObjectProperties`, `ExternalServicesObjects`,
`ExternalServicesOperations`, `ExternalServicesRegistrations`, `FileStorageMB`,
`HourlyAsyncReportRuns`, `HourlyDashboardRefreshes`, `HourlyDashboardResults`,
`HourlyDashboardStatuses`, `HourlyElevateAsyncReportRuns`,
`HourlyElevateSyncReportRuns`, `HourlyLongTermIdMapping`,
`HourlyManagedContentPublicRequests`, `HourlyODataCallout`,
`HourlyShortTermIdMapping`, `HourlySyncReportRuns`, `HourlyTimeBasedWorkflow`,
`MassEmail`, `MaxContentDocumentsLimit`, `MonthlyEinsteinDiscoveryStoryCreation`,
`Package2VersionCreates`, `Package2VersionCreatesWithoutValidation`,
`PermissionSets`, `PrivateConnectOutboundCalloutHourlyLimitMB`,
`PublishCallbackUsageInApex`, `ScheduledFlowRunLimit`, `ScheduledPathRunLimit`,
`SingleEmail`, `StreamingApiConcurrentClients`.

Observed `Max`: `DailyApiRequests` 15,000, `DailyBulkApiBatches` 15,000,
`DailyBulkV2QueryJobs` 10,000, `DataStorageMB` 10,640, `FileStorageMB` 1,024.
`Remaining` for `DailyApiRequests` was `Max` minus the `api-usage` count in the
header of the same response (12,254 against `api-usage=2746/15000`). Status:
observed (`limits.json`, with `Remaining` for `DailyApiRequests` replaced by a
synthetic value).

`Sforce-Limit-Info: api-usage=2744/15000` is on every REST response seen: 200,
201, 204, 304, 400, 404, 412, with the format `api-usage=<used>/<max>` and no
per-app part (this call was made by the CLI's own connected app; Salesforce
documents `;per-app-api-usage=17/250(appName=<name>)` for connected apps). The
used count moved up and down by a few between consecutive calls (2849 then
2845 then 2861): it is not strictly monotonic on the wire. Each call counted
once (the `/limits` call included). Status: observed. The Python client reads
the header with the pattern `api-usage=(\d+)/(\d+)` and an optional per-app part
(`api_usage` attribute, per its docstring, which was read); JSforce exposes it as
`conn.limitInfo`.

### Bulk hard delete

`POST /jobs/ingest` with `operation hardDelete` answers 400 `FEATURENOTENABLED`,
`FeatureNotEnabled : hardDelete operation requires special user profile
permission, please contact your system administrator`. Status: observed.

### SOAP calls (assumed, not captured)

The partner SOAP API `undelete`, `emptyRecycleBin`, `getDeleted` and
`getUpdated` envelopes in the test data are written from the WSDL element names
(G30-01). The only SOAP response seen is the fault in `soap-undelete-fault.xml`:
HTTP 500, `soapenv:Fault`, `faultcode sf:INVALID_SESSION_ID`, `faultstring
INVALID_SESSION_ID: Invalid Session ID found in SessionHeader: Illegal Session`,
and a `detail` with `sf:UnexpectedErrorFault` (`sf:exceptionCode`,
`sf:exceptionMessage`). An envelope body that is not valid XML gives 500
`soapenv:Client` fault `Content is not allowed in prolog.`. Status: observed.
A SOAP call needs a real session id in `SessionHeader`; Authorization bearer
is not accepted (observed).

### Client support

| Call | JSforce 3.11 | simple-salesforce | `sf` CLI |
| --- | --- | --- | --- |
| queryAll | `conn.query(q).scanAll(true)` (`scanAll` on the query) | `query`, `query_all`, `query_more`, `query_all_iter` with `include_deleted=True`; `query_more` follows `/queryAll/<locator>` | `sf data query --all-rows` |
| updated | `conn.updated(type, start, end)` | `SFType.updated(start, end)` | none |
| deleted | `conn.deleted(type, start, end)` | `SFType.deleted(start, end)` | none |
| undelete | `conn.soap.undelete(ids)` (SOAP) | none | none (`sf data` has query, search, delete, no undelete) |
| emptyRecycleBin | `conn.soap.emptyRecycleBin(ids)` (SOAP) | none | none |
| limits | `conn.limits()`, `conn.limitInfo` | `sf.limits()`, `sf.api_usage` | via `sf api request rest /limits` |

Status: documented from the installed typings and docstrings and the CLI's
`--help`; not exercised against the org.

## Decisions

| ID | Question | Decision | Status |
| --- | --- | --- | --- |
| D30-01 | Where deleted rows live | Twin bin tables, `sc_bin.<same name>` per record table (design approach 2, maintainer) | design choice (maintainer) |
| D30-02 | Account delete | Cascades Contacts and Opportunities into the bin, through the existing cascades their roles, line items, histories, campaign members; Tasks and Events whose `WhatId` is the Account too (maintainer; observed) | observed; design choice for the bin (maintainer) |
| D30-03 | Retention | 15 days from delete; `getDeleted`, `queryAll` and restore ignore older bin rows | assumed (recalled from documentation); design choice (maintainer) |
| D30-04 | Limits | Replaced by Plan 48: a request over `DailyApiRequests` answers 403 `REQUEST_LIMIT_EXCEEDED` (D48-23). Plan 30 counted and reported only | design choice (maintainer) |
| D30-05 | Audit fields on create | The server sets them; a client value is refused (D30-06). "Set audit fields upon create" is Plan 45 | design choice (maintainer); error observed |
| D30-06 | Writing an audit field or `IsDeleted` | HTTP 400, `errorCode INVALID_FIELD_FOR_INSERT_UPDATE`, `fields` the offered audit names (sorted by name, not in request order: G30-29), message `Unable to create/update fields: <A, B>. Please check the security settings of this field and verify that it is read/write for your profile or permission set.`; on create and update; nothing is written. Composite and Collections items carry the same error object. Holding a permission such as "Set Audit Fields upon Create" changes nothing (G30-19) | observed (error); design choice (permission) |
| D30-07 | Describe flags | `IsDeleted`, `CreatedDate`, `CreatedById`, `LastModifiedDate`, `LastModifiedById`, `SystemModstamp`: createable false, updateable false, filterable true, sortable true, nillable false, defaultedOnCreate true; `CreatedById`, `LastModifiedById` reference User, length 18, `relationshipName` `CreatedBy` / `LastModifiedBy`; order as observed | observed |
| D30-08 | Timestamp resolution | Output at one-second resolution with `.000+0000`, as Salesforce; stored values may keep microseconds but `updated`, `deleted` and the conditional headers compare on the whole second | observed |
| D30-09 | Delete moves timestamps | A delete sets `LastModifiedDate` and `SystemModstamp` of the deleted row and of each cascaded row to the delete time; `LastModifiedById` stays. The bin row carries them | observed |
| D30-10 | SetNull on delete | A live row whose lookup is cleared by a delete gets `LastModifiedDate` and `SystemModstamp` set to the delete time | observed |
| D30-11 | System writes | Rollups, campaign totals and quote sync move `SystemModstamp` only, never `LastModifiedDate` or `LastModifiedById` (observed on Campaign). Resolves the design's open question | observed (Campaign); design choice for the other system writes |
| D30-12 | Account delete blockers | (a) any closed-won Opportunity of the Account: 400 `DELETE_FAILED`, message `Your attempt to delete <Name> could not be completed because some opportunities in that account were closed won. The opportunities that could not be deleted are shown below.: <Opportunity Name>\n` (one `, `-joined name list for several); (b) any Case: 400 `DELETE_FAILED`, message `Your attempt to delete <Name> could not be completed because it is associated with the following cases.: <CaseNumber>\n`. Both with `fields []`, nothing deleted. Blockers apply to the objects SalesCompel has (no Contract). Open Opportunities, Contacts, child Accounts (`ParentId` cleared), Tasks and campaign members never block | observed (no Contract here, G30-10) |
| D30-13 | Reading a deleted row | `GET` by id: 404 `NOT_FOUND` `The requested resource does not exist`. `PATCH`, `DELETE`: 404 `ENTITY_IS_DELETED`, `entity is deleted`, `fields []`. Create or update that points a lookup at a deleted record: 400 `ENTITY_IS_DELETED`, same message | observed |
| D30-14 | queryAll results | Live rows with `IsDeleted false` and bin rows (15 days) with `IsDeleted true`; bin rows keep their lookup values (`AccountId` stays); `COUNT()` counts both; relationship subqueries and parent paths read live rows only (G30-08); `IsDeleted=true` in plain `query` returns nothing | observed except relationship subqueries and parent paths: design choice (the org returned the deleted child, G30-08) |
| D30-15 | Paging | `nextRecordsUrl` is `/services/data/v65.0/query/<locator>-<offset>` for both `query` and `queryAll` (observed; this replaces the design's "continues under `/queryAll/`"); the locator remembers the all-rows mode; `/queryAll/<locator>-<offset>` is accepted too and answers the same. Bad locator: 400 `INVALID_QUERY_LOCATOR`, `bad id <locator>`; the same message now also answers a bad locator on a plain `query` continuation (Plan 29's `/query/<locator>` shared the code path). No `q`: 400 `MALFORMED_QUERY` `A query string has to be specified`. Page size follows the existing `query` rules | observed; design choice (accepting both URLs) |
| D30-16 | updated body | `{"ids": [...], "latestDateCovered": "<ts>"}`; ids ascending; live rows with `SystemModstamp` in `[start, end]` that the user can see; a SetNull-cleared row is included; deleted rows never | observed |
| D30-17 | deleted body | `{"deletedRecords": [{"deletedDate", "id"}...], "earliestDateAvailable", "latestDateCovered"}`; sorted by id ascending; every bin row of that object (roots and cascaded) with `deletedDate` in range and not older than 15 days that the user could see; `deletedDate` is the delete time | observed; design choice (15-day filter) |
| D30-18 | Range rules | Dates `YYYY-MM-DDThh:mm:ss[.fff]` followed by `Z` or `±hh:mm` (URL-encoded `+` as `%2B`). `start` missing or `end` missing: 400 `MISSING_ARGUMENT` (messages in Observation; `start` is checked first). Unparsable: 400 `INVALID_DATE_FORMAT` (message names the first bad argument). `start` earlier than now minus 30 days: 400 `INVALID_REPLICATION_DATE` `startDate cannot be more than 30 days ago`. `start` earlier than `earliestDateAvailable`: 400 `INVALID_REPLICATION_DATE` `startDate before org replication enabled date`. `end` in the future is allowed. `start` >= `end`: 200 with empty list. Unknown object: 404 `NOT_FOUND`. An object that is not replicable: 200, empty list | observed; design choice for non-replicable objects (generalised from User alone) |
| D30-19 | latestDateCovered and earliestDateAvailable | `latestDateCovered` = the smaller of `end` and now minus 30 seconds (`maxTransactionLag`), cut down to the minute. Audit stamps are the time a transaction began but a row is visible only at commit, so the answer stays behind now by more than the longest write (each request runs under a 15 s context plus 5 s of rollback): a change that commits after the call cannot carry an earlier stamp than `latestDateCovered`. The 30 s is a design choice; the unexplained 04:55 cap is not reproduced (G30-04). `earliestDateAvailable` for getDeleted = the later of the tenant's creation time cut down to the minute and the second after the object's "purged through" time (cut down to the second): the newest `deletedDate` among that object's bin rows that a purge, `salescompel recyclebin purge` or Empty Recycle Bin physically removed (`sc_setup.bin_purged`, an insert-only table written in the removing transaction and read as a maximum). One second past the cut mark is strictly above every removed `deletedDate` (comparisons are whole seconds) and at most a second ahead of now (the mark carries milliseconds), so a `start` equal to the reported value is accepted and misses nothing removed. A `start` before it is `INVALID_REPLICATION_DATE` (D30-18). getUpdated is unaffected by the bin: its `earliestDateAvailable` stays the tenant's creation time. The 30-day rule is checked first. Salesforce documents `earliestDateAvailable` as the time of the last physically deleted object (recalled, not observed) | observed for the minute cut; assumed (recall) for the purge rule; design choice for the lag and the strict second (G30-04) |
| D30-20 | Timestamp format in REST | `2026-12-08T22:56:28.000+0000` everywhere (as other datetime values); SOAP uses `2026-12-08T22:56:28.000Z` | observed (REST); assumed (SOAP, recalled; not captured) |
| D30-21 | ETag on sObject rows | `ETag` on every record `GET` is a strong quoted tag: base64 (standard alphabet, padded) of the sha256 of the 18-character id, a colon and `SystemModstamp` as UTC RFC 3339 with millisecond precision (`2026-12-08T22:56:28.123Z`); SalesCompel does not append `--gzip`. The tag is opaque; clients may not parse it. `Last-Modified` on every record `GET` is `LastModifiedDate` as RFC 1123 GMT | design choice (the org tag recipe is unknown, G30-13) |
| D30-22 | GET conditions | `If-None-Match` (a list, `*` matches any live row, `W/` prefix does not match): match gives 304 with `ETag` and `Last-Modified`, no body. When `If-None-Match` is present it decides alone and `If-Modified-Since` is not evaluated (RFC 9110; no combined case was observed, so assumed). Otherwise `If-Modified-Since` (valid date not after now): `LastModifiedDate` at or before it gives 304 with `Last-Modified`. A date after now or not a date is ignored. `If-Match` and `If-Unmodified-Since` on `GET` are ignored (200). The tag and `Last-Modified` are read before the body in the same transaction, so a write in between yields an old tag with a newer body, which costs a later 200 and never a stale 304 | observed; assumed (combined headers) |
| D30-23 | PATCH conditions | `If-Match` not equal to the current tag (a list; `*` always matches a live row): 412 `MATCH_PRECONDITION_FAILED` `entity failed If-Match test on update`, `fields []`. `If-None-Match` present with `*` or the current tag: 412 `MATCH_PRECONDITION_FAILED` `entity failed If-None-Match test on update`. `If-Unmodified-Since` earlier than `LastModifiedDate`: 412 `ENTITY_FAILED_IFLASTMODIFIED_ON_UPDATE` `entity failed If-Unmodified-Since test on update`. `If-Unmodified-Since` later than now or not a date: 400 `[{"errorCode": "BAD_HEADER", "message": "[If-Unmodified-Since]"}]`. Checked after access and body validation and before any write, the same order for every object (assumed); nothing written on failure. A bad `If-Unmodified-Since` on an unknown id answers 404 first (assumed, G30-31). On external-id upsert the conditions apply to the update branch only; a create ignores them. Composite and Collections PATCH ignore the headers (G30-30) | observed; assumed (404 before 400) |
| D30-24 | DELETE conditions | All four headers are ignored on `DELETE` (observed for `If-Match`; the others follow it, G30-06). This replaces the design's 412 on `DELETE` | observed for `If-Match`; assumed for the other three (G30-06) |
| D30-25 | Describe conditions | `GET /sobjects/{Object}/describe` and `/sobjects` send `ETag` (quoted, from the metadata version) and `Last-Modified` (last metadata change); `If-None-Match` equal gives 304. The describe tag is quoted 16 hex digits of the sha256 of the response body (per user, always current). `If-Modified-Since` is not honoured: no metadata change time is stored, so `Last-Modified` is the tenant's creation time and the header is ignored (200), to avoid a stale 304 (G30-32, G30-33) | partial: observed for the organisation; `If-None-Match` implemented, `If-Modified-Since` not |
| D30-26 | /limits keys | All 65 keys above, each `{"Max", "Remaining"}`, `PermissionSets` with `CreateCustom`. `DailyApiRequests` is the real counter: `Max` is the tenant's `DailyApiRequests` setting, changed by `salescompel org set` reading the environment variable `SALESCOMPEL_DAILY_API_REQUESTS` (a positive integer; `org set` takes no flags, see Operator guide) (default 15,000 for a Base-reporting tenant, observed; 100,000 for Enterprise and Unlimited-like editions, assumed; enforced since Plan 48, D48-23), `Remaining` = `Max` minus today's count (UTC day), never below 0. Other keys: `Max` the value in `limits.json`, `Remaining` = `Max` except `DataStorageMB` and `FileStorageMB` which report 0 used (G30-07). `/limits` counts as one request. When the count cannot be read or written a counted request answers 503 `SERVER_UNAVAILABLE` without the header; a Batch whose second count fails keeps the header of its arrival (D48-04). Of the web app's requests only `/limits` needs the count | observed (keys, `Max` values of this org); assumed (100,000 for Enterprise-like editions); design choice (storage keys) |
| D30-27 | Sforce-Limit-Info | `Sforce-Limit-Info: api-usage=<used>/<max>` on every REST response including 204, 304 and error responses and on SOAP responses, except to the web app's client, whose requests are not counted (D48-06); `used` is today's count after this request; no per-app part (G30-09); set right after authentication, so a 403 for a disabled API carries it; a 403 for token scope is not counted; `/id/` and userinfo are not counted; never decreases between requests of a day sent one after another (revised by D48-05; overlapping requests may miss each other; the org's own counter went 2849, 2845, 2861 on consecutive calls; ours is monotonic on purpose, and clients only read it) | observed on REST; assumed on SOAP; design choice (monotonic counter, deliberately unlike the org's non-monotonic values) |
| D30-28 | SOAP endpoint | `POST /services/Soap/u/65.0` accepts `SessionHeader` carrying a SalesCompel access token. Any other operation: HTTP 500 fault `soapenv:Client` with `faultstring` `Operation <name> is not supported`. Bad or missing session: the observed `INVALID_SESSION_ID` fault (`soap-undelete-fault.xml`). Invalid XML, or any body whose first non-blank byte is not `<`: 500 `soapenv:Client` fault `Content is not allowed in prolog.`, checked before the session; a body over 1 MiB gets the same fault text (G30-36). A principal with the API disabled gets an `API_CURRENTLY_DISABLED` fault. Range errors of `getDeleted` and `getUpdated` are faults carrying the REST `errorCode` (`INVALID_REPLICATION_DATE`, `MISSING_ARGUMENT`, `INVALID_DATE_FORMAT`); an unknown `sObjectType` is an `INVALID_TYPE` fault. `xsd:dateTime` values without an offset are rejected (`INVALID_DATE_FORMAT`) | observed (session fault, invalid XML fault); assumed (unsupported-operation fault text, range and type faults, API-disabled fault) |
| D30-29 | Undelete result | For each id in request order, a `result` with `errors`(message, statusCode) before `id` and `success`; a restored root gives `success true` with no `errors` (`soap-undelete-response.xml`). Restoring a root restores the rows deleted with it. Error codes (assumed, G30-02): not in the bin (live, purged or unknown) `UNDELETE_FAILED` `entity is not deleted`; a cascaded child alone `UNDELETE_FAILED` `Cannot undelete a record that was deleted with its parent. Undelete the parent first.`; a parent deleted or gone `UNDELETE_FAILED` `Cannot undelete because a parent record is deleted.`; no access `INSUFFICIENT_ACCESS_OR_READONLY` `insufficient access rights on object id`; a unique conflict `DUPLICATE_VALUE` with the existing duplicate-value message. A lookup of a restored row that is cleared on delete (SetNull) whose target is no longer live comes back empty and the restore succeeds; only a Cascade, Restrict or non-nillable parent that is gone refuses (a later parent delete must not block undelete forever). The `lead_id` that a Lead delete cleared on CampaignMembers is restored with the Lead. A restored Quote is not syncing (G30-27) | assumed (G30-02); element order assumed; design choice (SetNull clear) |
| D30-30 | Manual shares | Not restored: delete drops them as today and undelete does not bring them back (assumed, G30-03). This replaces the design's conditional | assumed (G30-03) |
| D30-31 | Hard delete | No hard delete in Plan 30. `POST /jobs/ingest` with `hardDelete` answers 400 `FEATURENOTENABLED` with the observed message until Plan 32 decides. **Not reproduced:** SalesCompel has no Bulk API 2.0 ingest endpoint before Plan 32, so the route answers as any unknown route (G30-34) | observed (org); not reproduced |
| D30-32 | emptyRecycleBin result | A `result` per id in request order with `id` and `success`; for an id not in the bin `errors` with `statusCode INVALID_ID_FIELD`, `message not in recycle bin`; for no access `INSUFFICIENT_ACCESS_OR_READONLY`; at most 200 ids per call for `undelete` and `emptyRecycleBin`: more gives a `sf:LIMIT_EXCEEDED` fault `Too many ids: at most 200 are allowed per call`; zero ids give an empty response (all assumed, G30-02) | assumed (G30-02) |
| D30-33 | getDeleted and getUpdated SOAP | Same rules as D30-16 to D30-19 with element names in `soap-getdeleted-response.xml`, `soap-getupdated-response.xml`; SOAP date arguments are `xsd:dateTime` | assumed (G30-01): element names recalled from the partner WSDL, which was not opened; JSforce's installed SOAP schema typings were only searched for the result type names |
| D30-34 | Hooked objects | Every object with a delete hook declares its undelete behavior (design, binding) | design choice (design spec) |
| D30-35 | Client surfaces | Acceptance covers JSforce `conn.query(...).scanAll(true)`, `conn.sobject(...).deleted/updated` (or `conn.deleted`, `conn.updated`), `conn.soap.undelete`, `conn.soap.emptyRecycleBin`, `conn.limits()` and `conn.limitInfo`; simple-salesforce `query_all(include_deleted=True)` and `SFType.updated/deleted`; `sf data query --all-rows`. No client but JSforce exposes undelete or empty | design choice |
| D30-36 | Purge | `salescompel recyclebin purge` visits every tenant, removes bin roots deleted more than 15 days ago with the rows deleted with them, in batches of 1,000 roots per transaction, under each tenant's own settings (row-level security stays on). It takes the same tenant-keyed advisory lock as the purge inside delete transactions and does not wait: a tenant whose lock is held is skipped and counted. A delete transaction purges expired rows only when it gets the lock, so a purge never blocks an unrelated delete. Output is four counts (tenants processed, roots purged, rows purged, tenants skipped) and never a name, id or value. Tenants without a catalog are skipped silently | design choice (maintainer: bin kept 15 days) |
| D30-37 | Recycle Bin page | The web page lists the user's deleted roots (all roots for Modify All Data) with object, name and deleted date. Restore and Empty use the candidate endpoints `POST /services/data/v65.0/candidate/recyclebin/undelete` and `.../empty` (not SOAP), in sequential chunks of 200 ids, report each per-id failure and stop on a request-level error. The link is in the sidebar footer (the app has no user menu). The record delete confirmation says the record can be restored for 15 days | design choice (maintainer) |
| D30-38 | Not recyclable | `OpportunityHistory` is recyclable but not deletable (`undeletable` false for it), matching Salesforce | design choice |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G30-01 | SOAP `undelete`, `emptyRecycleBin`, `getDeleted`, `getUpdated` envelopes were not captured (no session id for the agent); the test data follows the WSDL element names | a session id supplied by the maintainer, or a client run against the org with it |
| G30-02 | No undelete was run: the error codes and messages for a cascaded child alone, a record whose parent is deleted, an id not in the bin, no access, and a duplicate are assumed (D30-29, D30-32); whether children and lookups cleared by SetNull come back on undelete is assumed (they do; the design relies on it) | an undelete in the org (SOAP or the Recycle Bin page) |
| G30-03 | Manual share survival on undelete: the org's Account sharing default (Public Read/Write) refuses a manual share, so none could be tried. SalesCompel does not restore them (D30-30) | an org or object with a Private default |
| G30-04 | `latestDateCovered` was capped at `2026-12-08T04:55:00` whatever `end` was later than that; the reason is unknown (replication lag?) | repeating on another day |
| G30-05 | The 30-day limit on `start` was observed; the widest `end - start` span the API accepts was not tried (every probe spanned under 2 days) | a call with a span of 30 days or more |
| G30-06 | `HEAD` on a record, `DELETE` with `If-Unmodified-Since`, and `PATCH` with `If-Unmodified-Since` between `Last-Modified` and now were not captured | another probe run |
| G30-07 | `/limits` storage keys report no usage; `DataStorageMB`, `FileStorageMB` are not measured | a later plan |
| G30-08 | queryAll: whether a parent path or relationship subquery returns a deleted parent, and a deleted child of a deleted parent, was not observed; SalesCompel reads live rows only. The org's subqueries and parent paths do return deleted rows (observed), so this is a known difference: G30-16 | an observation with a deleted parent |
| G30-09 | `Sforce-Limit-Info` per-app part (`per-app-api-usage=...`) never appeared (only in the simple-salesforce docstring, which was read) | a connected-app request in an org with a per-app limit |
| G30-10 | Contract and the Salesforce rules that block an Account delete beyond closed-won Opportunities and Cases (for example Contracts, a Portal user, a parent of too many children) were not observed; Contract is not in this org | an org with those objects |
| G30-11 | Deleting a Contact that has Cases or other blockers was not observed | another probe run |
| G30-12 | The probe records remain in the org's Recycle Bin until the 15-day purge: `hardDelete` needs a permission the user lacks and `emptyRecycleBin` needs SOAP | the maintainer emptying the bin, or waiting 15 days |
| G30-13 | The `ETag` is a hash of unknown inputs (the same tag on two records with the same change count); `--gzip` suffix not reproduced | none (opaque) |
| G30-14 | Salesforce release notes since v65.0 were not reviewed (documentation host refused the fetch tool); no change to these APIs was seen on the wire | a manual read of the release notes |
| G30-15 | The `IsDeleted` filter, `ALL ROWS`, in a Composite `query` subrequest is out of scope (Plan 31 records it) | Plan 31 |
| G30-16 | `queryAll` reads live rows through parent paths (`Contact.Account.Name` of a deleted Account) and through relationship subqueries; the org returns the deleted parent and the deleted children | an implementation that joins bin rows into the all-rows plan |
| G30-17 | The bin holds records for 15 days with no storage-based capacity; the org also drops the oldest entries when the bin exceeds a storage-based size (recalled, not observed) | an org filled past its bin capacity |
| G30-18 | Closed. Plan 30 counted and reported limits without enforcing them; Plan 48 enforces `DailyApiRequests` (D48-23). A `SALESCOMPEL_DAILY_API_REQUESTS` above the 32-bit range now gives a friendly error from `org set` | closed |
| G30-19 | Audit fields cannot be set on create, even with a permission such as "Set Audit Fields upon Create"; the write is refused (D30-06) | Plan 45 (data load) |
| G30-20 | `CreatedById` and `LastModifiedById` are nullable: the Standard Price Book is seeded before any user exists, about 80 test inserts rely on that, and a static-token principal in a tenant with no users stamps NULL. The write path stamps the running user otherwise (else the tenant's default owner). Salesforce never shows them empty | stamping the seeded rows with a placeholder user, then `SET NOT NULL` |
| G30-21 | `updated` and `deleted` have no result cap and load every id of the range into memory; the org caps a call (recalled: 600,000 ids, not observed) | an observation of the cap |
| G30-22 | Access to a bin row is judged with the live sharing clause on the bin row: a row whose access comes from a parent or a manual share answers `NOT_FOUND` instead of `ENTITY_IS_DELETED` (fails safe) | sharing evaluated against the bin twin of the parent |
| G30-23 | A create or update that points any lookup at a binned record answers `ENTITY_IS_DELETED` even when the binned record is not the one the request is about | attributing the error to the field |
| G30-24 | The answer for an ownerless child root whose master was deleted later depends on the caller (the read predicate goes through the missing parent) | an observation of the org |
| G30-25 | A restored CampaignMember keeps its status label even if the label was deleted from the Campaign meanwhile | label check on restore |
| G30-26 | If a required (NOT NULL) field is added while a record is in the bin, restoring it fails with `REQUIRED_FIELD_MISSING` | a default for the new field applied to the bin twin |
| G30-27 | A Quote deleted alone is restored non-syncing (sync stopped at delete); the user turns sync on again | recording the sync flag as a restore link |
| G30-28 | Undeleting both sides of a synced Quote and Opportunity pair at the same time can deadlock and answer 500; rare | a fixed lock order |
| G30-29 | `fields` of an `INVALID_FIELD_FOR_INSERT_UPDATE` error lists the offered audit names sorted by name, not in request order (the body is decoded to a map first). REST errors also omit an empty `fields` (`"fields": []` in D30-12 and D30-13 shows only through Collections) | carrying an ordered key list from the decoder; dropping `omitempty` |
| G30-30 | Composite and Collections PATCH ignore the conditional headers, both on the outer request and in a subrequest's `httpHeaders` | a later plan |
| G30-31 | A bad `If-Unmodified-Since` on an unknown id answers 404 before 400 `BAD_HEADER` (order assumed) | an observation of the org |
| G30-32 | Describe and `/sobjects` do not honour `If-Modified-Since`: no change time of metadata is stored (D30-25) | a timestamp on `sc_catalog.revisions` (needs a migration) |
| G30-33 | The describe `ETag` is 16 hex digits of a body hash, per user; the org's was 8 hex digits (G30-13: opaque) | none (opaque) |
| G30-34 | `hardDelete` through Bulk API 2.0 is not reproduced (D30-31): no ingest route exists before Plan 32 | Plan 32 |
| G30-35 | System deletes enter the bin as separate roots (mirrored quote and opportunity lines, lines replaced when sync starts); undeleting one Opportunity line does not restore its mirrored Quote line | grouping system deletes with their cause |
| G30-36 | A SOAP body over 1 MiB gets the `Content is not allowed in prolog.` fault text; a raw `+` in a date query argument is read as a space and rejected (`INVALID_DATE_FORMAT`, clients send `%2B`) | a size-specific fault |
| G30-37 | Existing tenants' `earliestDateAvailable` is the upgrade time (the migration adds `sc_catalog.settings.created_at` with default now()), and a tenant without a settings row falls back to now minus 30 days. The migration rewrites each tenant's rows in one `UPDATE`, which locks and grows with data; the Account and Opportunity foreign keys are switched to cascade inside the migration's single transaction, so their validation scan runs under an exclusive lock on Contacts and Opportunities | a per-tenant batch in a later release; none needed for first installs |
| G30-38 | The web app's own `/services/data` calls count toward `DailyApiRequests`; Salesforce does not count UI traffic | closed by Plan 48 (D48-06; its escape is G48-02) |
| G30-39 | The request counter is one `sc_setup.api_usage` row per tenant per day, so concurrent requests of a tenant serialize on its row lock until commit | closed by Plan 48: up to 16 rows per tenant and day (D48-05) |
| G30-40 | Every delete's purge builds a `UNION ALL` over the bin tables of all record objects (bounded by 100 roots); fine with the standard objects, it grows with custom objects | revisit when tenants have many custom objects |
| G30-41 | A bin row older than 15 days is hidden from getDeleted as soon as it expires, but `earliestDateAvailable` moves only when the purge removes it (every delete, or `recyclebin purge`) | none needed: the purge converges; a start in that window may return fewer rows until it runs |
| G30-42 | `lockBinRow` in Empty Recycle Bin and Undelete locks bin rows in request order, so two calls with overlapping ids in opposite order can deadlock (pre-existing; sorting ids would change how per-id results are returned) | order locks by id while keeping result order |
| G30-43 | `bin_purged` rows are never compacted (one per object per purge batch) and outlive a deleted custom object; the latter only makes `earliestDateAvailable` stricter | compaction under the tenant purge lock |

## Operator guide

- **`salescompel recyclebin purge`** removes Recycle Bin rows deleted more than
  15 days ago, in every tenant (D30-36). Run it once a day, for example from
  cron (`17 3 * * * salescompel recyclebin purge`). Expired rows are ignored by
  `queryAll`, `deleted` and restore before they are purged, so a missed run
  costs only disk space. It is safe to run beside live traffic: it works in
  batches of 1,000 roots, never waits for a lock and skips a tenant whose purge
  another process is running. The output is four counts, for example
  `tenants processed: 3`, `roots purged: 12`, `rows purged: 40`,
  `tenants skipped (purge lock held): 0`. It prints no names, ids or values. A
  non-zero exit means a batch failed; the counts of the batches that committed
  are still printed.
- **`SALESCOMPEL_DAILY_API_REQUESTS`** sets the tenant's `DailyApiRequests`
  allowance that `/limits` and `Sforce-Limit-Info` report (D30-26). Like every
  `salescompel org set` setting it is read from the environment and `org set`
  takes no flags:
  `SALESCOMPEL_DAILY_API_REQUESTS=100000 salescompel org set`. The value must
  be a positive integer below 2147483648. Requests over the allowance are
  refused until the next UTC day, or until the maximum is raised above the
  count. Refused requests count too, so a client that keeps trying moves the
  count on (Plan 48, D48-23).
- The upgrade runs migration 0020 (number assigned at merge): audit columns
  and backfill, `sc_bin` twin tables with a cascade to `public.tenants`,
  `sc_setup.api_usage` and `sc_catalog.settings.created_at`. It is forward-only.

## Acceptance evidence (CI)

Candidate acceptance runs once per finished plan in GitHub Actions only (it
never runs locally). Results are filled in after the run on the plan branch.

| Step | Client | Result |
| --- | --- | --- |
| `records/lifecycle-jsforce` | JSforce: `scanAll`, `updated`, `deleted`, SOAP `undelete` and `emptyRecycleBin`, `limits`, `limitInfo` | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48238801341)) |
| `records/lifecycle-simple-salesforce` | simple-salesforce: `query_all(include_deleted=True)`, `updated`, `deleted`, `limits`, `api_usage` | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48238801341)) |
| `records/lifecycle-sf-cli` | `sf data query --all-rows`, `sf api request rest` | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48238801341)) |
| `records/limits-and-conditional` | raw HTTP: `ETag`, 304, 412, `BAD_HEADER`, `/limits`, `Sforce-Limit-Info` | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48238801341)) |
| browser `recycle-bin journey <locale>` (one per locale) | Playwright: delete, Recycle Bin page, restore, empty | passed ([CI run](https://github.com/occupysaas/salescompel/actions/runs/48238801341)) |

CI run: https://github.com/occupysaas/salescompel/actions/runs/48238801341 (all acceptance groups passed). Merged: [#67](https://github.com/occupysaas/salescompel/pull/67), 2026-12-09.

## Evidence

- Commands: `sf api request rest` against `/limits`, `/sobjects/Account`,
  `/sobjects/Account/describe`, `/sobjects/{Object}[/id]` (GET, POST, PATCH,
  DELETE with the headers above), `/query`, `/queryAll`, `/queryAll/<locator>`,
  `/sobjects/{Object}/updated/`, `/sobjects/{Object}/deleted/`,
  `/jobs/ingest`, and `/services/Soap/u/65.0` (fault only). The CLI's `-f` file
  form (`{"method","url","header","body":{"mode":"raw","raw":""}}`) was needed
  for `DELETE`; a bare `DELETE` makes the CLI fail locally before sending.
  Raw output kept outside the repository.
- Test data in [`internal/platform/testdata/lifecycle/`](../../internal/platform/testdata/lifecycle):
  `updated.json`, `deleted.json`, `updated-range-error.json`, `limits.json`,
  `precondition-failed.json`, `audit-field-not-writable.json` (observed shapes,
  synthetic ids; `limits.json` is the observed body with a synthetic
  `DailyApiRequests.Remaining`), `soap-undelete-fault.xml` (observed
  verbatim), and `soap-undelete-request.xml`, `soap-undelete-response.xml`,
  `soap-empty-response.xml`, `soap-getdeleted-response.xml`,
  `soap-getupdated-response.xml` (assumed, G30-01).
- OpenSpec change: [openspec/changes/plan-30-record-lifecycle](../../openspec/changes/plan-30-record-lifecycle).

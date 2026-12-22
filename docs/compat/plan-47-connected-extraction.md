# Plan 47 — Connected extraction: observation and decisions

Status: 2026-12-08. Observation (Task 1), decisions, the trial-org run
(Task 11), gaps and evidence of
[Plan 47](../superpowers/plans/2026-12-08-plan-47-connected-extraction.md); design in
the [spec](../superpowers/specs/2026-12-08-plan-47-connected-extraction-design.md).
User guide: [docs/migration/extract.md](../migration/extract.md).
Issue [#37](https://github.com/occupysaas/salescompel/issues/37).

## Summary

The reference trial org (Base Edition, `Organization.OrganizationType`
`Base Edition`) was read through the REST API at v65.0 with the Salesforce
CLI's `sf api request rest` as the transport, and its Metadata API was read
through `sf org list metadata-types`, `sf org list metadata` and
`sf project retrieve start --target-metadata-dir`. Only reads were sent:
describe, query (including read-only `GET` subrequests inside
`composite/batch`), blob `GET`, `describeMetadata`, `listMetadata` and
`retrieve`. Nothing was created, changed or deleted. About 2,200 of the org's
15,000 daily API requests were used.

The CLI masks the access token in `sf org display`, and the CLI only sends
`Authorization: Bearer`. A hand-written SOAP envelope therefore failed
(`sf:INVALID_SESSION_ID`, below), so the raw SOAP XML was not captured. SOAP
shapes come from the CLI's JSON (same field names), from
[Plan 35's observation](plan-35-metadata-subset.md) of the same calls, and
from the WSDL element names (G47-02).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The CLI and its plugins were
black boxes; their source was not read. No org id, instance host, username,
user id, record id or record value appears here or in the test data. Raw
outputs stay outside the repository.

Every row is one of:

- `observed`: seen on the wire or in CLI output on 2026-12-08.
- `documented`: a public page states it.
- `assumed`: recalled or inferred. A gap says what would settle it.

## Observation (2026-12-08)

### Describe global

| Fact | Status |
| --- | --- |
| `GET /services/data/v65.0/sobjects` returns `{encoding: "UTF-8", maxBatchSize: 200, sobjects: [...]}`; each entry has `activateable`, `associateEntityType`, `associateParentEntity`, `createable`, `custom`, `customSetting`, `deepCloneable`, `deletable`, `deprecatedAndHidden`, `feedEnabled`, `hasSubtypes`, `isInterface`, `isSubtype`, `keyPrefix`, `label`, `labelPlural`, `layoutable`, `mergeable`, `mruEnabled`, `name`, `queryable`, `replicateable`, `retrieveable`, `searchable`, `triggerable`, `undeletable`, `updateable`, `urls` | observed |
| 1,356 objects, 1,133 `queryable`. After the spec's suffix skips (`Share`, `History`, `Feed`, `ChangeEvent`, `__e`, `__mdt`, `__x`, `__b`, `Tag`) 859 remain | observed |
| 141 of those 859 have `retrieveable: false`. 89 are Data Cloud `__dlm` objects; the other 52 are views over metadata or per-user state (`EntityDefinition`, `FieldDefinition`, `PicklistValueInfo`, `TabDefinition`, `FlowVersionView`, `UserRecordAccess`, `UserEntityAccess`, `RecentlyViewed`, `OauthToken`, `OutgoingEmail`, `PlatformAction` and the like). 27 of the 32 objects that fail an unfiltered query are among them | observed |
| `associateEntityType` is set on the derived objects (`Share`, `History`, `Feed`, `ChangeEvent`, `Tag`, `Comment`, `ViewStat`, `VoteStat`, `DataCategorySelection`), with `associateParentEntity` naming the parent | observed |
| No `customSetting: true` and no `deprecatedAndHidden: true` object among the queryable ones in this org | observed |
| SalesCompel's own describe has no `retrieveable` key (`internal/metadata/model.go`) | observed (code) |

### Unfiltered query per object

`SELECT Id FROM <Object> LIMIT 1` was run for all 859 objects. 827 succeeded
(163 returned a row). 32 failed, all with HTTP 400:

| Error code | Objects | `retrieveable` |
| --- | --- | --- |
| `MALFORMED_QUERY` ("Implementation restriction: ... requires a filter ...") | ContentDocumentLink, ContentFolderItem, ContentFolderMember, ActionableListMember, Vote | true |
| `MALFORMED_QUERY` ("a filter on a reified column is required") | AppTabMember, ColorDefinition, EntityParticle, FieldDefinition, FlowTestView, FlowVariableView, FlowVersionView, IconDefinition, OwnerChangeOptionInfo, PicklistValueInfo, RelatedListColumnDefinition, RelatedListDefinition, RelationshipDomain, RelationshipInfo, SearchLayout, SiteDetail, UserEntityAccess, UserFieldAccess, NetworkUserHistoryRecent | false |
| `EXTERNAL_OBJECT_UNSUPPORTED_EXCEPTION` | DataStatistics, ListViewChartInstance, OutgoingEmail, OutgoingEmailRelation, PlatformAction, UserSharedFeature | false |
| `EXTERNAL_OBJECT_EXCEPTION` | UserEmailCalendarSync | false |
| `INVALID_FIELD` ("RecordId field must be selected") | UserRecordAccess | false |

No `INSUFFICIENT_ACCESS` was seen: the user is an administrator (G47-06).
The error body is a JSON array `[{"message": "...", "errorCode": "..."}]`
(`query-error.json` is the ContentDocumentLink one, verbatim). Status: observed.

### Query paging

| Fact | Status |
| --- | --- |
| Page size 2,000 records for `SELECT Id, PermissionsRead, SobjectType, SystemModstamp FROM ObjectPermissions` (8,525 rows) and `SELECT Id FROM PermissionSetTabSetting` (35,545 rows) | observed |
| Key order `totalSize`, `done`, `nextRecordsUrl`, `records`; the last page has no `nextRecordsUrl` key and `done: true`; `totalSize` is the full count on every page | observed |
| `nextRecordsUrl` is a path, not a URL: `/services/data/v65.0/query/<locator>-<offset>`, offset 2000, 4000, ... The locator differs per query | observed |
| JSON responses come back `content-encoding: gzip` when the client offers it (the CLI does) | observed |
| The page size is not fixed; it can be smaller for wide rows. The client follows `nextRecordsUrl` until `done` | documented (REST guide, "batch size" 200–2,000) |

### Field values in JSON

| Type | JSON shape | Status |
| --- | --- | --- |
| datetime | `"2026-11-27T17:29:09.000+0000"` (offset `+0000`, no colon, no `Z`) | observed |
| date | `"2026-11-29"` | observed |
| time | `"00:00:00.000Z"` | observed |
| int, percent | JSON numbers without a fraction: `0`, `6`, `100` (percent `DefaultProbability`) | observed |
| double | `66.08` | observed |
| long | `0` | observed |
| currency | JSON number | assumed: no currency field had a row (G47-04) |
| boolean | `true` / `false` | observed |
| null | `null` (picklist, multipicklist, textarea, address parts) | observed |
| relationship (`CreatedBy.Name`) | nested object with its own `attributes` (`type`, `url`) | observed |
| record | every record starts with `attributes: {type, url}`; `url` is `/services/data/v65.0/sobjects/<Object>/<Id>` | observed |
| address (compound) | object `{city, country, countryCode, geocodeAccuracy, latitude, longitude, postalCode, state, stateCode, street}`; the parts are separate fields too | observed |
| Field types seen in describes of the 718 retrieveable kept objects | `address`, `anyType`, `base64`, `boolean`, `combobox`, `currency`, `datacategorygroupreference`, `date`, `datetime`, `double`, `email`, `encryptedstring`, `id`, `int`, `long`, `multipicklist`, `percent`, `phone`, `picklist`, `reference`, `string`, `textarea`, `time`, `url`; no `location` | observed |

### SOQL length

| Fact | Status |
| --- | --- |
| A SOQL statement may be at most 100,000 characters | documented (SOQL and SOSL reference, limits) |
| The longest every-field query among the 718 kept objects is PermissionSetLicense: 465 fields, 17,744 characters (18,678 bytes URL-encoded). Next: PermissionSet 14,549, Profile 14,504, MutingPermissionSet 14,458, User 4,754 | observed |
| Both the PermissionSetLicense and PermissionSet queries succeeded as a `GET` with the SOQL in the URL (200, 39 and 129 rows) | observed |
| No object in this org comes near 100,000 characters | observed |

### File bodies

The org has no Attachment, ContentVersion, ContentDocument or Document rows,
so no Attachment or ContentVersion body could be downloaded (G47-01).

| Fact | Status |
| --- | --- |
| `GET /services/data/vNN/sobjects/Attachment/<Id>/Body` and `.../sobjects/ContentVersion/<Id>/VersionData` return the raw bytes | documented (REST guide, "Get blob data") |
| The same blob pattern on StaticResource (`.../sobjects/StaticResource/<Id>/Body`): 200, `content-type` equal to the record's `ContentType` (`application/zip`), `transfer-encoding: chunked`, no `content-encoding` (not gzipped) | observed |
| A body request for an unknown ContentVersion id: 404 `[{"errorCode": "NOT_FOUND", "message": "The requested resource does not exist"}]` | observed |
| A body request for a syntactically bad Attachment id: 400 `MALFORMED_ID` | observed |
| Attachment fields: `Body` is `base64`, `BodyLength` and `ContentType` are present. ContentVersion has `VersionData` (`base64`), `ContentUrl` (`url`), `IsLatest`, `ContentDocumentId`, `ContentSize`, `Checksum`, `VersionDataUrl` (`string`) | observed |

### describeMetadata and listMetadata

| Fact | Status |
| --- | --- |
| At v65.0, 232 `metadataObjects` (Plan 35 saw 260 at 68.0), `organizationNamespace` empty, `partialSaveAllowed false`, `testRequired true` | observed (CLI JSON) |
| `metadataObjects` fields in order: `childXmlNames` (repeated), `directoryName`, `inFolder`, `metaFile`, `suffix` (absent for Document), `xmlName` | observed (Plan 35, wire) |
| Folder types (`inFolder: true`): Report (`reports`), Dashboard (`dashboards`), Document (`documents`, no suffix), EmailTemplate (`email`) | observed |
| `listMetadata` folder types: ReportFolder 18 folders, DashboardFolder 10, DocumentFolder 1, EmailFolder 1 (`unfiled$public` only), EmailTemplateFolder 2 (`unfiled$public` and one more). `EmailFolder` misses folders that `EmailTemplateFolder` lists | observed |
| `listMetadata` Report with `folder` set returns `fullName` `<Folder>/<Name>` and `fileName` `reports/<Folder>/<Name>.report` | observed |
| `listMetadata` CustomObject: 330 entries. 329 standard objects with `id` empty, `createdDate` and `lastModifiedDate` `1970-01-01T00:00:00.000Z`, `namespacePrefix` empty, no `manageableState`; one custom (`__kav`) with id prefix `01I` and `manageableState unmanaged`. `fileName` is `objects/<Name>.object` | observed |
| Some folder entries carry no `namespacePrefix`, others an empty one | observed |

### Retrieve

| Fact | Status |
| --- | --- |
| The CLI refused, before any call, 7 describe types its own registry lacks (`CustomFieldDisplay`, `CustomObjectBinding`, `ExperienceContainer`, `MlModelConnection`, `MlModelSchema`, `StaticDynamicValMapping`, `TagSet`). The server's answer for them is unknown (G47-07) | observed (CLI) |
| Wildcard retrieve of the other 221 non-folder types (`*` each): `Succeeded`, 1,069 `fileProperties`, zip 914,549 bytes, 1,100 entries, 5.6 MB uncompressed, 10 messages. CustomObject `*` gave 1 object file (the custom one) | observed |
| Full retrieve (the same plus the 329 standard objects named under CustomObject and the 4 folder types with their 31 folders and 137 members): `Succeeded` in 174 s wall (CLI, including polling), 1,558 `fileProperties`, zip 1,421,121 bytes, 1,604 entries, 10.1 MB uncompressed, 328 object files, 122 report files, 16 messages | observed |
| No limit error was reached. Limits are 10,000 files and 39 MB compressed per retrieve | documented (Metadata API guide, via Plan 35) |
| Every message's `fileName` is `unpackaged/package.xml`, whatever the type; the type appears only in the problem text ("... access QuickAction.", "... of type StandardValueSetTranslation ..."). 4 of the 16 messages have an empty `problem` | observed |
| Message texts seen: "You do not have the proper permissions to access <Type>.", "Unable to retrieve file for id <name> of type <Type>. The language nl isn't supported.", "Retrieve not allowed on channel <name>.", "Not a registered filter type: <name> (see FilterType.java)", "A SiteDotCom site using template [...] does not support MD API Retrieval." | observed |
| `fileProperties` holds an entry for `unpackaged/package.xml` with `type Package`, `id` empty; `manageableState` is `unmanaged`, `installed` or absent | observed |
| Zip: top folder `unpackaged/`, no directory entries; folder types nest by folder (`reports/<Folder>/<Name>.report`) | observed |
| `retrieve` answers `done false`, an id (`09S` prefix) and `state Queued`; `checkRetrieveStatus` in flight answers `done false`, `status InProgress`, `success false`, nil `zipFile`; done answers `done true`, `fileProperties`, `messages`, `status Succeeded`, `success true`, `zipFile` | observed (Plan 35) |
| A failed retrieve sets `status Failed`, `success false`, `errorStatusCode` and `errorMessage` | documented (RetrieveResult fields) |
| The limit failure text `LIMIT_EXCEEDED: Too many files in retrieve call, limit is: 10000` as `errorStatusCode LIMIT_EXCEEDED` | assumed (G47-03) |
| A SOAP call without a session header: HTTP 500, `<soapenv:Fault><faultcode>sf:INVALID_SESSION_ID</faultcode><faultstring>INVALID_SESSION_ID: Invalid Session ID found in SessionHeader: Illegal Session</faultstring></soapenv:Fault>`, envelope `xmlns="http://soap.sforce.com/2006/04/metadata"`. A Bearer header alone does not authenticate SOAP | observed |

## Skip list (final)

Objects dropped from data extraction without an `inaccessible` entry, because
they are derived, computed, system telemetry or not stored in the org:

| Rule | Entries | Why |
| --- | --- | --- |
| Name suffix (spec) | `Share`, `History`, `Feed`, `ChangeEvent`, `__e`, `__mdt`, `__x`, `__b`, `Tag` | derived, events, metadata or external |
| Name suffix (observed) | `__dlm`, `__dll`, `ViewStat`, `VoteStat` | Data Cloud objects (held outside the org's records, D44-32); knowledge statistics |
| Flag (observed) | `retrieveable` present and `false` | views over metadata or per-user state (52 objects plus every `__dlm` in this org). An absent key does not skip: SalesCompel's describe has no such key |
| Names (observed) | `ActiveFeatureLicenseMetric`, `ActivePermSetLicenseMetric`, `ActiveProfileMetric`, `AuthSession`, `BackgroundOperation`, `ClientBrowser`, `ConvDefDialogDailyMetric`, `DeleteEvent`, `LoginGeo`, `LoginIp`, `MobileSecurityUserMetric`, `PackageLicense`, `PermissionSetLicense`, `SetupAuditTrail`, `TenantUsageEntitlement`, `UserLicense` | usage metrics, sessions and sign-in telemetry, the audit trail, the recycle bin and Salesforce-provisioned licenses |

With these rules the trial org keeps 698 objects; 128 have rows. Five kept
objects fail an unfiltered query (ContentDocumentLink, handled by D47-04;
ContentFolderItem, ContentFolderMember, ActionableListMember and Vote, which
become `inaccessible` with `MALFORMED_QUERY`).

## Decisions

| ID | Question | Decision |
| --- | --- | --- |
| D47-01 | Skip list | The table above, as code tables `skipSuffixes` and `skipNames`, matched case-sensitively on the API name |
| D47-02 | `retrieveable: false` | Skipped, but only when the key is present and false, so a SalesCompel source (no key) keeps everything |
| D47-03 | Filter-required objects | Every query failure other than 401 and `REQUEST_LIMIT_EXCEEDED` makes the object `inaccessible` with the error code as the reason (`MALFORMED_QUERY`, `EXTERNAL_OBJECT_UNSUPPORTED_EXCEPTION`, `INVALID_FIELD`, ...). No message text is kept |
| D47-04 | ContentDocumentLink | The only filter-required object handled specially (spec): queried by `ContentDocumentId IN (...)` batches |
| D47-05 | Paging | Follow `nextRecordsUrl` as an absolute path until `done`; never assume 2,000 per page |
| D47-06 | SOQL limit | `maxSOQL = 100000` characters; longer gives `inaccessible` `query too long`. The query stays a `GET` (an 18.7 KB URL worked) |
| D47-07 | Values | Decode with `json.Number`; numbers are written as their JSON text (`0`, `100`, `66.08`); datetimes, dates and times as returned (`+0000`, `YYYY-MM-DD`, `HH:MM:SS.000Z`); `null` is empty; `attributes`, relationship objects and compound address objects are not columns |
| D47-08 | Bodies | Stream the body as sent; do not decompress unless `content-encoding: gzip` is set. Any non-200 counts as a failed download with reason `download failed: <status or code>` |
| D47-09 | Folder lists | List folders with ReportFolder, DashboardFolder, DocumentFolder and both EmailFolder and EmailTemplateFolder (union), because EmailFolder alone missed a folder. `unfiled$public` is a folder like any other |
| D47-10 | Retrieve messages | An entry gets `area: metadata`, `name` empty, and the problem text as the reason. `type` comes from the file's folder, mapped through the `describeMetadata` `directoryName`, when `fileName` is not `package.xml`; otherwise it is empty (the trial org named `unpackaged/package.xml` in every message). An empty problem becomes `retrieve reported a problem` |
| D47-11 | Limit split | A `checkRetrieveStatus` result with `status Failed` and `errorStatusCode LIMIT_EXCEEDED` (or an `errorMessage` containing `limit`) triggers the per-type split; any other `Failed` follows D47-21 |
| D47-12 | Edition | `source.edition` from `SELECT OrganizationType FROM Organization` (observed to work) |
| D47-13 | Compression | Send `Accept-Encoding: gzip`; JSON came back gzipped |
| D47-14 | File objects | `ExtractFileObject` returns the row result plus the number of bodies stored (`Files`) and the ContentDocument ids of the ContentVersion rows (`DocIDs`), which feed the ContentDocumentLink batches (D47-04) |
| D47-15 | Redirects | The client follows no redirect. A `3xx` is an error, so a SOAP body with the session id is never replayed to another host (a `307` keeps the body) |
| D47-16 | NUL characters | Stripped from values: PostgreSQL text cannot hold them and the bundle reader rejects the file. A NUL in a value is lost silently |
| D47-17 | Retries | `5xx` and connection errors are retried three times with backoff, SOAP calls included: a retrieve only reads, so a duplicate async job is harmless |
| D47-18 | Metadata failures | A `listMetadata` failure other than a lost session becomes an `inaccessible` entry `list failed: <code>` and the run continues. A type still over the limit after the per-type split becomes `too many files to retrieve` |
| D47-19 | Size guard | The extractor stops at 4 GiB uncompressed retrieve output (a hostile-server guard), not at Plan 35's 400 MB: the dry run reports `size-limit` honestly |
| D47-20 | Acceptance read-only check | Metadata retrieve jobs are the expected trace of a read, so `import/extract-read-only` compares every tenant count except retrieve jobs; the count of non-retrieve metadata jobs still guards against writes |
| D47-21 | Metadata describe or retrieve failure | A `describeMetadata`, `retrieve` or `checkRetrieveStatus` failure other than a lost session, `REQUEST_LIMIT_EXCEEDED` or cancellation, and a retrieve that finishes `Failed` for a reason other than a limit, no longer stop the run: the metadata area becomes one `inaccessible` entry `retrieve failed: <code>` (the API error code or `errorStatusCode`, else `UNKNOWN`), no `package.xml` is written, and the data is kept. In a per-type split the entry names the type. The retrieve deadline, an unsafe or oversized zip and disk errors still stop the run. An `inFolder` type that the folder table (D47-09) does not know becomes `folder type not supported` |
| D47-22 | ContentDocumentLink without ContentVersion | When ContentDocumentLink is selected (`--objects`), or files are on and the org lists it, but its batches can't run because ContentVersion was not selected or could not be read, it becomes `inaccessible` `needs ContentVersion`. A readable ContentVersion with no rows still gives a header-only `ContentDocumentLink.csv` |
| D47-23 | Pass-1 CSV location | The file objects' first-pass CSV is written inside the run's `.partial` folder, not `$TMPDIR`, and removed on every path before the manifest is written, so an interrupted run leaves record values only inside `.partial`, which the next run removes |
| D47-24 | Retrieved profiles drop deleted custom references | Found by CI: a SalesCompel retrieve kept a Profile's stored entries (object, field, record type and layout permissions) for a custom component deleted after the profile was deployed, so the extracted Admin profile failed the dry run's own deploy check (`metadata-invalid`). The retrieve now drops a stored entry whose custom (`__c`) target no longer exists, the same rule the deploy check applies, and keeps standard and unmodelled entries (`internal/metadeploy`: `TestRetrieveProfileDropsDeletedCustomReferences`) |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G47-01 | No Attachment or ContentVersion rows in the org; body downloads rest on the documented endpoints and on the StaticResource blob observation. Fixtures use the documented form | an org with files (Task 11's run did not reach the org, G47-10) |
| G47-02 | Raw SOAP XML not captured: the CLI masks the token and SOAP needs a `SessionHeader`. The SOAP test fixtures are derived from the WSDL element names with the field sets observed by Plan 35 and in CLI JSON, not captured | a run with a usable session id |
| G47-03 | The retrieve limit error was not reached (10.1 MB, 1,604 files); its shape is assumed | a larger org |
| G47-04 | Currency values not observed (no rows with a currency field) | an org with Account or Opportunity rows |
| G47-05 | Closed by [Plan 46](plan-46-reconciliation-export.md). Attachment and ContentVersion bodies are available through the Plan 45 endpoints. | Plan 46 |
| G47-06 | `INSUFFICIENT_ACCESS` on query not observed (admin user) | a run as a restricted user |
| G47-07 | 7 types the CLI refused locally were never sent; whether a retrieve with them succeeds is unknown. The extractor sends every type `describeMetadata` lists | a trial run with a usable token (G47-10) |
| G47-08 | The REST URL length limit is not documented in what was read; 18,678 bytes worked | a longer query |
| G47-09 | Query time per object on a large org was not measured | a trial run with a usable token (G47-10) |
| G47-10 | The trial-org run did not reach the org (below): `--sf-org` takes the token from `sf org display`, which masks it, and the session id is not available to the agent. No real-org bundle, counts or dry-run verdict | the maintainer runs `extract --instance-url ... ` with `SALESCOMPEL_SOURCE_TOKEN` set to the session id, and records counts only |
| G47-11 | Closed by [Plan 46](plan-46-reconciliation-export.md). Connected candidate extraction includes files, and the export round trip compares downloaded bytes. | Plan 46 |
| G47-12 | REST only: Bulk API 2.0 for data is a follow-up once Plan 32 gives SalesCompel a Bulk API that CI can test | Plan 32, then a follow-up plan |
| G47-13 | Field-level security and sharing are invisible: hidden fields and rows can't be named, so they are not in `inaccessible`. The guide recommends an administrator with View All Data, and the run summary states the visibility scope | none possible from the API; docs and the summary line |
| G47-14 | ~~No resume: a failed run starts again from the beginning~~ Closed by [Plan 83](plan-83-delta-extraction.md): `--resume` continues a failed run | closed |
| G47-15 | The retrieve deadline (30 minutes) is one budget across all split retrieves, not per retrieve | a large org needing a split |
| G47-16 | When the retrieve is split per type, Profile and PermissionSet files only hold access to components in the same retrieve, so they are thinner than a single retrieve's | a large org needing a split; a second pass for Profile and PermissionSet |
| G47-17 | An org whose metadata unpacks to over 4 GiB cannot be extracted (D47-19) | a real org that large |
| G47-18 | Folders are requested in the retrieve as their own folder types (`ReportFolder`, `DashboardFolder`, `DocumentFolder`, `EmailFolder`, `EmailTemplateFolder`), alongside the in-folder items. Whether Salesforce accepts these type names in a retrieve (rather than the folders listed under `Report`, `EmailTemplate`, ...) is unverified | the maintainer's trial run (G47-10): check the retrieve's messages and the folder files |

## Trial-org run (Task 11, 2026-12-08)

`salescompel extract --sf-org <reference alias> --out <scratch>` exited 1
after about 1 second, at sign-in, before any data was read:
`the source session expired or the access token is invalid; sign in again
and rerun`. The alias was `<reference alias>`, but `sf org display --json`
returns a masked placeholder in `accessToken`, not a session id (with
`--verbose` it is not a session id either).
A REST `GET` on `sobjects` with that value answered 401 `INVALID_AUTH_HEADER`.
No bundle was written, so there are no counts, timings, inaccessible entries
or dry-run verdict to record (G47-10). Nothing was sent to the org besides
that first refused call and the probe.

Since c257a2a the command catches a masked token at sign-in, before any
call: `--sf-org` stops with "the sf CLI did not reveal an access token for
this org (it may mask it); set SALESCOMPEL_SOURCE_TOKEN and use
--instance-url instead".

## Evidence

- Commands: `sf api request rest` (describe global, describes and probe
  queries batched 25 per `composite/batch`, paged queries, blob `GET`s, the
  SOAP attempt), `sf org list metadata-types --api-version 65.0`,
  `sf org list metadata -m <Type> [--folder F]`, `sf project retrieve start
  --manifest <all types> --target-metadata-dir`. Raw output kept outside the
  repository.
- Test data in [`internal/extract/testdata/`](../../internal/extract/testdata):
  `describe-global.json` (shape observed; entries chosen to exercise the skip
  rules, one per rule), `describe-account.json` and
  `describe-contentversion.json` (observed describes trimmed to some fields,
  two picklist values and three child relationships; host replaced),
  `query-page1.json`, `query-page2.json` (observed shapes, synthetic values),
  `query-error.json` (verbatim), and the SOAP files `describe-metadata.xml`,
  `list-metadata-customobject.xml`, `retrieve.xml`,
  `check-retrieve-pending.xml`, `check-retrieve-done.xml` (zip is an empty
  placeholder), `retrieve-limit-error.xml` (G47-02, G47-03). Account has no
  `base64` field; use `describe-contentversion.json` (`VersionData`) for the
  base64 case.
- Go tests: `internal/bundle/writer_test.go` (`TestWriterRoundTrip`,
  `TestWriterRejectsBadPaths`, `TestWriterModes`, `TestWriterCreateCollisions`
  and the rest), `internal/extract` (`client_test.go`: `TestRetries`,
  `TestUnauthorized`, `TestLimit`, `TestErrorHidesTokenAndQuery`,
  `TestSOAPSessionHeader`, `TestRedirectsRefused`, `TestGzip`;
  `objects_test.go`: `TestListObjectsSkips`, `TestListObjectsRetrieveable`,
  `TestDescribeFields`; `data_test.go`: `TestExtractPaged`, `TestCellValues`,
  `TestQueryTooLong`, `TestCellStripsNUL`, `TestBundleReadsBack`;
  `files_test.go`: `TestAttachmentBodies`, `TestDownloadFailureCounted`,
  `TestLinksBatched`, `TestFilesBundleValid`; `metadata_test.go`:
  `TestRetrieveRequest`, `TestPollUntilDone`, `TestDeadline`,
  `TestLimitSplitsByType`, `TestExtractRetrieveMessages`, `TestRetrieveMessageTypes`,
  `TestZipSizeCap`, `TestUnsafeZipPath`; `metadata_fail_test.go`:
  `TestDescribeMetadataFaultBecomesEntry`,
  `TestDescribeMetadataUnauthorizedAborts`, `TestRetrieveFailedBecomesEntry`,
  `TestUnknownFolderTypeEntry`, `TestRunMetadataFailureKeepsData` (D47-21);
  `run_test.go`: `TestRunWritesBundle`,
  `TestRunTokenExpiresMidway`, `TestRunKeepsOldOutOnFailure`,
  `TestRunForceReplaces`, `TestProgressHasNoValues`; `run_links_test.go`:
  `TestLinksWithoutContentVersionSelected`,
  `TestLinksWhenContentVersionInaccessible`,
  `TestLinksWithNoContentVersionRows` (D47-22); `files_test.go`:
  `TestPassOneCSVInsideBundleDir`, `TestUnauthorizedDownloadRemovesTemp`
  (D47-23); `client_test.go`: `TestDefaultTransportKeepsDialTimeouts`),
  `internal/bundle/writer_test.go` (`TestWriterDir`),
  `cmd/salescompel/extract_test.go` (`TestExtractFlagRules`,
  `TestExtractOutRules`, `TestExtractSFOrg`, `TestExtractSFMaskedToken`,
  `TestExtractTokenNeverPrinted`, `TestExtractConnectionErrorHint`),
  `internal/dryrun/data_test.go` (`TestInaccessibleAreas`) and
  `internal/platform/extract_source_test.go` (`TestExtractFromSalesCompel`:
  SalesCompel as the source, then the dry run).
- Acceptance steps: `import/extract-salescompel` (extract from the candidate
  tenant as its administrator, dry run not `invalid`, every object with rows
  in the manifest) and `import/extract-read-only` (tenant counts unchanged),
  in `compat/clients/node/src/candidate-extract.ts`.
- CI run: https://github.com/occupysaas/salescompel/actions/runs/48046943038 (PR #66, merged 2026-12-08).

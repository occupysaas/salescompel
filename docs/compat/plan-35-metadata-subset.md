# Plan 35 — Metadata deploy and retrieve subset: observation and decisions

Status: 2026-12-07. Task 1 (observation record) of
[Plan 35](../superpowers/plans/2026-12-07-plan-35-metadata-subset.md); design in
the [spec](../superpowers/specs/2026-12-07-plan-35-metadata-subset-design.md).

## Summary

An unmodified Salesforce CLI (`sf` 2.160.6) was run against a disposable Base
Edition trial org, and its HTTP traffic was captured black-box. Nothing was
committed to the org. Public documentation could not be read directly: the
Metadata API Developer Guide refused automated fetches with HTTP 403 (G35-01),
so documentation facts come from search excerpts and from jsforce's public
metadata schema, and everything else that came from recall is `assumed`.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The Salesforce CLI, its plugins
and source-deploy-retrieve were treated as black boxes and their source was not
read. No org id, instance host, user id, email or session value appears in this
record, and the org-specific names of retrieved components are left out.

Every row is one of:

- `observed`: seen in the captured traffic or CLI output.
- `documented`: a public page or the public jsforce schema states it.
- `assumed`: recalled, inferred, or a candidate choice. A gap says what would
  settle it.

Tags in the research notes map as follows: a documented excerpt is
`documented`; a jsforce schema fact is `documented`; a recalled fact is
`assumed`.

## Observation (2026-12-07)

### Method

A hook loaded into the CLI's Node process recorded the plaintext bytes written
to and read from each TLS socket, with `accept-encoding` rewritten to
`identity` so bodies were readable. Session ids, auth headers, hosts, ids,
emails, names and zip contents were redacted before anything was written. The
org is a disposable Base Edition trial at API 68.0; the project's
`sourceApiVersion` was 66.0. Every deploy was `checkOnly` except one real
deploy of a guaranteed-invalid field, which failed at parse and committed
nothing.

### Constants on every call

| Fact | Status |
| --- | --- |
| Metadata SOAP is `POST /services/Soap/m/{version}`, `Content-Type: text/xml`, `SOAPAction: ""`. The version in the URL was the org's current version (68.0), not the project's (66.0) | observed |
| The envelope has a `SessionHeader` with `sessionId` and a `CallOptions` header with `client`, both in the metadata namespace, and the operation in the body. Bearer auth is not used on SOAP | observed |
| Responses are `200 text/xml; charset=utf-8`, chunked, gzip if allowed. Problems were never SOAP faults in these runs; they come back inside normal results | observed |
| After each command the CLI calls `GET /`, a third-party tracking endpoint and a UI telemetry endpoint and ignores the outcome. A server doesn't need them | observed |
| Metadata namespace `http://soap.sforce.com/2006/04/metadata`; deploy ids start `0Af`, retrieve ids `09S` | documented (jsforce) for the namespace; ids observed |

### Calls per command

| Command | Calls | Status |
| --- | --- | --- |
| `sf org list metadata-types` | SOAP `describeMetadata` with `asOfVersion` | observed |
| `sf org list metadata -m T` | SOAP `listMetadata` with one `queries/type` and `asOfVersion` | observed |
| `sf project retrieve start` (source format) | `GET /services/data/vNN/tooling/sobjects/SourceMember/describe` (404 `NOT_FOUND`, tolerated silently, exit 0), then SOAP `retrieve`, then SOAP `checkRetrieveStatus` until done | observed |
| `retrieve start` by manifest to metadata format | the same without the SourceMember probe (only the source-tracking path probes) | observed |
| `sf project deploy start` and `--dry-run` | SOAP `deploy`, then SOAP `checkDeployStatus` with `includeDetails=true` until done. No SourceMember call at all | observed |
| `deploy start --metadata-dir` | the same, with `singlePackage` false | observed |
| `sf project deploy validate` | the same as a dry run, `testLevel` RunLocalTests (the CLI rejects NoTestRun before any call) | observed |
| `deploy start` with `org-metadata-rest-deploy=true` | `POST /services/data/vNN/metadata/deployRequest` (multipart), then `GET .../deployRequest/{id}?includeDetails=true` | observed |

### Retrieve

| Fact | Status |
| --- | --- |
| The request is `<retrieve><request><apiVersion/><unpackaged><types><members/><name/></types>...<version/></unpackaged></request></retrieve>`. `apiVersion` and `unpackaged/version` were the project's 66.0 while the URL was 68.0. No `singlePackage`, `specificFiles` or `packageNames` | observed |
| `-m RecordType`, `-m CustomObjectTranslation` and `-m Translations` with no member become `<members>*</members>` | observed |
| The immediate response is `done=false`, an id and `state` Queued | observed |
| `checkRetrieveStatus` carries only `asyncProcessId` (no `includeZip`). In flight it returns `done=false`, `status InProgress`, `success=false`, a nil `zipFile` | observed |
| Polling: the first poll is immediate, then the next is sent as soon as the previous response arrives, about every 1.1 s. Total time is bounded only by `--wait` | observed |
| Final result: `done true`, `fileProperties`, `messages`, `status Succeeded`, `success true`, `zipFile` base64 | observed |
| `fileProperties[].fileName` is prefixed `unpackaged/`; `package.xml` is itself a `fileProperties` entry of type `Package` with `manageableState unmanaged` | observed |
| The zip holds `unpackaged/package.xml` and `unpackaged/<dir>/<fullName>.<suffix>`. Examples: `objects/Account.object`, `layouts/Account-Account Layout.layout`, `profiles/<Name>.profile`, `permissionsets/<Name>.permissionset`, `objectTranslations/<Object>-<locale>.objectTranslation` | observed |
| A standard object's retrieved `createdDate` is the retrieval time, not 1970 | observed |
| A type the org lacks (`Translations`) is only a `messages` entry with `fileName` package.xml and `problem` "Entity type 'Translations' is not available in this organization". `success` stays true and the CLI exits 0 with a warnings table | observed |
| A wildcard on a known type with no components (`RecordType`) returns nothing and no message | observed |
| `Account.object` retrieved as one file with fields, list views, web links and compact layouts inline | observed |
| Source-format conversion and writing is local; the CLI sends nothing more | observed |
| A missing named member gives a message "Entity of type 'T' named 'N' cannot be found", with the retrieve still Succeeded | assumed |
| `checkRetrieveStatus` has an `includeZip` argument from API 34.0; omitted, the final call returns the zip | documented (excerpt) |

### Deploy

| Fact | Status |
| --- | --- |
| The request is `<deploy><zipFile>BASE64</zipFile><DeployOptions>...</DeployOptions></deploy>`. The CLI always sends `rollbackOnError true`, `ignoreWarnings false`, `checkOnly` as asked, `singlePackage` and `purgeOnDelete false`. `--test-level` adds `testLevel` before `purgeOnDelete` | observed |
| Source deploy sends `singlePackage true` (the zip has `package.xml` at the root); `--metadata-dir` sends `false`. The files-counter differs by one | observed |
| The package `<version>` (66.0) is not validated against the URL version (68.0) | observed |
| Immediate response: `done=false`, id, `state Queued` | observed |
| `checkDeployStatus` carries `asyncProcessId` and `includeDetails true`. The first poll comes 0.2 s after the deploy, then about every 1.1 s | observed |
| In flight: status `Pending` (counters 0, `numberFiles` and `zipSize` set), then `InProgress` with `stateDetail` "Processing Type: CustomObject" or "Running Test: Class.method" and `numberTestsCompleted` | observed |
| A zip of 1348 bytes with an `Account` field, an `Account` record type and a permission set succeeded in 1 deploy plus 2 polls | observed |
| Final success: `componentSuccesses` per component with `changed`, `componentType`, `created`, `createdDate`, `deleted`, `fileName`, `fullName`, `id`, `success`; then `runTestResult` with `numFailures 0`, `numTestsRun 0`, `totalTime 0.0` | observed |
| A child (CustomField, RecordType) is reported under its parent file `objects/Account.object` with its own type and full name `Account.Child` | observed |
| `package.xml` is always a success with an empty `componentType`, `fileName` and `fullName` `package.xml`, and is not counted in the totals (3 components for 5 files) | observed |
| `numberComponentsDeployed`, `numberComponentsTotal`, `numberComponentErrors`, `numberTestErrors`, `numberTestsCompleted`, `numberTestsTotal`, `rollbackOnError`, `runTestsEnabled`, `ignoreWarnings`, `checkOnly`, `zipSize`, `status`, `success`, `done`, `id` are in the result | observed |
| `deploy validate` with RunLocalTests adds `runTestResult.successes[]` (`id`, `methodName`, `name`, `namespace`, `time`) and the keys `codeCoverage`, `codeCoverageWarnings`, `failures`, `flowCoverage`, `flowCoverageWarnings` | observed |
| DeployResult field list, status values (Pending, InProgress, Succeeded, SucceededPartial, Failed, Canceling, Canceled) and `DeployMessage` fields | documented (jsforce, excerpt) |
| `SucceededPartial` arises only when `rollbackOnError` is false | assumed |
| The default of `rollbackOnError` when omitted is disputed between sources; the CLI always sends it | assumed (G35-01) |

### Failure behaviour

| Fact | Status |
| --- | --- |
| A field with `<type>NotARealType</type>` fails with one `componentFailures` entry: `componentType CustomObject`, `fullName Account`, `fileName objects/Account.object`, a `lineNumber` and `columnNumber` of the XML element, `problemType Error`, `success false` | observed |
| Problem text: `Error parsing file: 'NotARealType' is not a valid value for the enum 'FieldType'` | observed |
| Parse errors are reported against the parent file and type, not CustomField. The entry has no `id` | observed |
| The result is `status Failed`, `success false`, `numberComponentErrors 1`, `numberComponentsDeployed 0`, `numberComponentsTotal 1`, `rollbackOnError true`, with `package.xml` still listed as a success. The second poll was final | observed |
| A real (non-`checkOnly`) deploy of the same package gave the same result and nothing was committed | observed |
| The CLI exits 1 and prints the failure as a table; it also warns that "CustomObject, Account, returned from org, but not found in the local project" | observed |
| A new custom object failed in the trial org with `problem` "reached maximum number of custom objects" (trial limit), and a permission set referring to it failed with "In field: object - no CustomObject named X found". The record type and field were not reported individually. In the CLI JSON the two components have `state: Failed` | observed |
| Refused SOAP requests (bad session, unsupported version, malformed XML) were not exercised | assumed |

### REST deploy

| Fact | Status |
| --- | --- |
| `POST /services/data/vNN/metadata/deployRequest`, `multipart/form-data`, with a part `file` (`application/zip`) and a part `entity_content` (`application/json`) holding `{"deployOptions":{"rollbackOnError","ignoreWarnings","checkOnly","singlePackage","purgeOnDelete"}}`. Bearer auth | observed |
| Response `201 Created` with `{deployOptions, deployResult, id, validatedDeployRequestId}`. `deployResult` has every key, nullable ones as null, `done false`, `status Pending` | observed |
| Poll `GET .../deployRequest/{id}?includeDetails=true` gives `200` and the same shape, `deployOptions` null. First poll after 0.2 s, then about every 1.0 s. Dates read `2026-12-07T06:33:09.000+0000` | observed |
| `details` is `{componentFailures, componentSuccesses, retrieveResult, runTestResult}`; the failure text and line and column are the same as on SOAP | observed |
| The CLI sends the parts `entity_content` and `file` | observed |
| The documentation example names the JSON part `json` | documented (excerpt) |
| SalesCompel accepts both `entity_content` and `json` | assumed (SalesCompel decision) |
| No SOAP, no `DeployOptions` XML and no SourceMember call on REST. Retrieve stays SOAP and was not re-run under REST | observed |

### describeMetadata and listMetadata

| Fact | Status |
| --- | --- |
| `describeMetadata` returned 260 types: repeated `metadataObjects` (`childXmlNames`, `directoryName`, `inFolder`, `metaFile`, `suffix`, `xmlName`), then `organizationNamespace` (empty), `partialSaveAllowed true`, `testRequired false` | observed |
| CustomObject: directory `objects`, suffix `object`, children CustomField, BusinessProcess, RecordType, CompactLayout, WebLink, ValidationRule, SharingReason, ListView, FieldSet | observed |
| Layout `layouts`/`layout`, CustomObjectTranslation `objectTranslations`/`objectTranslation`, Profile `profiles`/`profile`, PermissionSet `permissionsets`/`permissionset`; all `inFolder` false and `metaFile` false | observed |
| RecordType is only a child of CustomObject. `Translations` is absent from the org's `describeMetadata` | observed |
| `listMetadata` gives one `result` per component: `createdById`, `createdByName`, `createdDate`, `fileName` (`objects/X.object`), `fullName`, `id`, `lastModifiedById`, `lastModifiedByName`, `lastModifiedDate`, `namespacePrefix`, `type`, optionally `manageableState` | observed |
| Standard objects list with 1970-01-01 dates and an empty `id`; custom components carry real dates and ids | observed |
| A type with no components returns an empty `listMetadataResponse`; the CLI warns and exits 0 | observed |

### Could not observe

- A successful committing deploy, quick deploy, cancel and `deploy report`
  (nothing may commit), so the calls after a committed deploy and a result with
  `created true` for a real commit are unobserved (G35-02).
- A new custom object deploying: the trial org is at its custom-object limit,
  so success was observed only for children of `Account` (G35-02).
- Record type retrieval: the org has no record types (G35-02).
- REST retrieve, and the REST `testLevel` request shape (G35-03).
- Zip bytes in requests were redacted by the hook. The file shapes were
  rebuilt with the CLI's own local conversion.
- Profile file names, including Minimum Access (G35-01).

## Decisions

Designer's calls (the maintainer delegated every product decision), from the
plan and the spec. All are `assumed` as candidate choices unless the row says
otherwise.

### Plan decisions

| ID | Question | Decision |
| --- | --- | --- |
| D35-01 | Packages | `internal/mdapi` (pure), `internal/metadeploy` (engine, jobs), `internal/platform` (HTTP) |
| D35-02 | XML parsing | `encoding/xml` with `Strict`, a `CharsetReader` that only allows UTF-8, a refusal of any `<!DOCTYPE`, a depth limit of 64, and a 5 MB limit per file |
| D35-03 | Remainder format | The component's XML, as deployed, in `sc_setup.metadata_remainders.xml` (text) |
| D35-04 | Merge identity | Repeated elements are matched by their identity child: `fullName` (fields, recordTypes, listViews and so on), `object` / `field` / `recordType` / `layout` / `name` / `tab` / `application` / `apexClass` / `apexPage` for permission lists, `label` plus position for layoutSections. Anything else is matched by position |
| D35-05 | Worker | One goroutine per process, which drains jobs per tenant in `created_at` order and is woken by a channel. On startup, a job left InProgress becomes Failed with "The deployment was interrupted" |
| D35-06 | `testLevel` | Accepted and echoed. `runTestResult` has zero tests (observed shape, no tests run) |
| D35-07 | Problem type for stored items | `Info`. Acceptance step `metadata/cli-deploy` proves the CLI exits 0 with `ignoreWarnings=false`. If it doesn't, `problemType` is dropped and the text is kept (a one-line change, recorded on this page) |
| D35-08 | Assumed messages | Listed in the Messages table. All are `assumed` unless marked observed |

### Spec rulings (2026-12-07)

| Ruling | Decision |
| --- | --- |
| Locking | Validate without a lock, then apply in one short `ownerTx`, instead of one long transaction holding the global catalog lock. Dry runs never take the lock |
| Missing standard references | Stored, not applied. Missing custom references fail |
| Field types | Formulas are spotted by `<formula>`. Formulas and types with no column follow the existing Plan 27/28 stored-field path rather than failing |
| Layouts | Behavior and exact positions live in the remainder. `Body` is unchanged |
| Acceptance | Retrieve is checked with a "contains" rule. The `Translations` wildcard case with nothing stored returns nothing and no message |
| Remainders | One remainder per applied component replaces the per-object and per-layout ones |
| Versions | Only the URL version (`65.0`) is checked. The request `apiVersion` and the `package.xml` `<version>` are accepted as any well-formed version. Observed: the CLI sent 66.0 to an org at 68.0 |
| Profiles | The Minimum Access file name, percent-encoded names, standard profiles identified by their four seeded names, one default record type per object |
| `RecordTypeId` | Stays on an object after its last record type is deleted, so stored data isn't dropped |
| `describe/layouts/{recordTypeId}` | A real record type id of the object resolves to the profile's layout; other ids keep the 404. The existing test in `internal/platform/http_layouts_test.go` changes |
| `sharingModel` on a standard object | Retrieved from the Plan 34 org-wide default, where one exists |
| Scope | Record types beyond the brief's wording were offered to the maintainer as the middle option, before they delegated all decisions to the designer |

### Other stated constants

| Fact | Status |
| --- | --- |
| Stored text, exact: `Stored by SalesCompel and returned on retrieve; not applied.` | assumed (D35-07) |
| Deploy, retrieve, describeMetadata and listMetadata need `PermissionsModifyAllData` and `PermissionsApiEnabled` (SOAP `sf:INSUFFICIENT_ACCESS`, REST 403 `INSUFFICIENT_ACCESS`). Salesforce also accepts "Modify Metadata Through Metadata API Functions" (G35-06) | assumed |
| Limits: a 39 MB compressed zip (40894464 bytes), 400 MB uncompressed (419430400 bytes) and 10,000 files. Jobs are kept 30 days | documented for 400 MB and 10,000 files (REST deploy excerpt); assumed for 39 MB and the 30 days |
| Directory entries count toward the 10,000-file limit. The dry-run deploy reported five entries in `numberFiles` for three files and two folders. | assumed for limit enforcement; folder counting observed in b2 |
| Ids: deploy jobs `0Af`, retrieve jobs `09S` (observed); record types `012`; the Master record type is `012000000000000AAA` | observed for `0Af` and `09S`; assumed for the rest |
| The SOAP endpoint is `/services/Soap/m/65.0`, SalesCompel's choice | assumed |
| The CLI picks the URL version as the highest the org lists in `GET /services/data`. Not observed: the CLI used 68.0, the trial org's maximum, and no `GET /services/data` call was captured | assumed (unobserved) |
| The trial org's 404 `NOT_FOUND` on `GET .../tooling/sobjects/SourceMember/describe` was tolerated silently on the source-tracking retrieve path | observed |
| SalesCompel keeps answering that 404, because the CLI depends on it to skip source tracking | assumed |
| Profile mapping: `Admin` is System Administrator, `Standard` is Standard User, `ReadOnly` is Read Only; Minimum Access is `Minimum Access - Salesforce` | assumed |
| Profile deploy is an overlay: only entries in the file change; a new profile starts from the Minimum Access baseline (API 60+) | documented (excerpt) |

## Messages

| Case | Where | Text | Status |
| --- | --- | --- | --- |
| Invalid enum value | DeployMessage, parent component, line and column | `Error parsing file: '<value>' is not a valid value for the enum '<Enum>'` | observed |
| Other XML parse error | DeployMessage | `Error parsing file: <decoder message>` | assumed |
| Missing custom reference | DeployMessage | `In field: <element> - no <Type> named <Name> found` | observed for the pattern with a permission set referring to a missing custom object; other element names assumed |
| Unsupported change | DeployMessage | `SalesCompel cannot change <attribute> on an existing field yet` | assumed |
| Name field type change | DeployMessage | `Changing the name field type is not supported by SalesCompel` | assumed |
| Two defaults | DeployMessage | `Only one default record type is allowed per object` | assumed |
| Record type in use | DeployMessage | `This record type is in use and can't be deleted` | assumed |
| Delete missing component | DeployMessage, problemType Warning, success true | `No <Type> named: <Name> found` | assumed |
| Zip over the limits, unsafe path, no package.xml | `errorMessage`, status Failed | `The deployment package is invalid: <reason>` | assumed |
| Interrupted | `errorMessage` | `The deployment was interrupted` (deploy), `The retrieval was interrupted` (retrieve) | assumed |
| New profile without a licence | DeployMessage | `userLicense is required` | assumed |
| Unknown type on retrieve | RetrieveResult `messages` | `Entity type '<Type>' is not available in this organization` | observed |
| Missing member on retrieve | RetrieveResult `messages` | `Entity of type '<Type>' named '<Name>' cannot be found` | assumed |
| Bad RecordTypeId | REST 400 `INVALID_CROSS_REFERENCE_KEY`, fields `[RecordTypeId]` | `Record Type ID: this ID value isn't valid for the user: <id>` | documented (community excerpts); the inactive and other-object cases assumed |
| SOAP faults | `sf:INVALID_SESSION_ID`, `sf:UNSUPPORTED_API_VERSION`, `sf:INVALID_XML`, `sf:INVALID_ID_FIELD`, `sf:INSUFFICIENT_ACCESS`, `sf:UNKNOWN_EXCEPTION` | `Invalid Session ID found in SessionHeader: Illegal Session`, `Unsupported API version: <v>`, `Malformed request`, `Invalid id: <id>`, `Insufficient access to the Metadata API`, `Operation <op> is not supported by SalesCompel` | assumed (no fault was seen in the observation) |
| Stored component | DeployMessage success, problemType Info | `Stored by SalesCompel and returned on retrieve; not applied.` | assumed (D35-07) |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G35-01 | The Metadata API guide was not read directly: developer.salesforce.com returned 403 to automated fetches. Limits, wildcard rules, retrieve scoping of profiles, the `rollbackOnError` default and error texts rest on recall or excerpts. The facts tagged `assumed` above are this set | a person reads the guide, or observation on an org with spare custom objects |
| G35-02 | A committing deploy, a new custom object succeeding, record type retrieval, quick deploy and cancel were not observed (trial org at its custom-object limit; nothing may commit) | a disposable Developer Edition org |
| G35-03 | Quick deploy, cancelDeploy, readMetadata and the CRUD Metadata calls, REST retrieve | a later plan |
| G35-04 | Record type picklist limits and record type layout assignments are stored, not applied | a record type follow-up plan |
| G35-05 | RecordType is not writable through the data API | the same follow-up |
| G35-06 | "Modify Metadata Through Metadata API Functions" is not modelled; Modify All Data gates deploy | Plan 33 follow-up |
| G35-07 | Field types with no column (formulas, roll-ups and others), references to standard objects and fields SalesCompel lacks, and custom metadata, events, external objects and custom settings are stored, not applied | the plans that add them |
| G35-08 | Translations are stored, not shown in describe or the app | a translations plan |
| G35-09 | Tests are never run; `testLevel` is accepted and reports zero tests | Apex (roadmap section 5) |
| G35-10 | Changing an existing field's type, size, flags or reference, or removing or renaming picklist values, fails | a field-change follow-up |
| G35-11 | Layout item behavior (Required, Readonly) and exact cell positions live only in the remainder; the app uses field metadata | a layout follow-up |

## Field and type mapping

How each metadata type is handled. "Applied" means it takes effect. "Stored"
means it is saved verbatim in `sc_setup.metadata_components` and returned on
retrieve, and the deploy reports it with the stored text. Type names, file
directories and suffixes come from the observation and the jsforce schema.

| Type | Directory, suffix | Handling | Status |
| --- | --- | --- | --- |
| CustomObject | `objects`, `object` | Applied: custom objects (`__c`) are created from `label`, `pluralLabel`, `nameField` (Text or AutoNumber) and `sharingModel` (Private, Read, ReadWrite sets the Plan 34 default; other values stored). Existing objects update `label`, `pluralLabel`, the name field label and `description`. Other attributes and children that are not fields or record types (list views, compact layouts, validation rules, web links, field sets, business processes, sharing reasons, action overrides) are stored. Standard objects: custom fields and record types applied, everything else stored, never created or deleted | observed (shape), assumed (rules) |
| Standard objects SalesCompel lacks (for example Case, Task) | `objects`, `object` | Stored whole, custom fields included | assumed |
| Objects of other kinds (`__mdt`, `__e`, `__x`, `__b`, `__kav`, custom settings) | `objects`, `object` | Stored whole, not created | assumed (G35-07) |
| CustomField | child of `objects/X.object`, or `X.Field__c` | Applied when the Plan 27/28 builder has a column for the type. Stored: formulas (any element `<formula>`), Summary, Location, Html, EncryptedText, Hierarchy, ExternalLookup, IndirectLookup, MetadataRelationship, File and picklists with `valueSetName`. Existing fields: the label changes and new picklist values are added; description and help text are kept in the remainder; any other change fails. An invalid `<type>` fails as a parse error | observed (parse error, child reporting), assumed (rest) |
| RecordType | child `<recordTypes>`, or `X.DevName` | Applied: stored in `sc_setup.record_types` (prefix `012`). Business process and picklist values are stored. The first record type on an object adds `RecordTypeId` to it | observed (deploy success on `Account`), assumed (rest) |
| Profile | `profiles`, `profile` | Applied as an overlay on the Plan 33 profiles: `objectPermissions`, `fieldPermissions`, `recordTypeVisibilities`, the `userPermissions` Plan 33 models, and `layoutAssignments` without a record type. Everything else stored. A new name creates a custom profile with no permissions | documented (overlay), assumed (mapping) |
| PermissionSet | `permissionsets`, `permissionset` | Applied: the same overlay on Plan 33 permission sets; `label` required; creation allowed. `tabSettings` and the like stored. No `layoutAssignments` and no default record type | observed (deploy success), documented (schema) |
| Layout | `layouts`, `layout` | Applied: translated into the Plan 36 layout body without changing `Body` or its version. Behavior, blank spaces, non-field items, unknown standard fields and exact positions stay in the remainder. Sections with more than two columns are laid out in two | observed (file shape), assumed (rules) |
| CustomObjectTranslation | `objectTranslations`, `objectTranslation` | Stored (G35-08) | observed (one retrieved) |
| Translations | `translations`, `translation` | Stored (G35-08). Not available in the trial org, so a wildcard retrieve returns the "not available" message there; SalesCompel lists it in describeMetadata and returns nothing and no message when nothing is stored | observed (unavailable in org), assumed (SalesCompel behavior) |
| Any other type (ApexClass, Flow, CustomLabels and so on) | per `describeMetadata` | Stored | assumed |
| Destructive changes | `destructiveChangesPre.xml`, `destructiveChanges.xml`, `destructiveChangesPost.xml` | Custom objects and fields are deleted through the existing deletes; a record type only if no record uses it; a permission set only if unassigned; a custom profile only if no user has it; a layout only if unassigned; a stored component is removed. Deleting a missing component is a Warning | documented (`destructiveChanges.xml` only, excerpt); assumed (`destructiveChangesPre.xml` and `destructiveChangesPost.xml`, recalled, and the rules) |

Deploy order: `destructiveChangesPre.xml`, custom objects, fields, record
types, layouts, permission sets, profiles, stored types, then
`destructiveChanges.xml` and `destructiveChangesPost.xml` (assumed).

Record types at the data level (assumed unless noted):

- `RecordType` object fields: Id, Name, DeveloperName, Description,
  SobjectType, IsActive, BusinessProcessId (null), NamespacePrefix (null) and
  the audit fields. Read-only through the data API (G35-05).
- `RecordTypeId` appears on an object once it has a record type; omitted on
  create, it takes the user's profile default, otherwise null (Master).
- describe `recordTypeInfos` lists Master (`012000000000000AAA`, `master
  true`, always) and every record type with `active`, `available`,
  `defaultRecordTypeMapping`, `developerName`, `name`, `recordTypeId` and
  `urls.layout`. The field names other than `urls.layout` are `documented` (excerpt); `urls.layout`, the Master entry
  and the default rules are `assumed`.

## Acceptance evidence

Full acceptance passed in CI on the merged plan branch ([run 47838795308](https://github.com/occupysaas/salescompel/actions/runs/47838795308), 2026-12-07; the browser group passed on a rerun after a one-off search journey timeout). The [client steps](../../compat/clients/node/src/candidate-metadata.ts),
the [fixture project](../../compat/fixtures/plan-35) (`sourceApiVersion` 65.0, with
`bad/` holding the invalid-type field) and the
[browser journeys](../../web/test/record-types.spec.ts) are written, but they run
in CI only; this table will record the run URL and result after the plan branch
is pushed. Every step uses names starting `Compat_P35_` and deletes them with a
destructive deploy (`destructiveChangesPost.xml`) afterwards. The fixture's Admin
profile overlay only names the synthetic object, so nothing already in the profile
changes. Deleting the object removes the permission rows, but the stored Admin remainder still holds the `Compat_P35_*` entries and they return on retrieve until a later profile deploy overwrites them (assumed behaviour).

| Step or journey | What it proves |
| --- | --- |
| `metadata/cli-deploy` | Deploys a custom object with a text field, a picklist field and a record type, a permission set, a layout, an Admin profile overlay and two stored components. describe, SOQL and the layout then show the result. The CLI exits 0 with `ignoreWarnings` false although the stored components carry `Info`. Decides D35-07 |
| `metadata/cli-retrieve` | Retrieves the same manifest; every retrieved file contains what was deployed. A `Translations` wildcard with nothing stored returns nothing and no message; an unknown type gives the "not available" message |
| `metadata/cli-failed-deploy` | One good field and one invalid field type: CLI exit 1, the observed problem text, nothing from the package exists afterwards |
| `metadata/cli-dry-run` | `--dry-run` succeeds and changes nothing |
| `metadata/rest-deploy` | The same deploy over REST (`org-metadata-rest-deploy` set in the project's local config only) |
| `metadata/jsforce` | jsforce `metadata.deploy`, `checkDeployStatus`, `retrieve`, `describe`, `list`; a non-admin is refused |
| `metadata/python-record-type` | simple-salesforce creates records with and without `RecordTypeId`; the invalid-id refusal |
| `record type journey en_US`, `record type journey iw` | New asks for the record type in a modal; the record shows it |

## Sources

Accessed 2026-12-07. The Metadata API Developer Guide pages refused the
automated reader with HTTP 403 (G35-01), so they are cited as the pages the
excerpts came from and are `reverify`. No proprietary source, client
implementation or UI asset was read.

- Metadata API Developer Guide, pages on deploy, DeployResult,
  checkRetrieveStatus, retrieve, REST deploy, Profile, PermissionSet, layouts,
  RecordType, CustomObjectTranslation, Translations and package.xml, at
  `developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/` (search
  excerpts only).
- REST deploy page, `developer.salesforce.com/docs/platform/api-metadata/guide/meta-rest-deploy.html` (excerpt).
- describeSObjects result page for `recordTypeInfos`, `developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_describesobjects_describesobjectresult.htm` (excerpt).
- jsforce public metadata schema and client code (MIT), `github.com/jsforce/jsforce`, `src/api/metadata/schema.ts` and `src/api/metadata.ts`.
- Community posts quoting the invalid record type message (excerpts).
- The black-box observation of 2026-12-07 described above.

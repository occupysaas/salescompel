# Plan 35 — Metadata deploy and retrieve subset: design

Issue: [#25](https://github.com/occupysaas/salescompel/issues/25).
Brief: [docs/paths/plan-35-metadata-subset.md](../../paths/plan-35-metadata-subset.md).
Roadmap: §3, Plan 35. Status: written 2026-12-07. The maintainer delegated every
product decision ("do what you recommend based on their documentation and
observed behavior"), so each decision below is marked as the designer's call.

## Intent

An administrator moving off Salesforce points the unmodified Salesforce CLI at
SalesCompel and runs `sf project deploy start` and `sf project retrieve start`.
Custom objects, custom fields, record types, profiles, permission sets and page
layouts take effect. Every other component in the package is kept and handed
back on retrieve, and the deploy result says it was kept but not applied. A
failed deploy leaves the org exactly as it was.

This plan unblocks Plans 44–46 (dry-run report, data load, reconciliation),
which together make the migration path.

**Goals**

- `sf project deploy start` (source format and `--metadata-dir`), `--dry-run`,
  and `sf project retrieve start` (by `-m` and by manifest) work end to end.
- The SOAP Metadata API calls the CLI makes, plus the REST deploy alternative.
- Record types become real: a `RecordType` object, `RecordTypeId` on records of
  objects that have record types, and `recordTypeInfos` in describe.
- A failed deploy, and every dry run, changes nothing.

**Non-goals** (later plans or gaps)

- Source tracking, scratch orgs, sandboxes, packages (roadmap §5).
- Quick deploy (`deployRecentValidation`), `cancelDeploy` of a running deploy,
  `readMetadata`/`createMetadata`/CRUD Metadata calls, REST retrieve.
- Running Apex tests (`testLevel` is accepted and reports zero tests).
- Record type picklist limits, record type page-layout assignment, translations
  taking effect. They are stored and returned.

**Anti-goals** (failure even if it technically works)

- A deploy that half-applies with `rollbackOnError=true`.
- A deploy that reports success for a component SalesCompel silently dropped:
  everything is either applied, stored (and reported as stored), or failed.
- Any path that lets one tenant read or write another tenant's metadata, or
  lets a user without Modify All Data deploy or retrieve.
- Parsing that a hostile zip or XML file can use to escape paths, expand
  entities or exhaust memory.

## Evidence

- **Observation (Task 1, done 2026-12-07):** an unmodified `sf` 2.160.6 against
  the reference trial org (Base Edition). Its HTTP traffic was captured
  black-box. Retrieve, dry-run deploy, a failing deploy, `--metadata-dir`,
  `deploy validate`, the REST deploy option and the list commands were all
  recorded, and nothing was committed. The findings go into
  `docs/compat/plan-35-metadata-subset.md` (Task 1 of the plan), with org
  identifiers removed.
- **Documentation:** developer.salesforce.com refused automated fetches (HTTP
  403) during design. Facts come from search excerpts of the Metadata API
  Developer Guide and from jsforce's public metadata schema (MIT). This is gap
  G35-01; the compat page lists every fact that rests on recall.
- **CLEAN_ROOM.md:** the Salesforce CLI, its plugins and source-deploy-retrieve
  are black boxes. Their source is not read, even though it is open.

### What the CLI does (observed)

| Command | Calls |
| --- | --- |
| `sf org list metadata-types` | SOAP `describeMetadata` |
| `sf org list metadata -m T` | SOAP `listMetadata` |
| `retrieve start` (source format) | `GET /services/data/vNN/tooling/sobjects/SourceMember/describe` (404 tolerated), then SOAP `retrieve`, then `checkRetrieveStatus` every ~1.1 s until done |
| `retrieve start` (manifest, metadata format) | the same without the SourceMember probe |
| `deploy start` / `--dry-run` / `--metadata-dir` | SOAP `deploy` (zip + DeployOptions), then `checkDeployStatus includeDetails=true` every ~1.1 s |
| `deploy start` with `org-metadata-rest-deploy=true` | `POST /services/data/vNN/metadata/deployRequest` (multipart `file` + `entity_content`), then `GET .../deployRequest/{id}?includeDetails=true` |

- SOAP goes to `POST /services/Soap/m/{version}`, where the version is the
  highest the org lists in `GET /services/data`. For SalesCompel that is 65.0.
  The session id is in the `SessionHeader`, not a bearer header.
- Problems never come back as SOAP faults. They come back inside a normal
  result.
- A deploy parse error is reported against the parent file and type, with line
  and column. For example: CustomObject `Account`, `objects/Account.object`,
  "Error parsing file: 'NotARealType' is not a valid value for the enum
  'FieldType'".
- `package.xml` always appears as a component success with an empty
  `componentType`, and is not counted in the totals.
- On retrieve, a type the org lacks is only a `messages` entry ("Entity type
  'X' is not available in this organization"), and `success` stays true.
- Ids: deploy `0Af`, retrieve `09S`.

## Approaches considered

1. **Synchronous deploy inside the SOAP call.** The `deploy` response is
   already final. This is simple, but the CLI expects `done=false` and polls
   anyway, and a large deploy would hold an HTTP request open past proxy
   timeouts.
2. **Job row plus an in-process worker (chosen).** `deploy` and `retrieve`
   store a job and return `Queued`. A worker goroutine validates it, then
   applies it in one short transaction. The status calls read the row. This matches the observed
   protocol and survives slow deploys. A server restart marks unfinished jobs
   Failed ("The deployment was interrupted").
3. **A separate worker process.** The server queues the job, and a separate
   process applies it.

Designer's call: **3**. Approach 2 was the first choice, but the running
server connects only with the limited records and identity roles
(`internal/platform/runtime.go`, which checks them in
`runtime_privileges.go`) and cannot run catalog DDL. Today only the admin
CLI, using the owner database URL, creates objects and fields. Giving the
server owner credentials would undo that boundary.

- The server inserts a job row and sends `NOTIFY sc_metadata_jobs`. It
  answers the status calls from the job row.
- `salescompel metadata worker` runs with the owner database URL. It listens
  on that channel, polls every second as a fallback, and validates and
  applies jobs as described below.
- Operators run the worker beside the server. The acceptance setup starts it
  too.

## Design

### Endpoints

- `POST /services/Soap/m/65.0`, `text/xml`, with these operations:
  `describeMetadata`, `listMetadata`, `deploy`, `checkDeployStatus`,
  `retrieve` and `checkRetrieveStatus`. Any other operation gets the SOAP
  fault `sf:UNKNOWN_EXCEPTION`, "Operation X is not supported by SalesCompel"
  (assumed).
- Errors before an operation runs are SOAP faults, with assumed texts:
  - a missing or invalid session gives `sf:INVALID_SESSION_ID`;
  - a version other than 65.0 gives `sf:UNSUPPORTED_API_VERSION`;
  - malformed XML gives `sf:INVALID_XML`;
  - an unknown async id in a status call gives `sf:INVALID_ID_FIELD`.
- `POST /services/data/v65.0/metadata/deployRequest` takes multipart: the zip
  part `file`, and the JSON part `entity_content` or `json` (both accepted). It
  returns 201 with `{id, deployOptions, deployResult, validatedDeployRequestId}`.
- `GET /services/data/v65.0/metadata/deployRequest/{id}?includeDetails=true`
  returns the same shape. In REST, every nullable key is present as null
  (observed).
- `GET .../tooling/sobjects/SourceMember/describe` keeps answering 404
  `NOT_FOUND`. Add a test pinning this, because the CLI depends on it to skip
  source tracking.
- **Access:** the caller must have `PermissionsModifyAllData` and
  `PermissionsApiEnabled`, or deploy and retrieve are refused.
  - On SOAP this is the fault `sf:INSUFFICIENT_ACCESS`; on REST, 403
    `INSUFFICIENT_ACCESS`.
  - Salesforce also accepts "Modify Metadata Through Metadata API Functions",
    which SalesCompel doesn't model (G35-06).
- **Isolation:** each tenant sees only its own jobs and components. A job id
  from another tenant behaves like an unknown id.

### Jobs

- The table `sc_setup.metadata_jobs` holds:
  - id (`0Af` or `09S`), tenant, kind, the user who created it;
  - status, options, the result as XML-neutral JSON, the zip for a retrieve
    result;
  - created, started and completed timestamps.
- Status runs Pending → InProgress → Succeeded, SucceededPartial or Failed.
  While running, `stateDetail` reads "Processing Type: X".
- Jobs run one at a time per tenant, in arrival order. Only the short apply
  phase takes the global catalog lock (see "Validate first, then apply").
- Jobs are kept for 30 days (assumed, documented) and removed lazily.
- **Limits** (from the documented Metadata API limits, recall; G35-01): a 39 MB
  compressed zip, 400 MB uncompressed and 10,000 files. A bigger deploy fails
  as a whole with `errorMessage` and status Failed.

### Deploy engine

- **Parsing:**
  - Read the zip, then `package.xml`, then each listed component.
  - Both layouts are accepted: files at the root (`singlePackage=true`) and one
    top folder (`false`).
  - XML is read without DTDs or entities, with depth and size bounds.
  - Paths are normalized; `..`, absolute paths and duplicate entries fail the
    deploy.
  - A parse error is reported like Salesforce's: against the parent component,
    with line and column.
- **Order:** custom objects, then fields, then record types, then layouts, then
  permission sets, then profiles, then stored types, then
  `destructiveChanges.xml` / `destructiveChangesPost.xml`.
  `destructiveChangesPre.xml` runs first.
- **Validate first, then apply** (designer's call after the builder check).
  The catalog lock is one global advisory key, and record transactions and
  catalog loads take its shared side. Holding it for a whole deploy would stop
  every tenant, so the deploy runs in two phases:
  1. **Validate, with no lock and no DDL.** Parse every file and check every
     component against a catalog snapshot plus the components earlier in the
     same package. This produces the full list of successes and failures.
  2. **Apply in one short transaction.** Phase 2 runs only when phase 1 allows
     it, inside the existing `ownerTx` (global lock, 5 s lock timeout), with
     `tx`-taking variants of the admin functions. The catalog revision bumps
     once, on commit.
- **What runs when:**
  - `checkOnly` stops after phase 1, so a dry run never locks anything or runs
    DDL.
  - With `rollbackOnError=true` (what the CLI sends), any phase 1 failure
    gives status Failed, `numberComponentsDeployed` 0, all failures listed,
    and no phase 2.
  - With `false`, phase 2 applies only the components that passed, giving
    status SucceededPartial.
  - If phase 2 itself fails (a race, a database error), the transaction rolls
    back, the job is Failed, and `errorMessage` says why.
- **Progress:** `stateDetail` and status updates are written to the job row on
  their own connection, outside the apply transaction, so the status calls can
  see them.
- **One server:** a restart marks unfinished jobs Failed. This assumes one
  server instance, as everything else does today.
- **Result:** `DeployResult` and `DeployMessage` match the observed fields:
  - `componentSuccesses` and `componentFailures` carry `changed`, `created`,
    `deleted`, `componentType`, `fullName`, `fileName`, `problem`,
    `problemType`, `lineNumber`, `columnNumber` and `success`;
  - `runTestResult` has zero tests;
  - children such as fields and record types are reported under the parent
    file `objects/X.object`;
  - `package.xml` is a success with an empty type.
- **Stored components:** a component of a type SalesCompel does not apply is
  saved verbatim and reported as a success whose `problem` reads "Stored by
  SalesCompel and returned on retrieve; not applied." (designer's call).
  - `problemType` is `Info` if the CLI accepts it with `ignoreWarnings=false`
    and still exits 0. Otherwise no `problemType` is set and the text alone
    remains. The acceptance step decides which.
  - A Warning would make the CLI's default deploy fail, so it is not used.

### Types

**Applied (they take effect):**

- **CustomObject**
  - A custom object (`__c`) is created if missing, from `label`,
    `pluralLabel`, `nameField` (Text or AutoNumber) and `sharingModel`.
  - `sharingModel` Private, Read or ReadWrite sets the Plan 34 org-wide
    default. Other values are stored.
  - On an existing object, `label`, `pluralLabel`, the name field label and
    `description` are updated.
  - Changing the name field's type fails, with "Changing the name field type
    is not supported by SalesCompel" (assumed).
  - Other object attributes (`deploymentStatus`, `enable*`, `visibility` and
    so on) are stored.
  - Children that are neither fields nor record types (list views, compact
    layouts, validation rules, web links, field sets, business processes,
    sharing reasons, action overrides) are stored, as children of the object.
  - **Standard objects:**
    - custom fields and record types are applied;
    - other attributes and standard-field entries are stored;
    - they are never created or deleted.
- **CustomField** (a child of `objects/X.object`, or listed as `X.Field__c`)
  - A field whose type the Plan 27/28 builder makes a column for is created
    through that builder.
  - **Spotting a formula:** a field with a `<formula>` element is a formula,
    whatever its `<type>` (Text, Number, Checkbox and so on carry the result
    type).
  - **Stored instead of created:** formulas, `Summary` (RollupSummary),
    `Location` (Geolocation), `Html` (RichTextArea) and `EncryptedText` are
    kept through the existing Plan 27/28 stored-field path
    (`CreateStoredField`, `sc_catalog.artifacts`). They get no column and are
    not described, which is the decision those plans already shipped. Each is
    reported with the "Stored ..." text.
  - Any other valid type with no column kind (Hierarchy, ExternalLookup,
    IndirectLookup, MetadataRelationship, File and so on) is stored the same
    way.
  - Picklists using a global value set (`valueSetName`) are stored, not
    created.
  - **Existing fields:**
    - the label changes, through a new `tx` variant that updates the field
      label;
    - new picklist values are added;
    - description and help text are kept in the field's remainder (below) and
      returned on retrieve, but not shown in describe;
    - any other changed attribute (type, length, precision, scale,
      required/unique flags, removed or renamed picklist values, reference
      target) fails with "SalesCompel cannot change X on an existing field
      yet" (assumed).
  - An invalid `<type>` value fails as a parse error, exactly as observed.

**References to standard objects and fields SalesCompel doesn't have.**
Profiles, permission sets and layouts retrieved from a real org reference
standard fields such as `Account.AccountNumber`, `Rating`, `ParentId` and
`Jigsaw`, which SalesCompel lacks. The rule (designer's call):

- An entry that references a **standard** object or field SalesCompel lacks
  is not applied. It stays in the component's remainder and comes back on
  retrieve. The component is still a success, with the "Stored ..." text
  naming what was kept.
- A reference to a missing **custom** component (`__c`) is a real error, with
  "In field: X - no Y named Z found" (pattern recalled, assumed).
- A `CustomObject` file for a standard object SalesCompel doesn't have
  (`Case`, `Task` and so on) is stored whole, its custom fields included.
- Objects of other kinds are stored whole and not created: `__mdt`, `__e`,
  `__x`, `__b`, `__kav`, and `__c` objects with `customSettingsType`.

**Remainders.** Every applied component keeps the XML it was last deployed
with, in `sc_setup.metadata_remainders` (tenant, type, full name, XML).

- On retrieve, SalesCompel generates the XML from live state and merges it
  over the remainder: live values win for everything SalesCompel applies, and
  the remainder supplies everything else. Merging is keyed by element
  identity (a field's name, a permission's object, field or name), so edits
  made outside metadata deploy are reflected.
- This one mechanism replaces the per-object and per-layout remainders
  described elsewhere in this document.
- **RecordType** (a child `<recordTypes>`, or `X.DevName`)
  - Stored in the new `sc_setup.record_types` table (prefix `012`): the
    object, developer name, label, description, active flag, business process
    (stored) and picklist values (stored).
  - The first record type on an object adds a `RecordTypeId` field to that
    object, in the same way custom fields add columns.
- **Profile**
  - Maps to the Plan 33 profiles. Designer's call, with the mapping recorded
    on the compat page:
    - `Admin` is System Administrator;
    - `Standard` is Standard User;
    - `ReadOnly` is Read Only;
    - Minimum Access uses the name listMetadata shows for it on the reference
      org.
  - The deploy is an overlay (documented): only entries in the file change.
    `objectPermissions`, `fieldPermissions` and `recordTypeVisibilities` are
    applied.
  - `userPermissions` that Plan 33 models are applied; other permission names
    are stored.
  - `layoutAssignments` without a record type go to the Plan 36 layout
    assignments. Those with a record type are stored (G35-04).
  - Everything else is stored: tabs, apps, classes, pages, login hours, IP
    ranges and the rest.
  - A new profile name creates a custom profile with no permissions, the
    documented Minimum Access baseline, and needs `userLicense` (stored).
    Profiles are read-only through the data API (D33-31); deploy writes them
    through the owner path, as the seed does.
  - **File names:** a profile's full name is its name, percent-encoded the way
    Salesforce encodes file names (`:` becomes `%3A`, and so on), and is
    decoded on deploy. The Minimum Access mapping is `Minimum Access -
    Salesforce`, recalled and assumed: the observation didn't record profile
    names.
  - The four seeded profiles are the standard ones, identified by name, and
    are never deleted.
  - **Default record type:** each profile has at most one default per object.
    Deploying a new default clears the old one. Two defaults for one object in
    the same file fail with "Only one default record type is allowed per
    object" (assumed).
  - A reference to a missing custom object, field, layout or record type
    fails, with "In field: X - no Y named Z found" (pattern recalled, assumed).
    Missing standard references follow the rule above.
- **Record type visibility storage:** the new table
  `sc_setup.record_type_visibilities` (tenant, permission set id, record type
  id, visible, is default) belongs to the permission set. A profile's entries
  live on its profile-owned set, and only those may be the default.
- **PermissionSet**
  - The same overlay against Plan 33 permission sets. `label` is required.
  - Creating one is allowed.
  - `tabSettings` and the like are stored.
  - It has no `layoutAssignments` and no default record type.
- **Layout**
  - Translated into the Plan 36 layout body (sections, rows, related lists)
    without changing `Body` or its version.
  - **Rows:** a one-column section keeps its fields in order. A two-column
    section is zipped row by row from its left and right column items, so a
    shorter column leaves the row with one field if `Body` allows that.
    Otherwise the field moves to the next free cell, and the remainder keeps
    the exact positions.
  - **Dropped from the body, kept in the remainder:** blank spaces, items
    that aren't fields, and fields SalesCompel lacks (standard ones, per the
    rule above).
  - A section with more than two columns is laid out in two in reading order.
  - **Behavior** (Edit, Required, Readonly) stays in the remainder. Describe
    keeps working out required and editable from field metadata, as it does
    today.
  - On retrieve, fields removed with `salescompel layout` disappear and fields
    added with it appear. They take Edit behavior, at their position in the
    body.
  - A reference to a missing custom field fails.

**Stored only:**

- CustomObjectTranslation, Translations, and every type SalesCompel doesn't
  know (ApexClass, Flow, CustomLabels and so on).
- The table `sc_setup.metadata_components` holds the tenant, type, full name,
  path, content, hash, and modified by and date.

**Destructive changes:**

- Custom objects and custom fields are deleted through the existing deletes.
- A record type is deleted only if no record uses it. Otherwise it fails with
  "This record type is in use and can't be deleted" (assumed).
- A permission set is deleted only if it is unassigned.
- A custom profile is deleted only if no user has it; standard profiles never
  are.
- A layout is deleted only if it is unassigned.
- A stored component is removed.
- Deleting a missing component gives the Warning "No T named: X found"
  (recalled). This is the only case that uses Warning.

### Retrieve

- Builds the zip from what exists:
  - applied types are generated from the catalog and setup tables, plus their
    stored remainder;
  - stored types come back verbatim;
  - `fileName` is prefixed `unpackaged/`, and `package.xml` is listed as a
    `Package` file (observed).
- **Wildcards** (recall, assumed):
  - `*` on CustomObject returns custom objects only; standard objects must be
    named.
  - `*` works for the other types.
- A missing named member, or a type that isn't in describeMetadata, is a
  `messages` entry, and success stays true (observed). A wildcard on a known
  but empty type returns nothing and no message (observed for RecordType).
- **Versions:** the request's `apiVersion` and the `package.xml` `<version>`
  are accepted as any well-formed version and not checked. The CLI sent the
  project's 66.0 to an org at 68.0. The retrieved `package.xml` echoes the
  requested version. Only the URL version is checked. The acceptance project
  pins `sourceApiVersion` to 65.0.
- Profiles and permission sets include object, field, layout and record type
  entries only for components in the same retrieve package. User permissions
  and stored entries are always included (recalled rule, assumed).
- Standard fields of a standard object are listed by `fullName`, with their
  stored attributes.

### describeMetadata and listMetadata

- describeMetadata returns these types, with the directory, suffix and child
  names observed:
  - the applied types (CustomObject, with children CustomField, RecordType and
    the stored child types), Layout, Profile and PermissionSet;
  - CustomObjectTranslation and Translations;
  - every type the tenant has stored components for.
- listMetadata returns one entry per component.
  - Standard objects show 1970-01-01 dates and an empty id (observed).
  - A type with nothing returns an empty response.

### Record types at the data level

- **The `RecordType` object** can be read through SOQL, REST and describe. Its
  fields are Id, Name, DeveloperName, Description, SobjectType, IsActive,
  BusinessProcessId (null), NamespacePrefix (null) and the audit fields.
  - It is not writable through the data API in this plan (G35-05).
  - Everyone with API access can read it, as on Salesforce.
- **`RecordTypeId`** appears on an object once it has at least one record type.
  It can be filtered, created and updated, and is a reference to RecordType.
  - Omitted on create, it gets the user's default for that object (the profile
    `recordTypeVisibilities` default), and otherwise stays null (Master).
  - An id that is inactive, belongs to another object, or isn't visible to the
    user through their profile or a permission set gives HTTP 400
    `INVALID_CROSS_REFERENCE_KEY`, "Record Type ID: this ID value isn't valid
    for the user: {id}", on fields `[RecordTypeId]`. The text comes from public
    excerpts; the cases are assumed.
- **Describe `recordTypeInfos`:**
  - Master (`012000000000000AAA`, `master: true`) is always listed.
  - Every record type of the object is listed, with `active`, `available`
    (active and visible to the caller), `defaultRecordTypeMapping`,
    `developerName`, `name`, `recordTypeId` and
    `urls.layout = /services/data/v65.0/sobjects/X/describe/layouts/{id}`.
  - Master is `available` only when the caller has no available custom record
    type (assumed).
  - `describe/layouts/{recordTypeId}` returns the profile's layout; record
    types don't change the layout (G35-04).
- **App:** when the user has more than one available record type, the record
  page shows Record Type, and New first asks which one, in a standard modal
  that follows `docs/ui-ux.md`.
  - With exactly one, or none, there is no question.
  - Strings are localized in all five catalogs.

### OpenAPI

- The SOAP endpoint is described as a `text/xml` POST with `x-source`
  provenance, documenting the operations listed above.
- The REST deploy endpoints and the `RecordType` object follow the existing
  patterns.

## Acceptance (unmodified clients, CI only)

| Step | Client | What it proves |
| --- | --- | --- |
| `metadata/cli-deploy` | sf CLI (source format) | Deploys a custom object with a text field, a picklist field and a record type, a permission set granting them, a layout, an Admin profile overlay, and two stored components (a CustomObjectTranslation and a CustomLabels file). describe, SOQL and the layout then show the result. |
| `metadata/cli-retrieve` | sf CLI | Retrieves the same manifest. Every retrieved file **contains** what was deployed: every element deployed appears with the same value, list order ignored. Extra elements are allowed, because profiles and permission sets carry more than a partial overlay deployed. A `Translations` wildcard with nothing stored returns nothing and no message, like the observed empty RecordType. A type SalesCompel has never heard of gives the "not available" message. |
| `metadata/cli-failed-deploy` | sf CLI | A package with one good field and one invalid field type fails, CLI exit 1, the observed problem text; nothing from the package exists afterwards. |
| `metadata/cli-dry-run` | sf CLI | `--dry-run` succeeds and changes nothing. |
| `metadata/rest-deploy` | sf CLI with `org-metadata-rest-deploy` | The same deploy over REST. |
| `metadata/jsforce` | jsforce `metadata.deploy`, `checkDeployStatus`, `retrieve`, `describe`, `list` | Raw result shapes; a non-admin is refused. |
| `metadata/python-record-type` | simple-salesforce | Creates records with and without RecordTypeId; the invalid-id refusal. |
| `record type journey en_US`, `iw` | Playwright | New asks for the record type in a modal; the record shows it. |

## Gaps (recorded, not blockers)

| Gap | What | Closes with |
| --- | --- | --- |
| G35-01 | Metadata API guide not read directly (403 to automated fetches). Limits, wildcard rules, retrieve scoping of profiles and error texts rest on recall or excerpts | a person reads the guide, or observation on an org with spare custom objects |
| G35-02 | A committing deploy, a new custom object succeeding, record type retrieval, quick deploy and cancel were not observed (trial org at its custom-object limit; nothing may commit) | a disposable Developer Edition org |
| G35-03 | Quick deploy, cancelDeploy, readMetadata and the CRUD Metadata calls, REST retrieve | a later plan |
| G35-04 | Record type picklist limits and record type layout assignments are stored, not applied | a record type follow-up plan |
| G35-05 | RecordType is not writable through the data API | the same follow-up |
| G35-06 | "Modify Metadata Through Metadata API Functions" is not modelled; Modify All Data gates deploy | Plan 33 follow-up |
| G35-07 | Field types with no column (formulas, roll-ups and others), references to standard objects and fields SalesCompel lacks, and custom metadata, events, external objects and custom settings are stored, not applied | the plans that add them |
| G35-10 | Changing an existing field's type, size, flags or reference, or removing or renaming picklist values, fails | a field-change follow-up |
| G35-12 | Opportunity `StageName` and Lead `Status` picklist values are stored, not applied, because they live in the stage and status setup tables | the existing CLI, or a follow-up |
| G35-11 | Layout item behavior (Required, Readonly) and exact cell positions live only in the remainder; the app uses field metadata | a layout follow-up |
| G35-08 | Translations are stored, not shown in describe or the app | a translations plan |
| G35-09 | Tests are never run; `testLevel` is accepted and reports zero tests | Apex (roadmap §5) |

## Builder-check rulings (2026-12-07)

The maintainer delegated these calls, so the designer made them:

1. **Locking:** validate without a lock, then apply in one short `ownerTx`,
   instead of one long transaction holding the global catalog lock. Dry runs
   never take the lock.
2. **Missing standard references** are stored, not applied. Missing custom
   references fail.
3. **Field types:** formulas are spotted by `<formula>`. Formulas and types
   with no column follow the existing Plan 27/28 stored-field path rather than
   failing.
4. **Layouts:** behavior and exact positions live in the remainder; `Body` is
   unchanged.
5. **Acceptance:** retrieve is checked with a "contains" rule, and the
   Translations wildcard case was fixed.
6. **Remainders:** one remainder per applied component replaces the
   per-object and per-layout ones.
7. **Versions:** only the URL version is checked.
8. **Profiles:** the Minimum Access file name, percent-encoded names, standard
   profiles identified by their four seeded names, and one default record
   type per object.
9. **`RecordTypeId` stays** on an object after its last record type is
   deleted, so stored data isn't dropped.
10. **`describe/layouts/{recordTypeId}`:** the test pinning it to 404
    (`internal/platform/http_layouts_test.go`) changes. A real record type id
    of the object resolves to the profile's layout, and other ids keep the
    404.
11. **`sharingModel` on a standard object** is retrieved from the Plan 34
    org-wide default, where that exists.
12. **Scope:** record types beyond the brief's wording were offered to the
    maintainer as the middle option, before they delegated all decisions to
    the designer. The #25 claim was released and taken by the maintainer on
    2026-12-07.

## Left to the builder

- Exact Go package boundaries: a likely `internal/mdapi` for the zip, XML,
  types and engine, and `internal/platform` for the endpoints.
- The XML struct shapes, from the observed files and jsforce's schema.
- How the Layout remainder is merged.
- The migration number, taken at merge time.
- Profile and permission set references to stored components (for example
  `classAccesses`) are not checked.

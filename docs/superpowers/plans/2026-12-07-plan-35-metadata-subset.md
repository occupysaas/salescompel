# Plan 35 — Metadata Deploy and Retrieve Subset Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `sf project deploy start` and `sf project retrieve start` run
against SalesCompel unmodified. Custom objects, custom fields, record types,
profiles, permission sets and layouts take effect; everything else is stored
and returned. Record types also become real at the data level.

**Architecture:**
- **`internal/mdapi`** is pure and touches no database. It holds the zip
  reader, the `package.xml` and component XML, an XML tree with merge, and
  the result types with their SOAP and REST encodings.
- **`internal/metadeploy`** is the engine:
  - deploy validates without the catalog lock, then applies in one short
    `ownerTx`;
  - retrieve generates XML from live state and merges it over each
    component's remainder;
  - jobs live in a table and run on an in-process worker.
- **`internal/platform`** serves the SOAP endpoint (`/services/Soap/m/65.0`)
  and the REST `metadata/deployRequest` endpoints.
- **Record types** are a new setup object, plus a `RecordTypeId` reference
  added to an object with its first record type.

**Tech Stack:** Go 1.25, PostgreSQL 17 with forced RLS, pgx v5, the Go
standard library `archive/zip` and `encoding/xml` (no new Go module), Vue 3 /
TypeScript, vue-i18n, Salesforce CLI, JSforce, simple-salesforce.

**Spec:** [Plan 35 design](../specs/2026-12-07-plan-35-metadata-subset-design.md).
The maintainer delegated every product decision on 2026-12-07; the
"Builder-check rulings" section is binding. Issue #25.

**Evidence:** the observation notes from 2026-12-07, which Task 1 turns into
the compat page:
- `/tmp/claude-1000/-mnt-nvme2-code-salescompel/2c13bcb2-baa2-47bc-8b84-919fc2136781/scratchpad/p35/cli-observation.md`
- `docs-research.md` in the same folder, plus `retrieved/`

## Global Constraints

- **Clean room:** never read Salesforce CLI, plugin or source-deploy-retrieve
  source (CLEAN_ROOM.md). jsforce's public schema and the observed traffic
  are the shape sources.
- **No identifiers:** never commit an org id, instance hostname, username,
  session or token. Fixtures are synthetic.
- **Migration:** `internal/migration/migrations/00NN_metadata.sql`, forward
  only, with an upgrade test. `00NN` is the next free number at merge time
  (0019 today).
- **RLS** is forced on every new table, with a tenant policy (WITH CHECK) and
  an isolation test.
- **File size:** no source file over 500 lines
  (`sh scripts/check-file-size.sh`).
- **Commits:** DCO `git commit -s`, and the message carries `Refs #25`.
- **API version:** the URL version is only `65.0`. The request `apiVersion`
  and the `package.xml` `<version>` are not checked.
- **Stored text, exact:** `Stored by SalesCompel and returned on retrieve; not applied.`
- **Access:** deploy, retrieve, describeMetadata and listMetadata need
  `PermissionsModifyAllData` and `PermissionsApiEnabled`.
- **Limits:** a 39 MB compressed zip (40894464 bytes), 400 MB uncompressed
  (419430400 bytes) and 10,000 files. Jobs are kept 30 days.
- **Ids:** deploy jobs `0Af`, retrieve jobs `09S`, record types `012`. The
  Master record type is `012000000000000AAA`.
- **Local checks per task:**
  - focused `go test -p 1` for the touched packages, `go vet ./...` and
    `gofmt -l .`;
  - web and Node type checks and build;
  - file size and DCO.
  - Before the push, run only the tests that enumerate the catalog
    (`-run 'Layout|Describe|Searchable|Nav'`).
  - The acceptance script, Playwright and the full Go suite run in CI only.
- **Existing assertions:** change one only where this plan makes it false,
  and list each in the commit message. The known one is
  `internal/platform/http_layouts_test.go:151`
  (`describe/layouts/012000000000001AAA` returns 404) — a real record type id
  now resolves.

## Decisions (beyond the spec)

| ID | Question | Decision |
| --- | --- | --- |
| D35-01 | Packages | `internal/mdapi` (pure), `internal/metadeploy` (engine, jobs), `internal/platform` (HTTP). |
| D35-02 | XML parsing | `encoding/xml` with `Strict`, a `CharsetReader` that only allows UTF-8, a refusal of any `<!DOCTYPE`, a depth limit of 64, and a 5 MB limit per file. |
| D35-03 | Remainder format | The component's XML, as deployed, in `sc_setup.metadata_remainders.xml` (text). |
| D35-04 | Merge identity | Repeated elements are matched by their identity child: `fullName` (fields, recordTypes, listViews…), `object` / `field` / `recordType` / `layout` / `name` / `tab` / `application` / `apexClass` / `apexPage` for permission lists, `label` + position for layoutSections. Anything else is matched by position. |
| D35-05 | Worker | A separate process, `salescompel metadata worker`, using the owner database URL (the same configuration as the admin CLI). It listens on `sc_metadata_jobs`, polls every second as a fallback, and drains jobs per tenant in `created_at` order. On startup, a job left InProgress becomes Failed with "The deployment was interrupted". The server only inserts jobs, notifies the channel and reads status. |
| D35-09 | Runtime grants | `salescompel_records` gets: `metadata_jobs` SELECT, INSERT; `metadata_components` SELECT; `record_types` SELECT; `record_type_visibilities` SELECT; `metadata_remainders` nothing. `runtime_privileges.go` lists each table with exactly those rights. The worker writes through the owner path. |
| D35-10 | Stage and status picklists | `Opportunity.StageName` and `Lead.Status` value changes are kept in the remainder, not applied (G35-12). |
| D35-06 | `testLevel` | Accepted and echoed. `runTestResult` has zero tests. |
| D35-07 | Problem type for stored items | `Info`. Task 9's `metadata/cli-deploy` step proves the CLI exits 0 with `ignoreWarnings=false`. If it doesn't, drop `problemType` and keep the text (a one-line change, recorded on the compat page). |
| D35-08 | Assumed messages | Listed in the table below. All are `assumed` on the compat page unless marked observed. |

### Messages

| Case | Where | Text |
| --- | --- | --- |
| Invalid enum value | DeployMessage, parent component, line and column | `Error parsing file: '<value>' is not a valid value for the enum '<Enum>'` (observed) |
| Other XML parse error | DeployMessage | `Error parsing file: <decoder message>` |
| Missing custom reference | DeployMessage | `In field: <element> - no <Type> named <Name> found` |
| Unsupported change | DeployMessage | `SalesCompel cannot change <attribute> on an existing field yet` |
| Name field type change | DeployMessage | `Changing the name field type is not supported by SalesCompel` |
| Two defaults | DeployMessage | `Only one default record type is allowed per object` |
| Record type in use | DeployMessage | `This record type is in use and can't be deleted` |
| Delete missing component | DeployMessage, problemType Warning, success true | `No <Type> named: <Name> found` |
| Zip over the limits, unsafe path, no package.xml | `errorMessage`, status Failed | `The deployment package is invalid: <reason>` |
| Interrupted | `errorMessage` | `The deployment was interrupted` |
| Unknown type on retrieve | RetrieveResult `messages` | `Entity type '<Type>' is not available in this organization` (observed) |
| Missing member on retrieve | RetrieveResult `messages` | `Entity of type '<Type>' named '<Name>' cannot be found` |
| Bad RecordTypeId | REST 400 `INVALID_CROSS_REFERENCE_KEY`, fields `[RecordTypeId]` | `Record Type ID: this ID value isn't valid for the user: <id>` |
| SOAP faults | `sf:INVALID_SESSION_ID`, `sf:UNSUPPORTED_API_VERSION`, `sf:INVALID_XML`, `sf:INVALID_ID_FIELD`, `sf:INSUFFICIENT_ACCESS`, `sf:UNKNOWN_EXCEPTION` | `Invalid Session ID found in SessionHeader: Illegal Session`, `Unsupported API version: <v>`, `Malformed request`, `Invalid id: <id>`, `Insufficient access to the Metadata API`, `Operation <op> is not supported by SalesCompel` |

## Review Focus

1. **A hostile package:** `../` and absolute paths, a symlink entry, a
   compression ratio over 100:1 past 10 MB, a DOCTYPE or entity, 100-deep
   nesting, duplicate entries. Each must give a Failed deploy with the
   invalid-package message: no panic, no filesystem write, bounded memory.
   (Task 3)
2. **Two tenants deploying while records are written:** validation takes no
   lock, a dry run takes no lock, and the apply holds the global lock only
   for its own writes. The other tenant's record writes and its deploy both
   finish. (Task 5)
3. **Redeploying an unchanged retrieved package:** it succeeds, every message
   has `changed=false`, and no new column or field is created. (Task 6)
4. **A real-org-shaped Admin profile:** hundreds of `userPermissions`,
   `fieldPermissions` on standard fields SalesCompel lacks, `tabVisibilities`
   and `classAccesses`. It deploys as a success with the stored text, and a
   retrieve returns those entries. (Task 6)
5. **The wrong caller:** a non-admin user, a job id from another tenant, and
   an expired session each get the refusal, not-found or SOAP fault, and
   never data. (Task 7)

---

### Task 1: Observation record, compatibility page, OpenSpec change

Docs only. Runs in parallel with Tasks 2 and 3.

**Files:**
- Create: `docs/compat/plan-35-metadata-subset.md`
- Create: `openspec/changes/plan-35-metadata-subset/` (`proposal.md`, `tasks.md`, `specs/…`), in the shape of `openspec/changes/plan-53-quotes/`
- Modify: `docs/paths/README.md` (Plan 35 status line)

- [ ] **Step 1:** Write the compat page in the format of
  `docs/compat/plan-53-quotes.md`. Sections, in order:
  - Summary.
  - Observation (2026-12-07): the call table per command, the result shapes,
    the failure behaviour, and "Could not observe". All of it comes from
    `cli-observation.md`.
  - Decisions: D35-01…08 and the spec's rulings.
  - Messages: the table above, with provenance.
  - Gaps G35-01…11 from the spec.
  - Field and type mapping.
  - "Acceptance evidence" with "CI pending".
  - Sources.
- [ ] **Step 2:** Every row says `observed`, `documented` or `assumed`. Facts
  tagged [R] in `docs-research.md` are `assumed`.
- [ ] **Step 3:** Grep the new files for org ids (`00D`), instance hosts, user
  ids (`005`), emails and the trial org's name. There must be none.
- [ ] **Step 4:** Commit: `docs: Plan 35 observation and compatibility record`.

### Task 2: Storage and transaction-level catalog changes

**Files:**
- Create: `internal/migration/migrations/0019_metadata.sql`,
  `internal/migration/metadata_upgrade_test.go`
- Create: `internal/metadata/admin_tx.go`, `internal/metadata/admin_tx_test.go`
- Modify: `internal/metadata/admin.go` (the existing functions call the tx
  variants inside `ownerTx`; their behaviour is unchanged)

**Interfaces — Produces:**
- Tables, all with `tenant_id`, forced RLS, a tenant policy with WITH CHECK,
  and grants like 0017's:
  - `sc_setup.metadata_jobs(id text pk, tenant_id, kind text check in
    ('deploy','retrieve'), created_by text, status text, options jsonb,
    result jsonb, zip bytea, state_detail text, created_at, started_at,
    completed_at)`
  - `sc_setup.metadata_components(tenant_id, type text, full_name text, path
    text, content bytea, sha256 text, modified_by text, modified_at,
    primary key(tenant_id,type,full_name))`
  - `sc_setup.metadata_remainders(tenant_id, type, full_name, xml text,
    primary key(tenant_id,type,full_name))`
  - `sc_setup.record_types(id text pk, tenant_id, sobject_type text,
    developer_name text, name text, description text, is_active bool,
    business_process text, created/modified audit columns, unique(tenant_id,
    sobject_type, developer_name))`
  - `sc_setup.record_type_visibilities(tenant_id, parent_id text references
    sc_setup.permission_sets, record_type_id text references
    sc_setup.record_types on delete cascade, visible bool, is_default bool,
    primary key(tenant_id,parent_id,record_type_id))`, plus a partial unique
    index allowing one default per (parent_id, sobject_type) through a stored
    `sobject_type` column.
- In `internal/metadata/admin_tx.go`, all taking `tx pgx.Tx` and assuming
  `ownerTx` already holds the lock and has set the tenant:
  - `CreateObjectTx(ctx, tx, tenant string, in ObjectInput) (Object, error)`
  - `CreateFieldTx(ctx, tx, tenant string, in FieldInput) (Field, error)`
  - `CreateStoredFieldTx(ctx, tx, tenant, object string, definition []byte) (StoredField, error)`
  - `DeleteFieldTx(ctx, tx, tenant, object, field string) error`
  - `DeleteObjectTx(ctx, tx, tenant, object string) error`
  - `UpdateObjectLabelsTx(ctx, tx, tenant, object, label, plural, nameLabel string) (changed bool, err error)`
  - `UpdateFieldLabelTx(ctx, tx, tenant, object, field, label string) (changed bool, err error)`
  - `AddPicklistValuesTx(ctx, tx, tenant, object, field string, values []PicklistValue) (added int, err error)`
  - `BumpRevisionTx(ctx, tx, tenant string) error`
  - `OwnerTx(ctx, p *pgxpool.Pool, tenant string, fn func(pgx.Tx) error) error`
    (exported `ownerTx`)

- [ ] **Step 1: Failing tests.**
  - `TestMetadataUpgrade`: a database at 0018 upgraded to 0019 equals a fresh
    one (tables, policies, grants, indexes).
  - `TestMetadataTablesIsolated`: tenant B sees no rows of tenant A in any of
    the five tables, and an insert with A's tenant id under B's setting fails.
  - `TestTxVariantsRollBack`: inside one `OwnerTx`, create an object, a text
    field and add picklist values, then return an error. Afterwards the
    catalog has none of them, and `information_schema` has no new table or
    column.
  - `TestUpdateLabelsTx`: changing labels reports `changed=true` and the
    describe label changes. Repeating the same labels reports `changed=false`.
  - `TestAddPicklistValuesTx`: adds only the new values, and keeps the order
    and the existing values.
- [ ] **Step 2:** Run `go test -p 1 ./internal/migration ./internal/metadata`. Expect FAIL.
- [ ] **Step 3:** Implement the migration and `admin_tx.go`. Make the public
  functions in `admin.go` wrap the tx variants.
- [ ] **Step 4:** Run the tests again. Expect PASS, with all existing metadata
  and migration tests still passing.
- [ ] **Step 5:** Commit: `feat: Plan 35 metadata storage and transaction-level catalog changes`.

### Task 3: The `mdapi` package (zip, XML, types, results)

Pure Go; runs in parallel with Task 2.

**Files:**
- Create: `internal/mdapi/{archive.go, xmlsafe.go, tree.go, package.go,
  types.go, split.go, results.go, soap.go}`, each with a `_test.go`
- Create: `internal/mdapi/testdata/` (synthetic packages: the observed shapes
  from `retrieved/`, with names changed to `Compat_P35_*` and every org
  value removed)

**Interfaces — Produces:**
- `type Limits struct{ Compressed, Uncompressed int64; Files int }`,
  `var DefaultLimits = Limits{40894464, 419430400, 10000}`
- `type Archive struct{ Manifest Package; Pre, Post *Package; Files map[string][]byte }`.
  Keys are clean relative paths with the single top folder removed.
- `func ReadZip(data []byte, lim Limits) (*Archive, error)`: errors are
  `*InvalidPackageError{Reason string}`. It detects a single top folder
  itself, because both layouts are accepted.
- `type Package struct{ Version string; Types []PackageType }`,
  `type PackageType struct{ Name string; Members []string }`,
  `func ParsePackage([]byte) (Package, error)`,
  `func (p Package) Marshal() []byte`
- `type Node struct{ Name string; Attr []xml.Attr; Text string; Children []*Node; Line, Col int }`,
  `func ParseTree(path string, data []byte) (*Node, error)` (the D35-02
  rules; errors are `*ParseError{Line, Column int; Msg string}`),
  `func (n *Node) Marshal() []byte` (UTF-8 declaration, the metadata
  namespace, four-space indent),
  `func Merge(remainder, live *Node) *Node` (D35-04)
- `type Component struct{ Type, FullName, FileName, Parent string; Node *Node }`,
  `func Split(a *Archive) ([]Component, []DeployMessage)`. It splits
  `objects/X.object` into a CustomObject plus CustomField / RecordType
  children (FullName `X.Name`), and children of other kinds stay inside the
  object node. It uses the type directory table below, and an unknown
  directory is kept by its `package.xml` type name.
- **Directory table:** `objects`/`object` CustomObject;
  `layouts`/`layout` Layout; `profiles`/`profile` Profile;
  `permissionsets`/`permissionset` PermissionSet;
  `objectTranslations`/`objectTranslation` CustomObjectTranslation;
  `translations`/`translation` Translations.
- `type DeployOptions struct{ CheckOnly, RollbackOnError, IgnoreWarnings, SinglePackage, PurgeOnDelete, AllowMissingFiles, AutoUpdatePackage, PerformRetrieve bool; TestLevel string; RunTests []string }`
- `DeployMessage`, `DeployResult`, `RetrieveRequest`, `RetrieveResult`,
  `FileProperties`, `RetrieveMessage`, `DescribeMetadataResult`,
  `MetadataObject`, `ListQuery`: the fields exactly as observed in
  `cli-observation.md`.
- `func (r DeployResult) SOAP(includeDetails bool) []byte` and
  `func (r DeployResult) REST() map[string]any`. REST keeps every nullable
  key as null and uses dates like `2026-12-07T06:33:09.000+0000`.
- `func ParseEnvelope(body []byte) (op string, session string, payload *Node, err error)`,
  `func Fault(code, msg string) []byte`, `func Response(op string, result []byte) []byte`

- [ ] **Step 1: Failing tests.**
  - `TestReadZipLayouts`: a zip at the root and the same zip under
    `unpackaged/` give equal Archives.
  - `TestReadZipRefuses` (Review Focus 1): each of `../x`, `/abs`, a symlink
    mode entry, a duplicate path, a 10,001-file zip, a zip that inflates past
    `Uncompressed`, and no `package.xml` gives `*InvalidPackageError`. Memory
    stays under 64 MB, measured with `testing.AllocsPerRun`-style byte
    counting on the bomb case.
  - `TestParseTreeRefuses`: a DOCTYPE, an entity reference, nesting deeper
    than 64, a non-UTF-8 charset and a file over 5 MB each give a
    `ParseError`.
  - `TestParseTreeLineColumn`: in the observed invalid-type file, the error
    on `<type>NotARealType</type>` reports line 6, column 34. Build the
    fixture so the element sits there.
  - `TestSplitObject`: `objects/Account.object` with two fields and one
    record type gives three components, with FullNames `Account`,
    `Account.Compat_P35_Txt__c` and `Account.Compat_P35_RT`, all with
    FileName `objects/Account.object`.
  - `TestMergeKeepsRemainder`: a remainder with `description` and
    `inlineHelpText`, plus live XML with a new label, gives the new label
    with the description and help kept. A list element missing from live
    (a field removed) is dropped only for identities listed as live-owned,
    as passed in by the caller.
  - `TestDeployResultSOAPGolden` and `TestDeployResultRESTGolden`: goldens
    built from the observed success and failure results.
  - `TestEnvelope`: parses the observed request header (SessionHeader plus
    CallOptions) and the `deploy`, `checkDeployStatus`, `retrieve`,
    `checkRetrieveStatus`, `describeMetadata` and `listMetadata` bodies.
- [ ] **Step 2:** Run `go test ./internal/mdapi`. Expect FAIL.
- [ ] **Step 3:** Implement. `ReadZip` checks each entry's mode, path and
  declared size before inflating, and counts inflated bytes with a
  `LimitReader`.
- [ ] **Step 4:** Run the tests again. Expect PASS.
- [ ] **Step 5:** Commit: `feat: Plan 35 metadata package, XML and result encoding`.

### Task 4: Record types at the data level

Needs Task 2.

**Files:**
- Modify: `internal/metadata/seed_setup.go` (the `RecordType` setup object,
  prefix `012`, table `record_types`, read-only through the data API)
- Create: `internal/metadata/record_type_field.go`
  (`AddRecordTypeFieldTx(ctx, tx, tenant, object string) (added bool, err error)`,
  which adds a `RecordTypeId` reference to RecordType the way custom fields
  add columns; repeating it is a no-op)
- Create: `internal/records/record_type.go` (the create/update hook for
  `RecordTypeId` on every object that has the field)
- Modify: `internal/metadata/model.go` (describe `recordTypeInfos`)
- Modify: `internal/platform/http_layouts.go` and its test (D-ruling 10)
- Create: `internal/platform/record_type_test.go`

**Interfaces — Produces:**
- `metadata.AddRecordTypeFieldTx` (above)
- `records.AvailableRecordTypes(ctx, q, tenant, user, object string) (ids []string, defaultID string, err error)`:
  a type is available when it is active and has a visible row on the user's
  profile-owned set or on any assigned permission set. The default comes from
  the profile-owned set.

- [ ] **Step 1: Failing tests** (the platform test harness, with record
  types inserted directly into the tables):
  - `TestRecordTypeQueryable`:
    `SELECT Id, Name, DeveloperName, SobjectType, IsActive FROM RecordType`
    returns the rows; REST GET works; POST, PATCH and DELETE are refused as
    for other read-only setup objects.
  - `TestRecordTypeIdDefaults`:
    - create without `RecordTypeId` gets the profile default;
    - with no default, it stays null;
    - an explicit available id is kept.
  - `TestRecordTypeIdRefusals`: an inactive id, an id of another object's
    type, and an id not visible to the user each give 400
    `INVALID_CROSS_REFERENCE_KEY`, the exact message and fields
    `["RecordTypeId"]`, on create and on update.
  - `TestDescribeRecordTypeInfos`:
    - Master is always present;
    - available or default flags follow visibility;
    - Master is `available` only with no available custom type;
    - `urls.layout` matches the spec.
  - `TestDescribeLayoutsByRecordType`: a real id gives the profile's layout,
    and an unknown id keeps the 404.
  - `TestRecordTypeIdStays`: after the last record type is deleted, the
    field and its values remain.
- [ ] **Step 2:** Run `go test -p 1 ./internal/platform -run 'RecordType|DescribeLayouts'`. Expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run those tests plus `-run 'Describe|Layout'`. Expect PASS.
- [ ] **Step 5:** Commit: `feat: Plan 35 record types at the data level`, listing the changed layouts assertion.

### Task 5: Deploy engine for objects, fields, record types, stored types and destructive changes; jobs

Needs Tasks 2, 3 and 4.

**Files:**
- Create: `internal/metadeploy/{engine.go, validate.go, apply.go,
  objects.go, fields.go, recordtypes.go, stored.go, destructive.go,
  jobs.go, worker.go}`, each with tests; test fixtures in
  `internal/metadeploy/testdata/`

**Interfaces — Produces:**
- `type Engine struct{ Pool *pgxpool.Pool; Clock func() time.Time }`
- Server side, using the records pool, in `internal/metadeploy/jobs.go`:
  - `func StartDeploy(ctx context.Context, q Querier, tenant, user string, zip []byte, opts mdapi.DeployOptions) (id string, err error)`
    inserts a job and sends `NOTIFY sc_metadata_jobs`;
  - `func DeployStatus(ctx context.Context, q Querier, tenant, id string, includeDetails bool) (mdapi.DeployResult, error)`
    reads the job row. `ErrNotFound` covers another tenant's id.
- Worker side, using the owner pool, in `internal/metadeploy/worker.go`:
  - `func (e *Engine) Run(ctx context.Context) error` runs until `ctx` is
    cancelled;
  - `func (e *Engine) RunOnce(ctx context.Context) (ran bool, err error)`
    is for tests.
- `cmd/salescompel/metadata.go`: the `salescompel metadata worker` command.
- `type applier interface{ Validate(ctx, snap *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step); }`
  plus `Step.Apply(ctx, tx pgx.Tx) (changed, created bool, err error)`.
  There is one applier per type; Task 6 adds Profile, PermissionSet and
  Layout.
- `func RegisterApplier(typ string, a applier)` and
  `func StoredApplier() applier` (the fallback for any type with no applier)
- `type Snapshot` is a catalog `metadata.Snapshot` plus an overlay of the
  components validated earlier in the same package, so references within one
  package resolve.

- [ ] **Step 1: Failing tests.**
  - `TestDeployCustomObject`:
    - a new `Compat_P35_Obj__c` with a Text name field, a Text(80) field, a
      picklist field and a record type is created;
    - describe shows it, and the record type exists with a `RecordTypeId`
      field;
    - the messages match the observed shapes: children under
      `objects/Compat_P35_Obj__c.object`, and `package.xml` with an empty
      type;
    - `sharingModel` Private sets the Plan 34 org-wide default, and
      `ControlledByParent` is only stored.
  - `TestDeployStoredTypes`:
    - a formula field (`<type>Number</type><formula>…</formula>`) goes to
      the stored-field path;
    - `__mdt` and custom-setting objects, a CustomObjectTranslation and a
      `CustomLabels` file are stored;
    - each gets problemType Info and the exact stored text.
  - `TestDeployStandardObject`: in `objects/Account.object`, a custom field is
    applied; standard field entries and `enableHistory` are stored in the
    remainder; Account is never created.
  - `TestDeployRollbackOnError`: one good field and one
    `<type>NotARealType</type>` give status Failed, the observed problem,
    line and column, `numberComponentsDeployed` 0, and the good field absent.
  - `TestDeployPartial`: the same package with `rollbackOnError=false` gives
    SucceededPartial, with the good field present.
  - `TestDeployCheckOnly`: catalog revision, tables and columns are
    unchanged, and no `ownerTx` is opened. Assert it through a counting hook
    on `OwnerTx`.
  - `TestDeployUnsupportedChange`: changing an existing field's length fails
    with the exact message.
  - `TestDeployDestructive`:
    - `destructiveChangesPost.xml` deletes a custom field;
    - a record type with records is refused;
    - a missing member gives a Warning with success true.
  - `TestDeployJobLifecycle`: Pending, then InProgress with
    `stateDetail = "Processing Type: CustomObject"` visible from another
    connection, then Succeeded. An InProgress job at startup becomes Failed
    with "The deployment was interrupted".
  - `TestDeployConcurrentTenants` (Review Focus 2): tenant A deploys a
    50-field object while tenant B writes 200 Accounts and deploys a field.
    Both finish, and B's record writes never wait longer than the apply step.
    Measure that A's `ownerTx` hold time is under 2 s and that no B write
    waits longer than that.
  - `TestDeployLimits`: an oversized zip gives Failed, with the
    invalid-package text in `errorMessage`.
- [ ] **Step 2:** Run `go test -p 1 ./internal/metadeploy`. Expect FAIL.
- [ ] **Step 3:** Implement. Order the components as in the spec. Phase 1
  never opens `OwnerTx`. Phase 2 makes one `OwnerTx` call for all steps, then
  writes the remainders and bumps the revision once.
- [ ] **Step 4:** Run the tests again. Expect PASS.
- [ ] **Step 5:** Commit: `feat: Plan 35 deploy engine and jobs`.

### Task 6: Profiles, permission sets, layouts; retrieve, describeMetadata, listMetadata

Needs Task 5.

**Files:**
- Create: `internal/metadeploy/{profiles.go, permsets.go, layouts.go,
  retrieve.go, generate.go, describe.go, list.go}`, each with tests
- Create: `internal/metadeploy/testdata/admin-real-shape.profile`, a
  synthetic file shaped like the observed `Admin.profile`: 300
  `userPermissions`, fieldPermissions on `Account.AccountNumber`, `Rating`,
  `Sic`, `Jigsaw` and `ParentId`, plus `tabVisibilities` and
  `classAccesses`. It is written fresh, not copied.

**Interfaces — Produces:**
- `func StartRetrieve(ctx, q Querier, tenant, user string, req mdapi.RetrieveRequest) (string, error)`
  and `func RetrieveStatus(ctx, q Querier, tenant, id string, includeZip bool) (mdapi.RetrieveResult, error)`.
  These are on the server side; the worker builds the zip.
- `func DescribeMetadata(ctx, q Querier, tenant string) (mdapi.DescribeMetadataResult, error)`
  and `func ListMetadata(ctx, q Querier, tenant string, qs []mdapi.ListQuery) ([]mdapi.FileProperties, error)`.
  These are synchronous on the server side, reading the catalog and
  `metadata_components` with the records role.
- `profileFullName(name string) string` and `profileName(fullName string) string`:
  - the four seeded names map to `Admin`, `Standard`, `ReadOnly` and
    `Minimum Access - Salesforce`;
  - custom names use percent-encoding.

- [ ] **Step 1: Failing tests.**
  - `TestDeployProfileOverlay`: an Admin profile with one `objectPermissions`
    entry and one `recordTypeVisibilities` default changes only those. The
    other object permissions are untouched, and `AvailableRecordTypes`
    reflects the change.
  - `TestDeployRealShapeProfile` (Review Focus 4): the fixture succeeds, the
    unknown standard references and unmodelled permissions carry the stored
    text, and a retrieve contains them all.
  - `TestDeployProfileErrors`: a missing custom field gives the "no
    CustomField named" message; two defaults give the exact message.
  - `TestDeployNewProfileAndPermissionSet`:
    - a new custom profile `Compat P35: Sales` (file `Compat P35%3A
      Sales.profile`) starts with no permissions;
    - a new permission set without `label` fails;
    - a new permission set with `label` is created.
  - `TestDeployLayout`:
    - a two-column layout with uneven columns, a blank space and an unknown
      standard field gives a Body with only real fields, in order;
    - a later `SetLayout` edit removing a field makes the retrieve drop it,
      while behaviors and blanks are kept for the remaining items.
  - `TestRetrieveRoundTrip` (Review Focus 3): deploy the full fixture
    package, retrieve with the same manifest, check the "contains" rule
    file by file, redeploy the retrieved zip, and check every message has
    `changed=false`.
  - `TestRetrieveMessages`:
    - a wildcard on an empty `Translations` gives no message;
    - an unknown type gives the observed text;
    - a missing named member gives the missing-member text;
    - `fileName` is prefixed `unpackaged/`, with a `Package` entry.
  - `TestRetrieveProfileScope`: the profile includes field permissions only
    for objects in the request, and user permissions always.
  - `TestDescribeAndList`:
    - describeMetadata lists the applied and stored types with the observed
      directory and suffix values;
    - listMetadata gives standard objects 1970 dates and an empty id;
    - an empty type returns nothing.
- [ ] **Step 2:** Run `go test -p 1 ./internal/metadeploy`. Expect FAIL.
- [ ] **Step 3:** Implement. Layout translation uses `layout.Validate` before
  apply. Retrieve generates XML from live state and calls `mdapi.Merge` with
  the remainder.
- [ ] **Step 4:** Run the tests again. Expect PASS.
- [ ] **Step 5:** Commit: `feat: Plan 35 profiles, permission sets, layouts and retrieve`.

### Task 7: Endpoints and API description

Needs Task 6.

**Files:**
- Create: `internal/platform/http_soap_metadata.go`,
  `internal/platform/http_metadata_rest.go`, with `_test.go` files
- Modify: `internal/platform/http.go` (routes: `POST /services/Soap/m/65.0`;
  `POST` and `GET /services/data/v65.0/metadata/deployRequest[/{id}]`)
- Modify: the docs for running SalesCompel (README or `docs/`) and the
  acceptance setup (`scripts/check-candidate-acceptance.sh` / the Node
  candidate start) so that `salescompel metadata worker` runs beside the
  server
- Modify: `api/candidate-openapi.yaml`, plus the Node inventory and tests (the
  Plan 53 Task 5 pattern)

- [ ] **Step 1: Failing tests.**
  - `TestSOAPDeployFlow`: the observed CLI envelope (`SOAPAction: ""`, the
    session in `SessionHeader`) runs `deploy`, then `checkDeployStatus`
    until done, and the result matches the golden.
  - `TestSOAPRetrieveFlow`: `retrieve`, then `checkRetrieveStatus` until
    done; the `zipFile` base64 decodes into the expected entries.
  - `TestSOAPFaults` (Review Focus 5): each SOAP fault in the messages table,
    including a non-admin user (`INSUFFICIENT_ACCESS`), another tenant's job
    id (`INVALID_ID_FIELD`) and an expired session.
  - `TestRESTDeploy`:
    - multipart with `entity_content`, and with `json`, both return 201;
    - GET with `includeDetails=true` returns every nullable key as null;
    - a non-admin gets 403.
  - `TestSourceMemberDescribe404`:
    `GET /services/data/v65.0/tooling/sobjects/SourceMember/describe`
    returns 404 `NOT_FOUND`.
  - The OpenAPI traffic validation covers the new REST routes and the SOAP
    POST.
- [ ] **Step 2:** Run `go test -p 1 ./internal/platform -run 'SOAP|RESTDeploy|SourceMember'`
  and `npm --prefix compat/clients/node run check`. Expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests again. Expect PASS.
- [ ] **Step 5:** Commit: `feat: Plan 35 Metadata API endpoints`.

### Task 8: Web app record types

Needs Task 4; runs in parallel with Tasks 5–7.

**Files:**
- Create: `web/src/records/RecordTypePicker.vue`, `web/src/records/record-type.ts`
- Modify: `web/src/records/RecordForm.vue` (New consults the picker),
  `RecordView.vue` (shows Record Type when the object has the field),
  `locales/messages/*.json`
- Test: `web/test/record-type.test.ts`

- [ ] **Step 1: Failing tests:**
  - with two or more available record types, New opens a modal titled
    `recordType.choose`, which follows docs/ui-ux.md:
    - X and Escape cancel;
    - a backdrop click does nothing;
    - the footer is Cancel, then Next;
    - the radio group is labelled; focus starts on the default type;
    - Next continues to the form with `RecordTypeId` set;
  - with one or none, there is no modal;
  - the record page shows the type's name;
  - every key is present in all five catalogs.
- [ ] **Step 2:** Run `npm --prefix web test`. Expect FAIL.
- [ ] **Step 3:** Implement, reading `recordTypeInfos` from describe.
- [ ] **Step 4:** Run `npm --prefix web test` and `npm --prefix web run build`. Expect PASS.
- [ ] **Step 5:** Commit: `feat: Plan 35 record type choice in the app`.

### Task 9: Acceptance, documentation, final review, push

Needs everything.

**Files:**
- Create: `compat/clients/node/src/candidate-metadata.ts` (steps
  `metadata/cli-deploy`, `metadata/cli-retrieve`, `metadata/cli-failed-deploy`,
  `metadata/cli-dry-run`, `metadata/rest-deploy` and `metadata/jsforce`)
- Create: `compat/fixtures/plan-35/` (an sfdx source-format project with
  `sourceApiVersion` 65.0 and the spec's acceptance contents, plus
  `bad/` with the invalid-type field)
- Modify: `compat/clients/python/probe.py` (step
  `metadata/python-record-type`), the acceptance contract `requiredCoverage`,
  `candidate-acceptance-browser-coverage.ts`, `candidate-oauth-worker.ts`
- Create: `web/test/record-types.spec.ts` (`record type journey en_US`,
  `record type journey iw`), and modify `web/playwright.config.ts` and
  `web/tsconfig.json` like Plan 53 did
- Modify: the compat page (evidence), `docs/compat/ui/navigation-inventory.md`
  if the navigation changes, OpenSpec `tasks.md`, and a Plan 35
  implementation-record line in the roadmap

- [ ] **Step 1:** Write the steps against the spec's acceptance table:
  - the CLI runs with `--json`, and each step asserts the exit code and the
    JSON `files[]` states;
  - `cli-failed-deploy` then checks through describe and SOQL that nothing
    from the package exists;
  - `cli-retrieve` uses the "contains" rule, and keeps D35-07's check of the
    `Info` problem type;
  - each step cleans up afterwards with a destructive deploy.
- [ ] **Step 2:** Type-check and unit-test the Node, Python (`py_compile`)
  and web code.
- [ ] **Step 3:** Run the catalog-enumerating Go tests
  (`-run 'Layout|Describe|Searchable|Nav'`) and grep `web/test` for nav
  assumptions.
- [ ] **Step 4:** The final whole-branch review and one fix wave. Confirm
  0019 is still free on `main`.
- [ ] **Step 5:** Push `plan-35-metadata-subset`. CI runs the acceptance.

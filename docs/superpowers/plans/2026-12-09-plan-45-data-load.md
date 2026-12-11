# Plan 45 — Data Load Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `salescompel import load` loads a Salesforce Data Export, CSV
folder or bundle into a tenant, keeping source record IDs, owners, audit
dates, files and notes, resumably and without duplicates or side effects.

**Architecture:**
- **`internal/records`** gains a load mode on the principal (accepted `Id`,
  audit fields, inactive owners, system-written rows) and a load behavior
  (`keep`, `skip`, `defer`) on every hook, plus a derived-value recompute
  entry point.
- **`internal/files`** (new) stores blobs by SHA-256; **`internal/metadata`**
  seeds Attachment, ContentDocument, ContentVersion and ContentDocumentLink
  and can adopt a source key prefix for an empty custom object.
- **`internal/load`** (new) builds the dependency plan from the catalog,
  keeps runs, steps, checkpoints and the ID map in `sc_load`, and runs the
  phases `dry-run → metadata → users → records → references → files →
  derived → complete`, one transaction per chunk.
- **`internal/platform`** wires the loader to the store and serves blob
  download and base64 create; **`cmd/salescompel`** adds `import load`;
  **`web/src`** adds a read-only Notes & Attachments related list.

**Tech Stack:** Go 1.25, PostgreSQL 17, pgx v5, standard library only for
Go; Vue 3 + TypeScript for the related list; TypeScript acceptance steps in
`compat/clients/node` with JSforce and simple-salesforce.

**Spec:** [Plan 45 design](../specs/2026-12-09-plan-45-data-load-design.md).
The maintainer delegated every choice to the designer on 2026-12-09; the
spec's "Designer's calls to check" are binding unless the maintainer changes
them. Issue #35.

## Global Constraints

- **Clean room:** never read Salesforce CLI, Data Loader, plugin or SDR
  source (CLEAN_ROOM.md). Behavior comes from Task 1 and public docs.
- **No identifiers:** no org id, instance host, username, session or token
  in any committed file. Fixtures are synthetic.
- **One write path:** every record write goes through `internal/records`
  create/update. No `COPY`, no direct `INSERT` into record tables from
  `internal/load`.
- **Load mode is unreachable from HTTP:** only `internal/load` sets it; a
  test proves a REST body can't.
- **No record values** in `load-report.json`, `load-report.md`,
  `errors/*.csv` or stdout. Row numbers, source IDs, codes, field names and
  counts only.
- **Exit codes, exact:** 0 complete, 4 complete with failed/skipped rows,
  2 blocked dry run without `--accept-blockers`, 3 invalid input, 5 another
  unfinished run with a different input hash, 1 could not run or stopped.
- **Formats, exact:** `"format": "salescompel-load-report"`, `"version": 1`.
  Run phases, exact strings: `dry-run`, `metadata`, `users`, `records`,
  `references`, `files`, `derived`, `complete`. Run states: `running`,
  `complete`, `abandoned`.
- **Defaults, exact:** chunk 200 rows; `--out` `./load-report`;
  `--source-org` falls back to manifest `source.orgId`, then the single
  `Organization.csv` `Id`, then `unknown`.
- **ID map key:** `(tenant_id, source_org, source_id)` with `source_id` in
  18-character form; also unique on `(tenant_id, target_id)`.
- **Codes (new, exact):** `id-remapped` (reasons `prefix-mismatch`,
  `id-taken`, `id-malformed`), `prefix-not-adopted`, `reference-unresolved`,
  `cycle-unbreakable`, `id-column-missing`, `source-deleted`,
  `user-placeholder`, `user-skipped`, `profile-mapped`, `owner-queue-mapped`,
  `file-missing`, `file-corrupt`, `already-loaded`.
- **Prefixes, exact:** Attachment `00P`, ContentDocument `069`,
  ContentVersion `068`, ContentDocumentLink `06A`.
- **Migration:** one forward-only migration, placeholder name
  `00NN_data_load.sql`, numbered at merge time (CONTRIBUTING.md), with an
  upgrade test in `internal/migration`.
- **Timing:** no wall-clock limits in tests; waits use deadlines in seconds.
- **File size:** no source file over 500 lines (`sh scripts/check-file-size.sh`).
- **Commits:** `git commit -s`, message carries `Refs #35`.
- **Local checks per task:** focused `go test -p 1` for touched packages,
  `go vet ./...`, `gofmt -l .`; for web/Node tasks the type checks and web
  build; file size and DCO. Acceptance and the full Go suite run in CI only.
  Database tests use the `sc-p45-pg` container on 55445 (memory "Local test
  database").
- **Work location:** commits on local `main`; when every task and the final
  review are done, push as branch `plan-45-data-load`.

## Review Focus

1. **15- versus 18-character IDs across files:** `Account.csv` with
   18-character IDs and `Contact.AccountId` with 15-character IDs (Data
   Loader exports mix them) resolve to the same record (test in Task 10).
2. **Header case and order:** `ID`, `OWNERID`, `createddate` headers map to
   `Id`, `OwnerId`, `CreatedDate`; column order doesn't matter (test in
   Task 10).
3. **Owner columns that aren't users:** an `OwnerId` holding a queue ID
   (`00G…`) goes to the `--as` user with `owner-queue-mapped`, never fails
   the row (test in Task 9).
4. **The same file attached twice:** two Attachments and one ContentVersion
   with identical bytes store one blob, and deleting one record leaves the
   others downloadable (test in Task 5).
5. **A rerun after `--abandon` with a different export:** rows already in
   the ID map from the abandoned run are skipped, not duplicated (test in
   Task 13).

---

### Task 1: Observation, records skeleton and OpenSpec change

**Files:**
- Create: `docs/compat/plan-45-data-load.md`
- Create: `openspec/changes/plan-45-data-load/proposal.md`,
  `openspec/changes/plan-45-data-load/tasks.md`,
  `openspec/changes/plan-45-data-load/specs/migration/spec.md` (shape of
  `openspec/changes/plan-44-dry-run-report/`)

**Interfaces:**
- Produces: the observed behaviors Tasks 2–5 pin. Until observed, the
  spec's statements stand as `documented` with a gap.

- [ ] **Step 1:** Review Salesforce release notes since Plan 32 for Set
  Audit Fields, inactive owners, ContentVersion/ContentDocumentLink and
  Attachment changes. Record findings.
- [ ] **Step 2:** On the reference trial org (memory "Reference trial
  org"), run the five observations in the spec's "Task 1: observation"
  section. Record request/response shapes with IDs redacted. Anything not
  seen is `documented` with a gap `G45-NN`. This step never blocks.
- [ ] **Step 3:** Write the compat record: Summary, Observation, Decisions
  (D45-01… copying the spec's 12 designer's calls), Hook load table (copied
  from the spec, finalized in Task 3), Gaps (start with: old-ID translation,
  multipart create, app upload, ContentNote view, classic Note until Plan
  40, ShareType semantics, S3 storage, load page in the app), Evidence
  (placeholder). Write the OpenSpec proposal and tasks list.
- [ ] **Step 4:** Commit: `docs(compat): Plan 45 observation and records skeleton`.

---

### Task 2: Migration — load, blob and file object tables

**Files:**
- Create: `internal/migration/migrations/00NN_data_load.sql`
- Create: `internal/migration/data_load_test.go`

**Interfaces:**
- Produces tables (all with `tenant_id text NOT NULL`, RLS on
  `salescompel.tenant_id` like `0021_bulk_api.sql`):
  - `sc_load.runs(id text PK, tenant_id, input_hash text, source_org text,
    acting_user text, options jsonb, accepted_blockers jsonb, phase text,
    state text CHECK (state IN ('running','complete','abandoned')),
    created_at, updated_at, finished_at)` with a partial unique index on
    `(tenant_id) WHERE state='running'`.
  - `sc_load.steps(run_id, tenant_id, phase, object, pass int, checkpoint
    bigint DEFAULT 0, counts jsonb, done bool, PK(run_id, phase, object,
    pass))`.
  - `sc_load.id_map(tenant_id, source_org, source_id char(18), object text,
    target_id char(18), run_id, loaded_at)`, unique `(tenant_id,
    source_org, source_id)` and `(tenant_id, target_id)`.
  - `sc_load.row_outcomes(run_id, tenant_id, object, row_no bigint, source_id,
    outcome text, code text, fields text[], PK(run_id, object, row_no))`.
  - `sc_files.blobs(tenant_id, sha256 char(64), size bigint, created_at,
    PK(tenant_id, sha256))` and `sc_files.blob_chunks(tenant_id, sha256, n
    int, data bytea, PK(tenant_id, sha256, n))`.
  - Record tables `public.attachments`, `public.content_documents`,
    `public.content_versions`, `public.content_document_links` with the
    audit columns Plan 30 gives recyclable objects, a `blob_sha256`
    column on attachments and versions referencing `sc_files.blobs`, and
    columns for every field in the spec's Objects table.

- [ ] **Step 1: Write the failing upgrade test** `TestDataLoadMigration`:
  migrate the oldest supported schema to head; assert the four `sc_load`
  tables, both `sc_files` tables and four record tables exist; insert two
  `running` runs for one tenant and assert the second fails with a unique
  violation; insert an `id_map` row as tenant A and assert tenant B can't
  select it under RLS.
- [ ] **Step 2:** Run `go test -p 1 ./internal/migration -run TestDataLoadMigration`.
  Expected: FAIL (tables missing).
- [ ] **Step 3:** Write the migration.
- [ ] **Step 4:** Run the test. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(migration): load runs, ID map, blobs and file tables`.

---

### Task 3: Load mode and hook load behavior in `internal/records`

**Files:**
- Modify: `internal/policy/context.go` (field on `Principal`)
- Modify: `internal/records/audit.go`, `write.go`, `owner.go`, `hooks.go`,
  `opportunity.go`, `campaign.go`, `campaign_member.go`,
  `campaign_people.go`, `line_item*.go`, `quote*.go`, `lead.go`,
  `product.go`, `pricebook_entry.go`, `bin_cascade.go`,
  `campaign_status.go`
- Create: `internal/records/load_mode.go`, `internal/records/load_derived.go`
- Test: `internal/records/load_mode_test.go`,
  `internal/records/load_hooks_test.go`, extend
  `internal/records/hooks_registration_test.go`

**Interfaces:**
- Produces:
  - `policy.Principal.Load bool` with tag `json:"-"`. Set only by
    `internal/load`.
  - `type LoadBehavior int` with `LoadUnset` (zero), `LoadKeep`,
    `LoadSkip`, `LoadDefer`; field `Hook.Load LoadBehavior`.
    `registerHook` panics on `LoadUnset`.
  - `func HookLoadBehaviors() map[string]LoadBehavior` (for the compat
    table and tests).
  - `func (t *Tx) RecomputeDerived(ctx context.Context, object string, ids []string) error`
    — runs the deferred derived work (campaign totals for Campaign ids,
    line totals for Opportunity and Quote ids) once per id.
  - `type DerivedTouch struct{ Object string; ID string }` and
    `func (t *Tx) DeferredTouches() []DerivedTouch` — the parents a
    load-mode write skipped derived work for, collected per `Tx`.

- [ ] **Step 1: Write the failing tests** in `load_mode_test.go` (database):
  - `TestLoadModeAcceptsIdAndAuditFields`: with `Load: true`, create an
    Account with `Id` `001` + valid 15 chars, `CreatedDate`
    `2019-03-04T05:06:07.000Z`, `CreatedById` and `LastModifiedById` an
    inactive user, `LastModifiedDate` `2020-01-02T00:00:00.000Z`; read it
    back: same Id, same four values, `SystemModstamp` within the
    transaction's `now()`.
  - `TestNormalModeStillRefusesAuditFields`: same body with `Load: false`
    returns `INVALID_FIELD_FOR_INSERT_UPDATE` (D30-06 unchanged) and `Id`
    is refused.
  - `TestLoadModeInactiveOwner`: `OwnerId` an inactive user succeeds in load
    mode, fails `INVALID_CROSS_REFERENCE_KEY` normally.
  - `TestLoadModeIdWrongPrefix`: `Id` with prefix `003` on Account fails
    `MALFORMED_ID` even in load mode (the loader remaps before calling).
  - `TestLoadModeSystemWrittenHistory`: insert `OpportunityHistory` with
    source values in load mode succeeds; normally fails as today.
  - `TestLoadModeUpdateKeepsLastModified`: a load-mode update of
    `ParentId` leaves `LastModifiedDate`/`LastModifiedById` unchanged and
    moves `SystemModstamp`.
  - `TestLoadModeUnreachableFromREST`: a REST create through
    `internal/platform` with header or body field `Load` still refuses
    `CreatedDate` (put this one in `internal/platform`'s tests).
- [ ] **Step 2: Write the failing hook tests** in `load_hooks_test.go`:
  - `TestEveryHookDeclaresLoadBehavior`: every entry in `hooks` has
    `Load != LoadUnset`.
  - `TestLoadSkipsOpportunityHistory`: load-mode Opportunity insert writes
    zero `OpportunityHistory` rows; normal insert writes one.
  - `TestLoadSkipsDefaultCampaignStatuses`: load-mode Campaign insert
    creates no `CampaignMemberStatus` rows.
  - `TestLoadSkipsQuoteMirror`: a load-mode QuoteLineItem on a synced
    quote creates no OpportunityLineItem.
  - `TestLoadDefersTotals`: load-mode line items leave `Opportunity.Amount`
    unchanged and `DeferredTouches()` lists the opportunity once;
    `RecomputeDerived(ctx, "Opportunity", ids)` then sets the amount the
    normal path would.
  - `TestLoadDefersCampaignCounts`: same for CampaignMember and campaign
    counts.
  - `TestLoadKeepsSuppliedProbability`: blank `Probability` in a load-mode
    Opportunity insert gets the stage default; a supplied `37` is kept.
  - `TestLoadModeOwnerWithoutRead` (in `load_mode_test.go`): an owner
    whose profile can't read the object is accepted in load mode.
- [ ] **Step 3:** Run `go test -p 1 ./internal/records -run 'LoadMode|Load(Skips|Defers)|EveryHook'`.
  Expected: FAIL.
- [ ] **Step 4:** Implement. `refuseAuditFields`, the `Id` check and
  `checkOwner` consult `p.Load`; `stampCreate` keeps supplied audit values
  in load mode; `stampUpdate` in load mode touches only `system_modstamp`.
  Converted lead fields are accepted in load mode. Each `registerHook` call
  gains `Load:` per the spec's hook table; skip/defer is checked inside
  the hook functions with `p.Load`. Deferred parents are collected on the
  `Tx` (pass a collector through the context, like `mirroringKey`).
- [ ] **Step 5:** Run the tests. Expected: PASS. Run
  `go test -p 1 ./internal/records` to confirm no regression.
- [ ] **Step 6:** Update the compat hook table with the final behaviors.
- [ ] **Step 7:** Commit: `feat(records): load mode and hook load behaviors`.

---

### Task 4: Standard prefix pin and custom prefix adoption

**Files:**
- Create: `internal/metadata/prefix_adopt.go`
- Test: `internal/metadata/prefix_test.go`

**Interfaces:**
- Produces:
  - `func AdoptPrefix(ctx context.Context, tx pgx.Tx, tenant, object, prefix string) (bool, string, error)`
    — returns `(true, "", nil)` when changed; `(false, reason, nil)` with
    reason `object-not-custom`, `object-has-records`, `prefix-taken` or
    `prefix-invalid`. Caller holds `pg_advisory_xact_lock(CatalogLock)`.
  - `var SalesforcePrefixes map[string]string` — the documented prefixes
    for every seeded standard object.

- [ ] **Step 1: Write failing tests:**
  - `TestSeededPrefixesMatchSalesforce`: for each object in
    `StandardObjects()`, `SetupObjects()`, the seed lists and the new file
    objects, its `Prefix` equals `SalesforcePrefixes[name]`, and every map
    entry has a seeded object.
  - `TestAdoptPrefix` (database): a new custom object with prefix `a00`
    adopts `a0X`; `ObjectByPrefix("a0X")` finds it; a second object can't
    adopt `a0X` (`prefix-taken`); an object with one row (or one row in the
    recycle bin) returns `object-has-records`; `Account` returns
    `object-not-custom`; `a0` (two characters), `a-1` and `001` (a
    Salesforce standard prefix) return `prefix-invalid`. Valid means three
    characters from `[0-9A-Za-z]` and not a value in `SalesforcePrefixes`.
- [ ] **Step 2:** Run `go test -p 1 ./internal/metadata -run 'Prefix'`. Expected: FAIL.
- [ ] **Step 3:** Implement. Fill `SalesforcePrefixes` from Task 1's
  observation (documented values otherwise).
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(metadata): pin standard prefixes, adopt source prefix`.

---

### Task 5: Blob store `internal/files`

**Files:**
- Create: `internal/files/store.go`, `internal/files/postgres.go`,
  `internal/files/housekeeping.go`
- Test: `internal/files/store_test.go`

**Interfaces:**
- Produces:
  - `type Store interface { Put(ctx context.Context, tx pgx.Tx, tenant string, r io.Reader, wantSHA256 string) (sha string, size int64, err error); Open(ctx context.Context, tenant, sha string) (io.ReadCloser, int64, error); Exists(ctx context.Context, tx pgx.Tx, tenant, sha string) (bool, error) }`
  - `func NewPostgres(pool *pgxpool.Pool) Store` — 1 MiB chunks, reads one
    short transaction per chunk like `bulk.shortReader`.
  - `var ErrHashMismatch = errors.New("files: content does not match its hash")`
  - `func Sweep(ctx context.Context, pool *pgxpool.Pool, tenant string) (int, error)`
    — deletes blobs no attachment or version row references (rows in the
    recycle bin still reference).

- [ ] **Step 1: Write failing tests:** `TestPutOpenRoundTrip` (3 MiB random
  bytes back intact, size right); `TestPutDedupes` (same bytes twice → one
  `blobs` row); `TestPutHashMismatch` (wrong `wantSHA256` → `ErrHashMismatch`,
  nothing stored); `TestPutEmpty` (zero bytes works, sha of empty);
  `TestSweepKeepsReferenced` (two attachments and one version share a blob;
  hard-delete one attachment, sweep, the blob remains and both others
  download; delete all, sweep, blob gone; a binned row keeps it);
  `TestTenantIsolation` (tenant B can't open tenant A's sha).
- [ ] **Step 2:** Run `go test -p 1 ./internal/files`. Expected: FAIL.
- [ ] **Step 3:** Implement. Hash while streaming (`io.TeeReader` into
  `sha256`), write chunks, check hash before committing the `blobs` row;
  `ON CONFLICT DO NOTHING` for dedupe.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(files): content-addressed blob store`.

---

### Task 6: File objects in the catalog and their record rules

**Files:**
- Create: `internal/metadata/seed_files.go`
- Modify: `internal/metadata/seed.go` (include `FileObjects()`)
- Create: `internal/records/files.go`, `internal/records/files_hooks.go`
- Test: `internal/records/files_test.go`, `internal/metadata/seed_files_test.go`

**Interfaces:**
- Consumes: Task 5 `files.Store` (records gets it through a package-level
  setter `records.SetBlobStore(files.Store)` called by platform at start).
- Produces:
  - `func FileObjects() []Object` — the four objects with the fields in the
    spec's Objects table; `Attachment.ParentId`,
    `ContentDocumentLink.LinkedEntityId` polymorphic (`ReferenceTo` lists
    every seeded record object plus custom objects resolved at check time).
  - Body/VersionData are not catalog columns: callers pass
    `data["Body"]`/`data["VersionData"]` as `io.Reader` (load) or base64
    `string` (REST); the hook stores the blob and sets `BodyLength` /
    `ContentSize` / `Checksum` (MD5 hex) / `blob_sha256`.
  - Hooks: ContentVersion create without `ContentDocumentId` creates the
    ContentDocument; in load mode a `ContentDocumentId` that names no
    existing document creates the document with that Id (the loader has
    already applied the ID rules), and links for owner and
    `FirstPublishLocationId` (`LoadSkip` for the links in load mode: links
    load as data); new version sets `IsLatest` and the document's
    `LatestPublishedVersionId`; Attachments and links go when their parent
    is deleted (cascade like `bin_cascade.go`).
  - Read access: Attachment follows read access to `ParentId`;
    ContentDocument/Version follow read access to any linked entity or
    ownership.

- [ ] **Step 1: Write failing tests:** `TestFileObjectsSeeded` (four objects
  with exact prefixes, describe lists `VersionData` as base64 type);
  `TestCreateVersionCreatesDocumentAndLinks` (one version → one document,
  owner link, `FirstPublishLocationId` link with `ShareType` `I`);
  `TestSecondVersionMovesLatest`; `TestAttachmentDeletedWithParent`
  (delete Account → attachment in the bin with it; undelete restores);
  `TestAttachmentReadFollowsParent` (user who can't read the account can't
  query its attachment); `TestChecksumIsMD5`; `TestSNOTEVersion` (`FileType`
  `SNOTE` stored and queryable).
- [ ] **Step 2:** Run `go test -p 1 ./internal/records ./internal/metadata -run 'File|Attachment|Version|SNOTE'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(records): Attachment, ContentDocument, ContentVersion, ContentDocumentLink`.

---

### Task 7: REST blob download, base64 create and OpenAPI

**Files:**
- Create: `internal/platform/blob_routes.go`
- Modify: the platform router file that registers sObject routes
- Modify: `api/candidate-openapi.yaml`
- Test: `internal/platform/blob_routes_test.go`; Task 16 adds the client steps

**Interfaces:**
- Produces routes: `GET /services/data/v{ver}/sobjects/Attachment/{id}/Body`
  and `GET /services/data/v{ver}/sobjects/ContentVersion/{id}/VersionData`
  streaming with `Content-Type` from the record (`application/octetstream`
  when blank, as Task 1 records), 404 `NOT_FOUND` when unreadable. JSON
  create with base64 `Body`/`VersionData` decodes and passes a reader.
  Multipart create returns the Salesforce error Task 1 records for an
  unsupported content type, logged as a gap.

- [ ] **Step 1: Write failing tests:** `TestDownloadBody` (bytes and type
  round-trip after base64 create); `TestDownloadUnreadable404`;
  `TestBase64InvalidRejected` (bad base64 → `INVALID_FIELD` style error from
  Task 1); `TestQueryDoesNotReturnBlob` (SOQL `SELECT Body FROM Attachment`
  returns the relative URL `/services/data/vXX.X/sobjects/Attachment/{id}/Body`,
  as Salesforce does); `TestBulkRefusesBlobColumn` (a Bulk ingest with a
  `Body` column fails the job with the error Task 1 records).
- [ ] **Step 2:** Run `go test -p 1 ./internal/platform ./internal/bulk -run 'Download|Base64|DoesNotReturnBlob|BlobColumn'`. Expected: FAIL.
- [ ] **Step 3:** Implement; call `records.SetBlobStore(files.NewPostgres(pool))`
  at server and CLI start, and run `files.Sweep` per tenant from the
  server's existing housekeeping loop (the `internal/bulk/housekeeping.go`
  pattern, hourly). Add the paths to the OpenAPI file with
  `x-source` pointing at the Task 1 evidence or public docs.
- [ ] **Step 4:** Run the tests and the OpenAPI validation test
  (`go test -p 1 ./internal/contract`). Expected: PASS.
- [ ] **Step 5:** Commit: `feat(api): file body download and base64 create`.

---

### Task 8: Load plan builder (pure)

**Files:**
- Create: `internal/load/plan.go`
- Test: `internal/load/plan_test.go`

**Interfaces:**
- Consumes: `metadata.Snapshot`.
- Produces:
  - `type Step struct{ Object string; Deferred []string }` — `Deferred` are
    field names left null in pass 1.
  - `type Plan struct{ Records []Step; Files []string; NaturalKey []string }`
  - `func BuildPlan(cat metadata.Snapshot, objects []string) (Plan, error)`
    — `objects` are the input's object names; error wraps
    `ErrCycleUnbreakable` naming the objects.
  - `var ErrCycleUnbreakable = errors.New("load: cycle with no nillable lookup")`
  - Fixed tie-break order: setup objects (User handled by the users phase,
    never a Step), then `Account, Contact, Lead, Campaign, Product2,
    Pricebook2, Opportunity`, then alphabetical. `Files` is
    `Attachment, ContentVersion, ContentDocumentLink` filtered to the input;
    `NaturalKey` is `RecordType, Profile, UserRole, Group, Pricebook2`
    filtered to the input (Pricebook2 rows that aren't standard still load as
    records).

- [ ] **Step 1: Write failing tests** with synthetic snapshots:
  `TestPlanParentsFirst` (Contact after Account, OpportunityLineItem after
  Opportunity and PricebookEntry); `TestPlanSelfReferenceDeferred`
  (Account step has `Deferred: ["ParentId"]`); `TestPlanTwoObjectCycle`
  (`A.B__c` → B nillable, `B.A__c` → A required: A loads first with
  `Deferred: ["B__c"]`, then B); `TestPlanUnbreakable` (both edges required →
  `ErrCycleUnbreakable` with both names); `TestPlanPolymorphicEdges`
  (a polymorphic field to Account and Lead orders after both);
  `TestPlanDeterministic` (100 shuffles of `objects` give the same plan);
  `TestPlanSkipsAbsentObjects` (input objects not in the catalog are left
  out; the dry run reported them).
- [ ] **Step 2:** Run `go test ./internal/load -run Plan`. Expected: FAIL.
- [ ] **Step 3:** Implement (Kahn's algorithm over edges that remain after
  deferring nillable edges inside strongly connected components; tie-break
  by the fixed order).
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(load): dependency plan with deferred references`.

---

### Task 9: Runs, steps, ID map and the users phase

**Files:**
- Create: `internal/load/run.go`, `internal/load/idmap.go`,
  `internal/load/users.go`, `internal/load/inputhash.go`
- Test: `internal/load/run_test.go`, `internal/load/users_test.go`,
  `internal/load/idmap_test.go`

**Interfaces:**
- Consumes: Task 2 tables, Task 3 load mode, `bundle.Input`.
- Produces:
  - `type DB interface` — the operator pool methods `internal/load` needs
    (`Begin`, `Acquire`, `Exec`, `QueryRow`); platform supplies the pool.
  - `func InputHash(in *bundle.Input, metadataPath string) (string, error)`
  - `type Run struct{ ID, Tenant, InputHash, SourceOrg, ActingUser, Phase, State string; Resumed bool }`
  - `func OpenRun(ctx context.Context, db DB, tenant, inputHash, sourceOrg, actingUser string, opts Options) (*Run, func(), error)`
    — resume / create / `ErrOtherRun`; returns an unlock func for the
    session advisory lock; `ErrAlreadyRunning` when locked.
  - `func Abandon(ctx context.Context, db DB, tenant string) error`;
    `func Latest(ctx context.Context, db DB, tenant string) (*Run, error)`
  - `func (r *Run) CompletePhase(ctx context.Context, tx pgx.Tx, phase string) error`
  - `type IDMap struct{...}` with
    `func (m *IDMap) Lookup(ctx context.Context, tx pgx.Tx, sourceID string) (target, object string, ok bool, err error)`
    (accepts 15 or 18 chars) and
    `func (m *IDMap) Put(ctx context.Context, tx pgx.Tx, sourceID, object, targetID string) error`.
    In-process cache is an optimization only.
  - `func SourceOrg(flag string, in *bundle.Input) (org string, warned bool)`
  - `type UserMapping map[string]string` and
    `func ReadUserMapping(r io.Reader) (UserMapping, error)` (header
    `SourceUserId,Target`; `Target` a username, `create` or `skip`).
  - `func (l *Loader) loadUsers(ctx context.Context) error` — the spec's
    five user rules, plus natural-key mapping for Profile, UserRole,
    Group (queues mapped to the acting user, `owner-queue-mapped`),
    RecordType and standard Pricebook2.

- [ ] **Step 1: Write failing tests:**
  - `TestOpenRunResumeCreateRefuse`: same hash resumes (`Resumed` true),
    different hash → `ErrOtherRun`, after `Abandon` a new run starts.
  - `TestOpenRunExclusive`: a second `OpenRun` while the first holds its
    lock → `ErrAlreadyRunning`.
  - `TestInputHashStable`: same files in a different argument order give
    the same hash; one changed byte gives a different hash.
  - `TestIDMap15And18`: `Put` with 18 chars, `Lookup` with the 15-char
    form finds it (Review Focus 1); `Put` of a second target for the same
    source fails with a unique violation.
  - `TestSourceOrgFallbacks`: flag, then manifest `source.orgId`, then
    `Organization.csv`, then `unknown` with `warned`.
  - `TestUsersMatchByUsernameThenEmail`, `TestUsersCreatedInactive` (no
    password, no login method, source Id kept, username suffixed
    `.migrated1` on collision), `TestUsersMappingFileWins`,
    `TestUsersSkip` (owner cells go to acting user, `user-skipped` count),
    `TestUnknownOwnerPlaceholder` ("Migrated user <id>", inactive,
    `user-placeholder`), `TestQueueOwnerMapped` (Review Focus 3),
    `TestProfileMappedByName` and fallback `profile-mapped`,
    `TestUsersPhaseIdempotent` (running it twice creates no extra users).
- [ ] **Step 2:** Run `go test -p 1 ./internal/load -run 'Run|InputHash|IDMap|SourceOrg|Users|Owner|Profile'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement. Users are created through the records setup
  write path (`setup_write_users.go`) with a load-mode principal acting as
  the acting user.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(load): runs, ID map and user mapping`.

---

### Task 10: Records phase — chunk loop, IDs and references

**Files:**
- Create: `internal/load/loader.go`, `internal/load/records.go`,
  `internal/load/resolve.go`, `internal/load/ids.go`, `internal/load/outcomes.go`
- Test: `internal/load/records_test.go`, `internal/load/resolve_test.go`

**Interfaces:**
- Consumes: Tasks 3, 4, 8, 9; `bulk.CellToValue(f metadata.Field, cell string, op string) (any, bool, *bulk.RowError)`
  with op `insert`; `bundle.ObjectFile.Header/Rows`; `recordid.Normalize`.
- Produces:
  - `type Options struct{ Tenant, ActingUser, SourceOrg, UsersFile, Metadata, Namespace string; Inputs []string; AcceptBlockers, SkipMetadata bool; Chunk int; Progress io.Writer; Limits bundle.Limits }`
  - `type Loader struct{...}`; `func New(db DB, records RecordsBinder, blobs files.Store, opts Options) *Loader`
  - `type RecordsBinder interface { Within(ctx context.Context, p policy.Principal, fn func(tx pgx.Tx, ops *records.Tx) error) error }`
    — platform builds a load-mode principal for the acting user.
  - `func (l *Loader) loadRecords(ctx context.Context) error`
  - `type Outcome struct{ Row int64; SourceID, Kind, Code string; Fields []string }`
    with `Kind` one of `loaded`, `already-loaded`, `skipped`, `failed`.
  - `func chooseID(ctx context.Context, tx pgx.Tx, o metadata.Object, sourceID string) (id string, reason string, err error)`
    — reason empty when kept, else `prefix-mismatch`, `id-taken` or
    `id-malformed`.
  - Progress line per committed chunk, exact format:
    `records <Object> pass <n>: <checkpoint> rows committed` (Task 16's crash
    step watches it).

- [ ] **Step 1: Write failing tests** (database, synthetic CSV in
  `internal/load/testdata/`):
  - `TestRecordsKeepSourceIDs`: accounts and contacts load with the CSV's
    IDs; `Contact.AccountId` points at the kept account ID.
  - `TestRecordsMixed15And18` (Review Focus 1) and `TestHeaderCase`
    (`ID`, `OWNERID`, `createddate`; Review Focus 2).
  - `TestRecordsRemapTaken`: an existing record already has the source ID →
    new ID, `id-remapped`/`id-taken`, references to it resolve to the new ID.
  - `TestCustomPrefixAdopted` and `TestCustomPrefixNotAdopted` (object
    already has a record → `prefix-not-adopted`, rows remapped).
  - `TestSelfReferenceNullInPass1`: after the records phase, `ParentId`
    is null and the step recorded the deferred cells.
  - `TestUnresolvedNillableNulled` (count and first five rows under
    `reference-unresolved` for the field) and
    `TestUnresolvedRequiredFails` (`INVALID_CROSS_REFERENCE_KEY` outcome).
  - `TestValueRejectedFailsRow`: a bad date fails only its row with the
    `bulk.CellToValue` code; neighbors in the chunk load (row-level savepoint
    per row, as Plan 32 ingest does).
  - `TestAlreadyLoadedSkipped`: rerun of the phase → every row
    `already-loaded`, record count unchanged.
  - `TestCheckpointResume`: stop after chunk 2 of 5 (cancel the context
    from the progress writer), rerun → rows 401… continue, total equals input.
  - `TestIdColumnMissingRefused`: an object CSV without `Id` → whole
    object skipped, `id-column-missing`.
  - `TestSourceDeletedSkipped`: `IsDeleted=true` rows → `source-deleted`.
  - `TestCountsAddUp`: for every object, loaded + already + skipped +
    failed = input rows.
- [ ] **Step 2:** Run `go test -p 1 ./internal/load -run 'Records|Header|Remap|Prefix|Unresolved|Value|Already|Checkpoint|IdColumn|SourceDeleted|CountsAddUp'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement. Per chunk: one `RecordsBinder.Within`; per row a
  savepoint; resolve cells; `chooseID`; `ops.Create` with `Id` and audit
  values; `IDMap.Put`; failures go to `row_outcomes`; then update the step
  checkpoint and counts, commit. Adopt prefixes before an object's first
  chunk in its own transaction holding the exclusive catalog lock.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(load): records phase with kept IDs and resume`.

---

### Task 11: References and derived phases

**Files:**
- Create: `internal/load/references.go`, `internal/load/derived.go`
- Test: `internal/load/references_test.go`

**Interfaces:**
- Consumes: Task 10 step state; Task 3 `RecomputeDerived`,
  `DeferredTouches`.
- Produces: `func (l *Loader) loadReferences(ctx context.Context) error`
  (pass 2 per Step with `Deferred`, load-mode `ops.Update` of just those
  fields, checkpointed); `func (l *Loader) runDerived(ctx context.Context) error`
  (collects touched parents recorded in `sc_load.steps.counts` per chunk —
  store them in a `derived` jsonb array per step — and calls
  `RecomputeDerived` in chunks of 200 ids).

- [ ] **Step 1: Write failing tests:** `TestSelfReferenceResolved`
  (Account hierarchy of depth 3 ends with the right `ParentId`s and the
  source `LastModifiedDate`); `TestReferencesResume` (stop mid-pass,
  rerun: every deferred field ends with the source value);
  `TestUnresolvedInPass2Nulled`; `TestDerivedTotalsMatch` (opportunity
  amounts and campaign counts equal what the normal path gives for the same
  data); `TestDerivedResume` (stop after first derived chunk, rerun, totals
  right).
- [ ] **Step 2:** Run `go test -p 1 ./internal/load -run 'Reference|Derived'`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(load): deferred references and derived recompute`.

---

### Task 12: Files phase

**Files:**
- Create: `internal/load/files.go`
- Test: `internal/load/files_test.go`

**Interfaces:**
- Consumes: Tasks 5, 6, 10; `bundle.Input.Binaries` keys
  (`Attachments/<Id>`, `ContentVersion/<Id>` for exports;
  `files/<sha256>` via `SalesCompelFileSha256` for bundles — the Plan 44
  conventions in `internal/dryrun/files.go`).
- Produces: `func (l *Loader) loadFiles(ctx context.Context) error`.
  Attachments, then ContentVersions sorted by `(ContentDocumentId,
  VersionNumber)` — the first version of a document requests the source
  `ContentDocumentId` as the document Id (`chooseID` rules for prefix
  `069`) — then ContentDocumentLinks (an existing identical link counts
  `already-loaded`). Chunk 20 rows for files (blobs are large), same
  checkpointing.

- [ ] **Step 1: Write failing tests:** `TestAttachmentsLoad` (parent
  resolved, bytes hash to source); `TestVersionsKeepDocumentID` (two
  versions of one document, source document ID kept, `IsLatest` on the
  second); `TestLinksLoad` (link to a contact resolved; link to an entity not
  loaded → `reference-unresolved`); `TestEnhancedNoteLoads` (SNOTE version);
  `TestFileMissingFails` (`file-missing`); `TestFileCorruptFails`
  (bundle hash mismatch → `file-corrupt`); `TestFilesResume` (stop after
  first chunk, rerun, no duplicate blob or record); `TestFilesDedupe`
  (Review Focus 4 at load level: two attachments with the same bytes → one
  blob).
- [ ] **Step 2:** Run `go test -p 1 ./internal/load -run 'Attachment|Version|Links|Note|File'`. Expected: FAIL.
- [ ] **Step 3:** Implement. Stream each binary from the bundle entry into
  `files.Store.Put` inside the chunk transaction.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(load): attachments, files, links and notes`.

---

### Task 13: Phase driver, reports and error files

**Files:**
- Create: `internal/load/run_phases.go`, `internal/load/report.go`,
  `internal/load/report_md.go`
- Test: `internal/load/report_test.go`, `internal/load/run_phases_test.go`

**Interfaces:**
- Consumes: everything in `internal/load`; `dryrun.Report`.
- Produces:
  - `type Result struct{ Run Run; Report Report; Exit int }`
  - `func (l *Loader) Run(ctx context.Context, dry func(context.Context) (dryrun.Report, error), deploy func(context.Context, []byte) error) (Result, error)`
    — runs phases from `Run.Phase`; `dry` and `deploy` are supplied by
    platform (Task 14).
  - `type Report struct` serialized as `load-report.json` with keys
    `format`, `version`, `run`, `inputHash`, `sourceOrg`, `tenant`,
    `actingUser`, `startedAt`, `finishedAt`, `acceptedBlockers`,
    `phases`, `objects` (per object and pass: `inputRows`, `loaded`,
    `alreadyLoaded`, `skipped` map, `failed` map, `remapped` map,
    `unresolved` map, `firstRows` map), `users` (`created`,
    `placeholders`, `matched`, `skipped`), `files` (`stored`, `bytes`,
    `deduped`), `derived` (`deferred`, `recomputed`).
  - `func WriteReports(dir string, r Report, outcomes OutcomeSource) error`
    — writes `load-report.json`, `load-report.md`, `errors/<Object>.csv`
    (header `Row,SourceId,Code,Message,Fields`), each by temp file and
    rename; called at the end of every phase.

- [ ] **Step 1: Write failing tests:** `TestReportNoValues` (a sentinel
  string in every CSV cell and file body of a fixture never appears in any
  written file or the progress output); `TestReportCountsAddUp`;
  `TestErrorFilesRebuiltOnResume` (failures from before a crash still
  appear after the resumed run finishes); `TestPhasesResumeFromRecorded`
  (a run whose phase is `references` skips dry-run, metadata, users and
  records); `TestExitCodes` (0 clean, 4 with one failed row);
  `TestRerunAfterAbandonDifferentInput` (Review Focus 5);
  `TestNoOutboxWrites` (row counts of `sc_bulk.job_events` and
  `sc_bulk.jobs` unchanged after a full load).
- [ ] **Step 2:** Run `go test -p 1 ./internal/load -run 'Report|ErrorFiles|Phases|ExitCodes|Abandon|Outbox'`. Expected: FAIL.
- [ ] **Step 3:** Implement. `load-report.md` order: failures, warnings,
  created users to review, counts.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(load): phase driver and load reports`.

---

### Task 14: Platform wiring, dry-run gate, metadata phase and `import load`

**Files:**
- Create: `internal/platform/load.go`
- Modify: `cmd/salescompel/import.go` (dispatch `dry-run` and `load`),
  create `cmd/salescompel/import_load.go`
- Modify: `internal/dryrun/data.go` (`id-column-missing` warning item),
  `internal/dryrun/codes.go`
- Modify: `internal/bundle/manifest.go` (`ManifestSource.OrgID string
  json:"orgId,omitempty"`), `internal/extract/run.go` (query
  `SELECT Id FROM Organization` and write it)
- Test: `cmd/salescompel/import_load_test.go`, `internal/platform/load_test.go`,
  `internal/dryrun/data_test.go`, `internal/extract/run_test.go`

**Interfaces:**
- Consumes: Task 13 `Loader.Run`; `Store.DryRun`; the Plan 35 deploy
  engine (submit a job, then `Engine.RunOnce` in a loop until the job is
  final; deadline 10 minutes, only a hang reaches it).
- Produces:
  - `type LoadOptions = load.Options` and
    `func (s *Store) Load(ctx context.Context, o LoadOptions) (load.Result, error)`
    — checks the acting user is active with `ModifyAllData` (exit 1
    otherwise), runs the dry run into `<out>/dry-run/`, gates on verdict
    (invalid → exit 3, blocked without accept → exit 2), runs the loader.
  - `func (s *Store) LoadStatus(ctx context.Context, tenant string) (*load.Run, load.Report, error)`
    and `func (s *Store) LoadAbandon(ctx context.Context, tenant string) error`.
  - CLI usage string, exact:
    `usage: salescompel import load --tenant <tenant> [--as <username>] [--metadata <zip>] [--users <csv>] [--source-org <id>] [--accept-blockers] [--skip-metadata] [--out <dir>] [--force] [--namespace <ns>] <input>... | --status | --abandon`
  - SIGINT/SIGTERM cancel the context after the current chunk; exit 1.

- [ ] **Step 1: Write failing tests:** CLI parse tests for every flag and
  the usage error; `TestLoadGateInvalid` (exit 3, no `sc_load.runs` row);
  `TestLoadGateBlocked` (exit 2; with `--accept-blockers` it runs and the
  run's `accepted_blockers` holds the counts); `TestLoadOtherRunExit5`;
  `TestLoadActingUserNeedsModifyAll`; `TestLoadDeploysMetadata` (a custom
  field from the metadata ZIP exists before records load; `--skip-metadata`
  doesn't deploy); `TestLoadStatusAndAbandon`; `TestDryRunIdColumnMissing`;
  `TestManifestOrgID` round-trip and the extractor writing it.
- [ ] **Step 2:** Run `go test -p 1 ./cmd/salescompel ./internal/platform ./internal/dryrun ./internal/bundle ./internal/extract -run 'Load|IdColumn|OrgID'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(cmd): salescompel import load`.

---

### Task 15: Notes & Attachments related list

**Files:**
- Create: `web/src/components/record/NotesAttachmentsList.vue` (follow the
  existing related-list component's location and pattern)
- Modify: the record page component(s) that render related lists
- Modify: the web message catalogs (every catalog gets the new keys)
- Test: a component unit test next to the existing related-list tests

**Interfaces:**
- Consumes: SOQL over REST (`Attachment WHERE ParentId`,
  `ContentDocumentLink WHERE LinkedEntityId` with `ContentDocument`
  fields) and the Task 7 download URLs.
- Produces: a list with columns Title, Type, Size, Owner, Last Modified;
  click downloads; an SNOTE row opens a read-only dialog with the note
  text (dialog per `docs/ui-ux.md`: Escape and the close button close it,
  focus returns to the row). Empty state text from the catalogs.

- [ ] **Step 1: Write the failing component test:** given mocked query
  results with one attachment, one PDF file and one SNOTE, it renders three
  rows with formatted sizes, the download link for the first two points at
  the Body/VersionData URLs, and clicking the note opens the dialog.
- [ ] **Step 2:** Run the web unit test command for that file. Expected: FAIL.
- [ ] **Step 3:** Implement and add catalog keys.
- [ ] **Step 4:** Run the test, the web type check and build. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(web): Notes & Attachments related list`.

---

### Task 16: Fixtures and CI acceptance steps

**Files:**
- Create: `compat/fixtures/plan-45/clean/` (Data Export layout: CSVs,
  `Attachments/`, `ContentVersion/`, metadata ZIP source),
  `compat/fixtures/plan-45/second-export/`, `compat/fixtures/plan-45/users.csv`
- Create: `compat/clients/node/src/candidate-load.ts`,
  `compat/clients/node/src/candidate-load-crash.ts`,
  `compat/clients/node/src/candidate-files-rest.ts`, and a Python step for
  simple-salesforce file create/download where the Plan 32 Python steps live
- Modify: the acceptance group registration
  (`candidate-acceptance-groups.ts`) to add steps `import/load-clean`,
  `import/load-crash`, `import/load-rerun`, `import/load-refusals`,
  `import/files-rest`

**Interfaces:**
- Consumes: the built binary and a provisioned tenant, as
  `candidate-dry-run.ts` does.

- [ ] **Step 1:** Build the `clean` fixture per the spec's `import/load-clean`
  row: users (one inactive, one owner ID absent from `User.csv`), three-level
  account hierarchy, contacts with 15-char `AccountId`s, opportunities with
  line items and `OpportunityHistory`, a campaign with two custom statuses
  and members, a custom object with prefix `a0X` and its metadata, two
  attachments with identical bytes, a document with two versions and links,
  one SNOTE. `second-export` = `clean` plus one account.
- [ ] **Step 2:** Write `import/load-clean`: exit 0; JSforce retrieves each
  fixture account by its source ID; checks `CreatedDate`, `OwnerId` (the
  inactive user), `ParentId`s, `OpportunityHistory` count equals the
  fixture's, campaign statuses equal the fixture's two, opportunity amounts
  equal the fixture's line totals, the custom object's records keep `a0X`
  IDs, and a downloaded VersionData hashes to the fixture file.
- [ ] **Step 3:** Write `import/load-crash`: start the binary, read stdout
  until `records Contact pass 1: 400 rows committed`, SIGKILL; rerun, read
  until the first `files` progress line, SIGKILL; rerun to exit 0; compare
  table counts with `load-clean`'s expected counts (use a fixture with
  ≥ 1,000 contacts so several chunks exist).
- [ ] **Step 4:** Write `import/load-rerun` (same input → exit 0, every row
  `alreadyLoaded`, row counts unchanged; `second-export` → exactly one new
  account) and `import/load-refusals` (invalid → 3, blocked → 2, different
  input during an unfinished run → 5; no record rows written in each).
- [ ] **Step 5:** Write `import/files-rest` with JSforce and
  simple-salesforce: base64 create of Attachment and ContentVersion, query,
  download, compare bytes.
- [ ] **Step 6:** Run the Node type check. Don't run the acceptance locally
  (AGENTS.md).
- [ ] **Step 7:** Commit: `test(acceptance): data load, crash, rerun and file steps`.

---

### Task 17: Documentation and records

**Files:**
- Create: `docs/migration/load.md`
- Modify: `docs/migration/dry-run-codes.md` (a section per new code),
  `docs/compat/plan-45-data-load.md`, the roadmap
  (`docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md`,
  implementation record under Plan 45), `docs/paths/plan-40-activities-notes.md`
  (note: classic `Note` loads through Plan 45's loader once defined; no
  loader change needed), `docs/migration/bundle-format.md` (`source.orgId`),
  `openspec/changes/plan-45-data-load/tasks.md`
- Test: the existing codes-documentation test covers the new codes

- [ ] **Step 1:** Write `load.md`: running a load, the users mapping file,
  reading the report and error files, resuming after a crash, `--status`
  and `--abandon`, what to do with created users, and the gaps first.
- [ ] **Step 2:** Add the code sections; run
  `go test ./internal/dryrun -run Codes` (or the load package's codes
  test). Expected: PASS.
- [ ] **Step 3:** Finish the compat record (decisions as built, gaps,
  evidence with local test commands and results; CI run URL after push).
- [ ] **Step 4:** Run `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`,
  `gofmt -l .`, `go vet ./...`. Expected: clean.
- [ ] **Step 5:** Commit: `docs(migration): data load guide, codes and records`.

---

## After the tasks

Final whole-branch review, then push `plan-45-data-load` for CI
(AGENTS.md "Plan verification in CI"). Report the run URL and each failed
job with its failure; fix on the branch; merge after green CI.

# Plan 46 — Reconciliation and Export Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `salescompel import reconcile` proves a load (or an export)
matches its input with zero unexplained differences, and `salescompel
export --tenant` writes the tenant as a portable bundle v1 through the
existing extractor, run in process.

**Architecture:**
- **`internal/reconcile`** (new) streams the input, computes each row's
  expected record from the load's own rules (shared from `internal/load`,
  not copied), reads the actual records through `records.Tx` SOQL in
  chunks, compares canonical values and hashes, runs a reverse pass for
  records missing from the input, and writes the reports.
- **`internal/load`** exports the few rules and lookups the reconciler
  needs: written columns, ID map lookup with the alias flag, the complete
  run for an input hash, row outcomes, the source binary of a file row and
  the default acting user.
- **`internal/platform`** wires `Store.Reconcile` and `Store.Export`: an
  `http.RoundTripper` that serves requests with the in-process handler, and
  a short-lived `PlatformCLI` access token revoked when the export ends.
  **`internal/extract`** gains `Options.SourceKind`. **`cmd/salescompel`**
  adds `export` and `import reconcile`.

**Tech Stack:** Go 1.25, PostgreSQL 17, pgx v5, standard library only;
TypeScript acceptance steps in `compat/clients/node` with JSforce.

**Spec:** [Plan 46 design](../specs/2026-12-10-plan-46-reconciliation-export-design.md).
The maintainer chose the in-process export and approved the designer's
calls on 2026-12-10; the spec's "Designer's calls to check" are binding.
Issue #36.

## Global Constraints

- **Clean room:** no Salesforce CLI, Data Loader, plugin or SDR source
  (CLEAN_ROOM.md).
- **No identifiers** (org id, host, username, session, token) in committed
  files. Fixtures are the synthetic Plan 45 ones.
- **No record values** in `reconcile-report.json`, `reconcile-report.md`,
  `differences/*.csv` or stdout: row numbers, IDs, codes, field names,
  counts and hashes only.
- **Reconcile writes nothing to the database.** Export writes only its
  access token row, revoked (`RevokeToken`) when the command ends, on
  success and on error. The token is never printed, logged or written to a
  file.
- **One read path:** export runs `extract.Run` through the platform HTTP
  handler; no direct table reads for export.
- **Exit codes, exact.** Reconcile: 0 no unexplained differences, 4
  unexplained differences, 5 nothing to compare against, 3 invalid input,
  1 could not run. Export: `extract`'s codes.
- **Formats, exact:** `"format": "salescompel-reconcile-report"`,
  `"version": 1`; modes `load` and `export`; bundle manifest
  `source.kind` `"salescompel"`.
- **Defaults, exact:** `--out` `./reconcile-report`; chunk 200 rows;
  source org resolved by `load.SourceOrg` (flag, manifest, `Organization.csv`,
  `unknown`).
- **Codes (new, exact).** Explained: `id-remapped`,
  `reference-unresolved`, `user-skipped`, `owner-queue-mapped`,
  `owner-substituted`, `audit-user-substituted`, `derived-child-missing`,
  `changed-after-load`, `changed-after-export`, `deleted-after-load`,
  `deleted-after-export`, `other-input`, `load-gap`, `source-deleted`, plus every failure or skip
  code the load recorded for the row. Unexplained: `value-differs`,
  `derived-differs`, `record-missing`, `record-not-exported`,
  `object-not-exported`, `user-unmapped`, `file-differs`.
- **Report note (not a difference):** `input-hash-differs` when `--run`
  names a run whose input hash differs.
- **Row outcomes, exact:** `matched`, `differs`, `absent`, `not-compared`.
- **No migration, no new HTTP endpoint, no OpenAPI change.** If one turns
  out to be needed, stop and raise it.
- **Timing:** no wall-clock limits in tests; waits use deadlines in seconds.
- **File size:** no source file over 500 lines (`sh scripts/check-file-size.sh`).
- **Commits:** `git commit -s`, message carries `Refs #36`.
- **Local checks per task:** focused `go test -p 1` for touched packages,
  `go vet ./...`, `gofmt -l .`; for the Node task the type check; file size
  and DCO. Acceptance and the full Go suite run in CI only. Database tests
  use the `sc-p46-pg` container on 55446 (memory "Local test database").
- **Work location:** commits on local `main`; when every task and the final
  review are done, push as branch `plan-46-reconciliation-export`.

## Review Focus

1. **15-character IDs in the input:** a `Contact.AccountId` of 15
   characters compares equal to the 18-character target; an input `Id` of
   15 characters finds its record (test in Task 5).
2. **Numbers spelled differently:** `1000`, `1000.0`, `1000.00` and
   `1E3` in a currency column of scale 2 compare equal; `-0` equals `0`
   (test in Task 2).
3. **Datetimes in other offsets:** `2021-01-05T09:30:01.000+0000`,
   `2021-01-05T10:30:01+01:00` and `2021-01-05T09:30:01Z` compare equal
   (test in Task 2).
4. **An export interrupted by an error:** the access token is revoked and
   `<out>.partial` removed when the extractor fails halfway (test in
   Task 8).
5. **A reconcile of an input loaded across an abandoned run and a complete
   run:** rows loaded by the abandoned run are compared like the complete
   run's, not reported as `record-missing` or `other-input` (test in
   Task 6).

---

### Task 1: Records skeleton and OpenSpec change

**Files:**
- Create: `docs/compat/plan-46-reconciliation-export.md`
- Create: `openspec/changes/plan-46-reconciliation-export/proposal.md`,
  `tasks.md`, `specs/migration/spec.md` (shape of
  `openspec/changes/plan-45-data-load/`)

- [ ] **Step 1:** Review Salesforce release notes since Plan 45 for Data
  Export or audit-field changes; if they can't be read, record gap
  `G46-01`.
- [ ] **Step 2:** Write the compat page: Summary, Decisions D46-01 to
  D46-14 (the spec's thirteen designer's calls, plus "in-process export,
  maintainer's choice"), Gaps (start with: recycle-bin rows not exported,
  load provenance not exported, permissions/sharing/report reconciliation,
  no repair, the export check's `SystemModstamp` false pass, org IDs equal
  across servers for equal tenant names), "What a SalesCompel export contains" (placeholder, filled in
  Task 8), Evidence (placeholder).
- [ ] **Step 3:** Write the OpenSpec proposal (Why, What Changes, Impact)
  and tasks list (one line per task of this plan).
- [ ] **Step 4:** Commit: `docs(compat): Plan 46 records skeleton`.

---

### Task 2: Canonical values and hashes

**Files:**
- Create: `internal/reconcile/canonical.go`, `internal/reconcile/canonical_test.go`

**Interfaces:**
- Produces:
  - `func Canonical(f metadata.Field, v any) (string, error)`: `v` is either
    a `bulk.CellToValue` result or a SOQL row value for `f`; `nil` and `""`
    give `""`.
  - `func RecordHash(values map[string]string) string`: lowercase hex
    SHA-256 over the names sorted, each as `name + "\x1f" + value + "\x1e"`.
  - `func Digest(hashes []string) string`: hex SHA-256 over the sorted
    hashes joined with `"\n"`; `Digest(nil)` is the hash of the empty
    string.

- [ ] **Step 1: Write the failing tests** `TestCanonicalByType` (table:
  text keeps spaces, `"a\r\nb"` → `"a\nb"`; multi-picklist `"b;a"` →
  `"a;b"`; currency scale 2: `1000`, `"1000.0"`, `"1000.00"`, `"1E3"` →
  `"1000"`, `-0` → `"0"`, `"12.50"` → `"12.5"`; boolean `true`, `"TRUE"`,
  `"1"` → `"true"`; date `"2021-01-05"`; datetime
  `"2021-01-05T09:30:01.000+0000"`, `"2021-01-05T10:30:01+01:00"`,
  `"2021-01-05T09:30:01Z"` → `"2021-01-05T09:30:01.000Z"`; 15-char ID →
  its 18-char form; `nil` and `""` → `""`), `TestRecordHashOrderFree`
  (same map built in two orders gives one hash; changing one value changes
  it), `TestDigestSorted`.
- [ ] **Step 2:** Run `go test ./internal/reconcile/ -run 'Canonical|RecordHash|Digest'`. Expected: FAIL (package missing).
- [ ] **Step 3:** Implement in `canonical.go`. Decimal normalization uses
  `math/big` (`big.Rat`), never `float64` formatting; IDs use
  `recordid.Normalize`.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(reconcile): canonical values and record hashes`.

---

### Task 3: Shared load rules

**Files:**
- Modify: `internal/load/resolve.go` (export the column rules),
  `internal/load/idmap.go`, `internal/load/run.go`,
  `internal/load/outcomes.go`, `internal/load/files_rows.go`,
  `internal/load/users.go`
- Test: `internal/load/shared_test.go`

**Interfaces:**
- Produces (all in package `load`; existing behavior unchanged, the
  loader calls the exported forms):
  - `type Column struct { Index int; Field metadata.Field }`
  - `func WrittenColumns(o metadata.Object, header []string) (cols []Column, idCol, deletedCol int, ignored []string)`:
    the columns a load writes in pass 1 or pass 2 (`LoadCreateable`, or a
    reference field that is `LoadUpdateable`), with the OpportunityLineItem
    `TotalPrice` rule; `ignored` as `rowShape.ignored`. `newRowShape` is
    built on it.
  - `func (m *IDMap) LookupKind(ctx context.Context, tx pgx.Tx, sourceID string) (target, object string, alias, ok bool, err error)`;
    `Lookup` calls it.
  - `func CompleteRun(ctx context.Context, db DB, tenant, inputHash string) (*Run, time.Time, error)`:
    the latest `complete` run with that hash and its `finished_at`;
    `ErrNoRun` when none; `ErrRunUnfinished` when the newest run with that
    hash is `running`.
  - `func OwnRunIDs(ctx context.Context, tx pgx.Tx, run *Run) ([]string, error)`:
    the run plus the abandoned runs it took over (`ownRunsSQL`).
  - `type RowOutcome struct { Row int64; SourceID, Outcome, Code string; Fields []string }`
  - `func EachOutcome(ctx context.Context, tx pgx.Tx, runIDs []string, object string, fn func(RowOutcome) error) error`
    in row order.
  - `func SourceBinary(in *bundle.Input, object string, header, cells []string) (e bundle.Entry, wantSHA string, ok bool)`;
    `fileLoad.binary` calls it.
  - `func DefaultActor(ctx context.Context, db DB, tenant, username string) (id, name string, err error)`:
    the `resolveActor` query and the `ModifyAllData` check;
    `ErrActingUser` otherwise.

- [ ] **Step 1: Write the failing tests** `TestWrittenColumnsMatchesRowShape`
  (for the fixture headers of Account, Opportunity, OpportunityLineItem,
  Campaign: `WrittenColumns` cols are `rowShape.cols` plus `rowShape.late`,
  same `ignored`), `TestLookupKindAlias` (DB: an `id_alias` row gives
  `alias=true`, an `id_map` row `alias=false`, the map wins over an alias),
  `TestCompleteRun` (DB: complete, running, abandoned, other hash),
  `TestEachOutcomeAcrossRuns`, `TestSourceBinaryKinds` (Data Export
  `Attachments/<Id>`, bundle `SalesCompelFileSha256`).
- [ ] **Step 2:** Run `go test -p 1 ./internal/load/ -run 'WrittenColumns|LookupKind|CompleteRun|EachOutcome|SourceBinary'`. Expected: FAIL.
- [ ] **Step 3:** Implement; refactor the private callers onto the exported
  functions. Don't change any load result.
- [ ] **Step 4:** Run `go test -p 1 ./internal/load/`. Expected: PASS
  (whole package, so the loader's tests prove nothing moved).
- [ ] **Step 5:** Commit: `refactor(load): share column, ID map and run rules`.

---

### Task 4: Codes, report and writers

**Files:**
- Create: `internal/reconcile/codes.go`, `internal/reconcile/report.go`,
  `internal/reconcile/report_md.go`, `internal/reconcile/report_write.go`,
  `internal/reconcile/report_test.go`, `internal/reconcile/codes_doc_test.go`

**Interfaces:**
- Produces:
  - Code constants for every code in Global Constraints and
    `func Explained(code string) bool` (unknown codes, i.e. copied load
    failure codes, are explained).
  - `type Difference struct { Row int64; SourceID, TargetID, Code string; Fields []string }`
  - `type ObjectResult struct { Object string; InputRows, Matched, Differs, Absent, NotCompared, Extras int64; Codes map[string]int64; FirstRows map[string][]int64; Ignored []string; Digest string }`
    (JSON names camelCase).
  - `type Report struct { Format string; Version int; Mode, Tenant, SourceOrg, InputHash, Run string; ReferenceTime, StartedAt, FinishedAt time.Time; Objects []ObjectResult; Changed []Difference; Explained, Unexplained int64 }`
  - `func (r *Report) Add(object string, d Difference)` (counts, first five
    rows per code, explained/unexplained totals) and
    `func (r Report) ExitCode() int` (0 or 4).
  - `type DiffWriter` with `func NewDiffWriter(dir string) (*DiffWriter, error)`,
    `func (w *DiffWriter) Write(object string, d Difference) error`
    (columns `Row,SourceId,TargetId,Code,Explained,Fields`, fields joined
    with `;`), `Close() error`.
  - `func WriteReport(dir string, r Report, force bool) error`: JSON and
    Markdown; refuses a non-empty `dir` without `force`.

- [ ] **Step 1: Write the failing tests** `TestReportArithmetic` (adding
  differences keeps `Matched+Differs+Absent+NotCompared == InputRows` when
  the caller counts rows; explained and unexplained totals; `FirstRows`
  holds five), `TestExitCode`, `TestMarkdownOrder` (unexplained section
  first, then changed records, then explained by code, then counts),
  `TestNoValuesWritten` (a `Difference` can't carry a value: the CSV header
  is exactly the six columns), `TestEveryCodeDocumented` (every constant
  has a `### <code>` section in `docs/migration/reconcile.md`; the file is
  created in Task 10, so the test is skipped with a message until it
  exists, and Task 10 removes the skip).
- [ ] **Step 2:** Run `go test ./internal/reconcile/ -run 'Report|Exit|Markdown|NoValues|Documented'`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(reconcile): codes and reports`.

---

### Task 5: The expected record

**Files:**
- Create: `internal/reconcile/expect.go`, `internal/reconcile/mapper.go`,
  `internal/reconcile/expect_test.go`

**Interfaces:**
- Consumes: Task 2 `Canonical`; Task 3 `WrittenColumns`, `IDMap.LookupKind`.
- Produces:
  - `type Mapper interface { Map(ctx context.Context, tx pgx.Tx, sourceID string) (target, object string, alias, ok bool, err error) }`;
    `func LoadMapper(run *load.Run) Mapper` (wraps `load.NewIDMap(run).LookupKind`);
    `func IdentityMapper() Mapper` (normalizes, returns the ID itself,
    `object` from the key prefix via the catalog, `alias=false`).
  - `type Expected struct { TargetID string; Values map[string]string; Rules map[string]string; NotCompared []string }`:
    `Values` canonical by field name, `Rules` field → explained code when a
    rule changed the value, `NotCompared` fields skipped by a rule.
  - `type Expecter struct` built by
    `func NewExpecter(cat metadata.Snapshot, o metadata.Object, header []string, m Mapper, actorID string, mode string) *Expecter`
    and `func (e *Expecter) Expect(ctx context.Context, tx pgx.Tx, cells []string) (Expected, error)`.
  - `func (e *Expecter) Ignored() []string`.

Rules, exactly as the spec's "The expected record" table: references
through the mapper (unmapped nillable → `""` with `reference-unresolved`);
`OwnerId` alias hit → acting user mapping as stored, code `user-skipped`
when the source user is in the users file as `skip`, `owner-queue-mapped`
for a `00G` source, else `owner-substituted`; unmapped owner → acting user,
`owner-substituted`; `CreatedById`/`LastModifiedById` likewise with
`audit-user-substituted`, blank → acting user; blank `CreatedDate` /
`LastModifiedDate` and blank stage-derived fields → `NotCompared`;
`TargetID != source` → `Rules["Id"] = "id-remapped"`;
`CampaignMember.FirstRespondedDate` → `NotCompared` (`load-gap`, G45-15).
In `export` mode only identity applies: no substitution rules.

- [ ] **Step 1: Write the failing tests** (DB-backed, `dbtest` helpers as
  in `internal/load`): `TestExpectReferenceMapped` (15-char `AccountId`
  maps to the 18-char target), `TestExpectUnresolvedNillable`,
  `TestExpectOwnerRules` (alias skip, queue `00G…`, unmapped),
  `TestExpectAuditBlank`, `TestExpectRemappedID`,
  `TestExpectStageBlankNotCompared`, `TestExpectExportIdentity` (no rules
  fire; a 15-char `Id` gives the 18-char target).
- [ ] **Step 2:** Run `go test -p 1 ./internal/reconcile/ -run Expect`. Expected: FAIL.
- [ ] **Step 3:** Implement. Values convert with `bulk.CellToValue(f, v, "insert")`
  then `Canonical`; a cell that doesn't convert is expected as absent, so
  the record lookup decides.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(reconcile): expected record from the load rules`.

---

### Task 6: Comparison, reverse pass, users and files

**Files:**
- Create: `internal/reconcile/reconciler.go`, `internal/reconcile/compare.go`,
  `internal/reconcile/reverse.go`, `internal/reconcile/files.go`,
  `internal/reconcile/users.go`, `internal/reconcile/reconciler_test.go`,
  `internal/reconcile/reverse_test.go`

**Interfaces:**
- Consumes: Tasks 2–5; `load.RecordsBinder`, `load.DB`, `load.InputHash`,
  `load.SourceOrg`, `records.Tx.QueryEach`, `records.Tx.BlobRef`.
- Produces:
  - `type Options struct { Tenant, SourceOrg, Metadata, RunID, Namespace, Out string; Inputs []string; Limits bundle.Limits; Force bool; Chunk int; Progress io.Writer }`
  - `type Result struct { Exit int; Report Report }`
  - `func New(db load.DB, rb load.RecordsBinder, o Options) *Reconciler`
  - `func (r *Reconciler) Run(ctx context.Context) (Result, error)`
  - `var ErrNothingToCompare`; `Run` returns it with `Exit: 5`.

Behavior:
- **Mode:** `RunID` set → that run (must be complete and in the tenant,
  else exit 5; a differing input hash adds the `input-hash-differs` note);
  else `load.CompleteRun` for `load.InputHash(in, Metadata)` → `load` mode with
  `LoadMapper`, actor = run's acting user, reference time = run finish;
  else the tenant's `Organization` Id equals the resolved source org →
  `export` mode, actor = `load.DefaultActor(…, "")`, reference time =
  manifest `createdAt`; else exit 5. Invalid input (dry-run rules, via
  `bundle.Open` problems) → exit 3.
- **Forward pass** per input object, in chunks of `Chunk` (default 200):
  `Expect` each row; one SOQL per chunk `SELECT Id, SystemModstamp, <compared fields> FROM <Object> WHERE Id IN (…)`
  with `all=true` through `rb.Within` (as the actor); compare
  `RecordHash` first, fields only on mismatch. Field differences: equal to
  expected but a rule fired → the rule's code (explained); not equal and
  `SystemModstamp` after the reference time → `changed-after-load` /
  `changed-after-export`, recorded in `Report.Changed`; not equal on a
  derived field (`Opportunity.Amount`, Campaign `Number*`, Quote totals)
  → `derived-child-missing` if any child row of that parent ended
  `absent` with an explained code, else `derived-differs`; otherwise
  `value-differs`. No live record → `absent`: the row's load outcome code
  from `load.EachOutcome` over `load.OwnRunIDs`, `source-deleted` for an
  input `IsDeleted=true`, `deleted-after-load` / `deleted-after-export`
  when the record is in the recycle bin (also in `Report.Changed`), else
  `record-missing`. Natural-key objects
  (Organization, Profile, UserRole, Group, RecordType, standard
  Pricebook2) → `not-compared` after a mapping check.
- **Users** (load mode): every `User.csv` row and owner-column user must map
  (`LookupKind` hit) or be `skip` in the users file; else `user-unmapped`.
  Export mode: User compared by value like any object.
- **Files:** for Attachment and ContentVersion rows, `BlobRef(…).SHA` must
  equal the input binary's SHA-256 (hashed while streaming from
  `load.SourceBinary`), and `ContentVersion.Checksum` must equal the MD5
  of the same stream; else `file-differs`.
- **Reverse pass** (`reverse.go`): load mode, `sc_load.id_map` rows for the
  source org whose object is compared by value in this input (never
  User, natural-key objects or `sc_load.id_alias`) and whose source ID
  wasn't seen; seen
  IDs go into a `TEMP` table per object. The record exists → `other-input`
  (explained, extras); in the bin → `deleted-after-load`; gone →
  `record-missing`. Export mode: each compared object's records whose ID
  wasn't seen: `SystemModstamp` at or after `createdAt` (truncated to the
  second) → `changed-after-export`,
  else `record-not-exported`; every queryable catalog object with rows
  that has no CSV and isn't in the manifest's `inaccessible` →
  `object-not-exported`.
- Progress lines to `Progress`: `reconcile <Object>: <n> rows compared`.

- [ ] **Step 1: Write the failing tests** (DB-backed; load the Plan 45
  `clean` fixture with `load.New(...).Run` as `internal/load`'s tests do):
  `TestReconcileCleanLoad` (exit 0, `Unexplained == 0`, `id-remapped` and
  `reference-unresolved` counts equal the load report's),
  `TestReconcileEditedField` (an update through `records.Tx` after the run
  → `changed-after-load`, exit 0), `TestReconcileTamperedValue` (an SQL
  update that keeps `SystemModstamp` → `value-differs` naming the field,
  exit 4), `TestReconcilePurgedRecord` (hard delete → `record-missing`,
  exit 4), `TestReconcileBinnedRecord` (soft delete → `deleted-after-load`,
  exit 0), `TestReconcileByRunID` (inputs copied to another folder: hash
  match fails, `RunID` succeeds with the `input-hash-differs` note, exit 0),
  `TestReverseIgnoresUsersAndAliases` (placeholder users and queue aliases
  from the clean fixture are not extras), `TestReconcileFailedRowsExplained` (refusals fixture loaded with
  `--accept-blockers`; failed rows `absent` with the load's code, exit 0),
  `TestReconcileAbandonedThenComplete` (Review Focus 5),
  `TestReconcileDerivedDiffers` (an `Opportunity.Amount` cell edited in a
  copy of the input → `derived-differs`), `TestReconcileFileDiffers`
  (a blob chunk altered → `file-differs`), `TestReconcileNothingToCompare`
  (exit 5), `TestReconcileCountsAddUp` (every object:
  `Matched+Differs+Absent+NotCompared == InputRows`),
  `TestReconcileWritesNothing` (row counts of every `sc_load`, `sc_files`
  and record table unchanged), `TestReverseOtherInput` (`second-export`
  fixture loaded after `clean`; reconciling `clean` reports the extra
  account as `other-input`, exit 0).
- [ ] **Step 2:** Run `go test -p 1 ./internal/reconcile/`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run `go test -p 1 ./internal/reconcile/`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(reconcile): compare a load with its input`.

---

### Task 7: `import reconcile` command

**Files:**
- Create: `internal/platform/reconcile.go`, `cmd/salescompel/import_reconcile.go`,
  `cmd/salescompel/import_reconcile_test.go`
- Modify: `cmd/salescompel/import.go` (dispatch `reconcile`)

**Interfaces:**
- Consumes: Task 6 `reconcile.New`, `Options`, `Result`.
- Produces: `func (s *Store) Reconcile(ctx context.Context, o reconcile.Options) (reconcile.Result, error)`
  (uses `loadBinder{s}` and `s.pool`).

Usage line, exact:
`usage: salescompel import reconcile --tenant <tenant> [--source-org <id>] [--metadata <zip>] [--run <id>] [--out <dir>] [--force] [--namespace <ns>] [--max-entry-size <bytes>] <input>...`

- [ ] **Step 1: Write the failing tests** `TestParseReconcile` (required
  `--tenant` and at least one input; defaults `./reconcile-report`, chunk
  200, `bundle.DefaultLimits`), `TestReconcileExitCodes` (fake store
  returning each `Exit`; stdout holds the summary line
  `reconcile: <mode>, <n> unexplained, <m> explained, report <dir>` and no
  values).
- [ ] **Step 2:** Run `go test ./cmd/salescompel/ -run Reconcile`. Expected: FAIL.
- [ ] **Step 3:** Implement, following `import_load.go` (operator store from
  `MIGRATION_DATABASE_URL`, SIGINT cancels, exit 1).
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(cli): import reconcile`.

---

### Task 8: In-process export

**Files:**
- Modify: `internal/extract/run.go` (`Options.SourceKind`, used in both
  `bundle.ManifestSource` literals; default `"salesforce"`)
- Create: `internal/platform/export.go`, `internal/platform/inprocess.go`,
  `internal/platform/export_test.go`, `cmd/salescompel/export.go`,
  `cmd/salescompel/export_test.go`
- Modify: `cmd/salescompel/main.go` (dispatch `export`, opened like `serve`
  with `OpenRuntime`)
- Modify: `docs/compat/plan-46-reconciliation-export.md` (the inventory)

**Interfaces:**
- Produces:
  - `func InProcessTransport(h http.Handler) http.RoundTripper`: serves the
    request with `h.ServeHTTP` into a recorder-backed response; streams
    bodies through an `io.Pipe` so large blobs aren't buffered whole.
  - `type ExportOptions struct { Tenant, As string; Extract extract.Options }`
  - `func (s *Store) Export(ctx context.Context, o ExportOptions) (extract.Summary, error)`:
    resolve the user (`--as` or the tenant's first active System
    Administrator), refuse unless active with `ViewAllData` or
    `ModifyAllData` (`ErrExportUser`), `IssueTokens` for
    `PlatformCLIClientID` with a 1-hour TTL, `defer RevokeToken` on a
    fresh context, build `NewHandlerWithOptions(s, "", Options{PublicURL: "http://salescompel.internal"})`,
    `extract.NewClient("http://salescompel.internal", token, apiVersion, &http.Client{Transport: InProcessTransport(h)})`,
    run `extract.Run` with `SourceKind: "salescompel"`.

Usage line, exact:
`usage: salescompel export --tenant <tenant> --out <dir> [--as <username>] [--api-version 65.0] [--objects A,B] [--no-data] [--no-metadata] [--no-files] [--force]`

- [ ] **Step 1: Write the failing tests** `TestExtractSourceKind` (fake
  client; manifest says `salescompel`; default stays `salesforce`),
  `TestInProcessTransportStreams` (a handler writing 8 MiB in pieces is
  read back intact; the transport never opens a socket: the request URL's
  host is unresolvable), `TestExportBundle` (DB: tenant with the Plan 45
  fixture loaded; bundle has `source.kind` `salescompel`, the tenant's
  org ID, `data/Account.csv` with the fixture's account count, `files/`
  entries for every stored blob), `TestExportRefusesUser` (a user without
  `ViewAllData`: `ErrExportUser`, no `--out` written, no token row),
  `TestExportRevokesToken` (after success and after an extractor failure
  injected through a cancelled context: no live `oauth_access_tokens` row
  for the run, `<out>.partial` gone), `TestExportCLI` (flags, usage, the
  token never appears in stdout or stderr).
- [ ] **Step 2:** Run `go test -p 1 ./internal/extract/ ./internal/platform/ ./cmd/salescompel/ -run 'SourceKind|InProcess|Export'`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Run `export` locally against the `sc-p46-pg` tenant
  loaded with the fixture and fill the compat page's "What a SalesCompel
  export contains": per object and per metadata type, in the tenant vs in
  the bundle. Every miss becomes a `G46-NN` gap or a small fix in this
  task.
- [ ] **Step 6:** Commit: `feat(export): export a tenant as a bundle in process`.

---

### Task 9: Export check end to end

**Files:**
- Modify: `internal/reconcile/reconciler_test.go`

- [ ] **Step 1: Write the failing tests** `TestExportCheckClean` (export
  the loaded fixture tenant with `Store.Export`, reconcile the bundle
  against the same tenant: mode `export`, exit 0), `TestExportCheckMissing`
  (delete one CSV row from a copy of the bundle and fix its manifest hash:
  `record-not-exported`, exit 4), `TestExportCheckNewRecord` (create an
  account after the export: `changed-after-export`, exit 0),
  `TestLoadCheckWinsOverExport` (tenant named like the exported one, so
  its org ID equals the bundle's source org: mode is `load`),
  `TestRoundTripClean` (load the export into a second tenant, reconcile:
  mode `load`, exit 0, every object's `Digest` equals the export check's
  for the same object).
- [ ] **Step 2:** Run `go test -p 1 ./internal/reconcile/ -run 'ExportCheck|RoundTrip'`. Expected: FAIL only where behavior is missing; fix in `internal/reconcile` until it passes.
- [ ] **Step 3:** Run `go test -p 1 ./internal/reconcile/ ./internal/load/`. Expected: PASS.
- [ ] **Step 4:** Commit: `test(reconcile): export check and round trip`.

---

### Task 10: Acceptance steps and documentation

**Files:**
- Create: `compat/clients/node/src/candidate-reconcile.ts`
- Modify: `compat/clients/node/src/candidate-load.ts` (call the new flows
  after `loadFlows`, export `reconcileSteps`),
  `compat/clients/node/src/candidate-acceptance-oauth-steps.ts`,
  `compat/clients/node/test/candidate-acceptance-contract.test.ts`,
  `compat/clients/node/src/candidate-extract.ts` (drop `--no-files`)
- Create: `docs/migration/reconcile.md`, `docs/migration/export.md`
- Modify: `internal/reconcile/codes_doc_test.go` (remove the skip),
  `docs/migration/README.md`, `docs/migration/load.md`,
  `docs/migration/extract.md`, `docs/compat/plan-47-connected-extraction.md`
  (close G47-05, G47-11), `docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md`
  (implementation record), `docs/paths/plan-46-reconciliation-export.md`,
  `openspec/changes/plan-46-reconciliation-export/tasks.md`

- [ ] **Step 1:** Add steps `import/reconcile-clean`,
  `import/export-roundtrip`, `import/export-refusals` exactly as the
  spec's Acceptance table says, using `provisionLoadTenant`,
  `buildInputs` and `readReport` from `candidate-load-support.ts`. The
  purge in `reconcile-clean` uses the step's operator database URL, as
  `load-crash` does. Failure notes carry exit codes, object names, fixture
  IDs and counts only.
- [ ] **Step 2:** Run `cd compat/clients/node && npm run typecheck && npm test -- candidate-acceptance-contract`. Expected: PASS (step list includes the three new names).
- [ ] **Step 3:** Write `reconcile.md` (running it, the two modes, reading
  the report, one `### <code>` section per code with what to do) and
  `export.md` (gaps first, running it, what it holds, reloading into
  another SalesCompel). Link them from the other migration pages. Remove
  the skip in `TestEveryCodeDocumented`; run `go test ./internal/reconcile/ -run Documented`. Expected: PASS.
- [ ] **Step 4:** Compat page: decisions as built, gaps, evidence
  placeholder for the CI run. Roadmap implementation record (CI run URL
  added after the run). OpenSpec tasks ticked.
- [ ] **Step 5:** Run `sh scripts/check-file-size.sh && sh scripts/check-dco.sh && gofmt -l . && go vet ./...`. Expected: no output, exit 0.
- [ ] **Step 6:** Commit: `test(acceptance): reconcile and export steps; docs`.

---

## After the last task

Final whole-branch review, then push `plan-46-reconciliation-export` for
CI (AGENTS.md). Record the run URL in the compat page and the roadmap
record; merge after green CI.

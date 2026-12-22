# Plan 84 — Delta load Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `salescompel import load` applies a Plan 83 delta bundle to the tenant that holds its base, and `import reconcile` checks it.

**Architecture:** A delta load is an ordinary load run. The records phase routes each delta row through a decision table: unchanged, updated, conflict, restored or inserted. A new `deletions` phase deletes into the recycle bin. References, files and derived run over what the run touched. A per-record `written_at` stamp in `sc_load.id_map` tells SalesCompel edits from the load's own writes. Each run records its manifest hash, so deltas apply in order.

**Tech Stack:** Go, PostgreSQL 17 (pgx), the existing `internal/load`, `internal/records`, `internal/reconcile`, `internal/bundle` packages.

**Spec:** `docs/superpowers/specs/2026-12-21-plan-84-delta-load-design.md`

## Global Constraints

- Clean room: Salesforce behavior from observation or public documentation only (CLEAN_ROOM.md).
- No source file over 500 lines (`sh scripts/check-file-size.sh`).
- The migration is named `NNNN_load_written_at.sql` with the next free number now (`0045`), renumbered at merge time (CONTRIBUTING.md, "Migration numbers").
- No test compares elapsed time (AGENTS.md, "Timing in tests").
- Every commit `git commit -s`, ending with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Database tests need `TEST_DATABASE_URL`, `TEST_RECORDS_URL`, `TEST_IDENTITY_URL` (container `sc-p84-pg` on port 55484, per the local test database note).
- Outcome codes, verbatim (plus `delta-user-not-updated`, a plan call for G84-03): `updated`, `unchanged`, `restored`, `deleted`, `delta-conflict-kept`, `delta-conflict-overwritten`, `delete-not-loaded`, `delete-already-deleted`, `delta-maybe-deleted`, `delta-deletions-incomplete`. An insert keeps the existing `loaded` kind.
- Flags, verbatim: `--on-conflict keep|overwrite` (default `keep`), `--base-run <run id>`; reconcile `--base <bundle>` (repeatable, oldest first).
- Old-ID message, verbatim: `The requested resource does not exist. This record was migrated as <new id>`.
- Exit codes stay D45-11's: 0, 4, 2, 3, 5, 1.

## Review Focus

1. **A row whose only differences are Plan 83's overlap repeats:** it must be `unchanged`, write nothing and never be a conflict. Pinned in Task 5 (`TestDeltaRepeatedRowUnchanged`).
2. **A delta that empties a field in Salesforce:** the empty cell must null the field, including a deferred self-lookup set in the references phase. Pinned in Tasks 5 and 6 (`TestDeltaEmptyCellNulls`, `TestDeltaReferenceCleared`).
3. **A child reparented in the delta whose old parent is deleted in the same delta:** the child must survive the cascade. Pinned in Task 7 (`TestDeltaReparentedChildSurvivesDelete`).
4. **A load stopped between the records and deletions phases, then resumed:** no row is applied twice and nothing is skipped. Pinned in Task 7 (`TestDeltaResumeAcrossDeletions`).
5. **A base loaded before this plan (no `manifestSha256`, `written_at` backfilled):** the first delta needs `--base-run`, and records untouched since that load raise no conflict. Pinned in Tasks 2 and 3 (`TestWrittenAtBackfill`, `TestDeltaChainLegacyBase`).

---

### Task 1: Observation record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-84-delta-load.md`
- Create: `openspec/changes/plan-84-delta-load/proposal.md`, `tasks.md`, `specs/delta-load/spec.md`

- [ ] **Step 1: Run the spec's four observations** ("Task 1: observation") on the reference org with raw REST, using the CLI only as an HTTP client: an Account delete with children, a merge, an undelete, and an Opportunity stage change. If the trial has expired, mark each row `documented` or `assumed` with a gap.
- [ ] **Step 2: Write the record** in Plan 83's shape: Summary, Observation (rows `observed`/`documented`/`assumed`), Decisions D84-01…11 (the spec's "Designer's calls" in order), Gaps G84-01…04 from the spec, plus one per unobserved row, and Evidence (filled in by later tasks).
- [ ] **Step 3: Write the OpenSpec change** in Plan 83's layout. `proposal.md` has Why, What Changes, Capabilities (`delta-load`) and Impact (one migration). `tasks.md` links this plan. `specs/delta-load/spec.md` has requirements with scenarios for: apply a delta in order, conflicts kept or overwritten, deletions into the bin, gaps reported, reconcile with `--base`, old-ID lookup.
- [ ] **Step 4: Commit** `docs(plan-84): observation record and OpenSpec change`.

### Task 2: The `written_at` stamp

**Files:**
- Create: `internal/migration/migrations/0045_load_written_at.sql`
- Modify: `internal/load/idmap.go`, `internal/load/references.go`, `internal/load/files.go`, `internal/load/derived.go`
- Test: `internal/load/written_test.go`, `internal/migration/data_load_test.go`

**Interfaces:**
- Produces: `func (m *IDMap) Touch(ctx context.Context, tx pgx.Tx, targetIDs ...string) error` sets `written_at=now()` on the map rows of those targets in this tenant and source org. `func (m *IDMap) WrittenAt(ctx context.Context, tx pgx.Tx, sourceID string) (time.Time, bool, error)` returns false when the row is missing or `written_at` is null. `Put` sets `written_at=now()`.

- [ ] **Step 1: Write the failing tests.**
  - `TestWrittenAtFollowsLoadWrites`: a full load of an Account with a deferred `ParentId` and an Opportunity under a Campaign. Afterwards each mapped row's `written_at` equals its record's `system_modstamp`. That covers the references and derived phases.
  - `TestWrittenAtBackfill` (migration test): insert an `id_map` row for a completed run (`finished_at` T) and one for a running run. After `migration.Up`, the first has `written_at = T` and the second null.
- [ ] **Step 2: Run them** (`go test ./internal/load/ -run WrittenAt`, `go test ./internal/migration/ -run WrittenAtBackfill`). Expected: FAIL, no column.
- [ ] **Step 3: Write the migration:** `ALTER TABLE sc_load.id_map ADD COLUMN written_at timestamptz;`, then `UPDATE … SET written_at = r.finished_at FROM sc_load.runs r WHERE r.id = id_map.run_id AND r.state = 'complete'`.
- [ ] **Step 4: Implement `Touch`, `WrittenAt` and the `Put` change.** Call `Touch` after each successful write in the references row, the files rows, and `runDerived` (over the ids passed to `RecomputeDerived`). `now()` is the transaction time, so it equals the record's new `system_modstamp`.
- [ ] **Step 5: Run the tests.** Expected: PASS.
- [ ] **Step 6: Commit** `feat(plan-84): written_at stamp on the ID map`.

### Task 3: Delta runs and their order

**Files:**
- Create: `internal/load/delta.go`
- Modify: `internal/load/run_phases.go` (drop the delta refusal, call the chain check), `internal/load/run.go` (record options on completion), `internal/load/loader.go` (Options), `cmd/salescompel/import_load.go` (flags)
- Test: `internal/load/delta_chain_test.go`, `internal/load/delta_fixture_test.go`

**Interfaces:**
- Produces:
  - `Options.OnConflict string` (`"keep"` default, `"overwrite"`) and `Options.BaseRun string`.
  - `var ErrDeltaOutOfOrder, ErrDeltaNeedsBaseRun, ErrDeltaAlreadyLoaded error`.
  - `func (l *Loader) checkChain(ctx context.Context) (deltaRun, error)` with `type deltaRun struct{ BaseRun string; Rerun bool }`. `Rerun` is an `--on-conflict overwrite` rerun of a delta that kept conflicts.
  - `func (l *Loader) isDelta() bool`.
  - Run options keys `manifestSha256`, `delta` (bool), `baseRun`, `onConflict`, written when the run opens.
- Test fixture (in `delta_fixture_test.go`): `func deltaInput(t *testing.T, base *bundle.Input, data, deleted map[string]string, mutate func(*bundle.ManifestDelta)) *bundle.Input` writes a bundle with `bundle.NewWriter`. Its manifest has `delta.since`, and `delta.base.manifestSha256 = base.ManifestSHA256` unless `mutate` changes it. `func baseInput(t *testing.T, data map[string]string) *bundle.Input` writes a full bundle with a manifest.

- [ ] **Step 1: Write the failing tests** (`delta_chain_test.go`):
  - `TestDeltaChainInOrder`: full load of `baseInput`, then a delta of it, gives exit 0 and the run's options hold `"delta":true` and `baseRun` = the base run id.
  - `TestDeltaChainOutOfOrder`: delta 2 (base = delta 1) loaded before delta 1 gives `ErrDeltaOutOfOrder`, exit 3, and no run is opened.
  - `TestDeltaChainTimeBased`: a delta with `Base == nil` gives `ErrDeltaNeedsBaseRun`, exit 3. With `Options.BaseRun` set to the last run it loads.
  - `TestDeltaChainLegacyBase`: a completed base run whose options lack `manifestSha256` gives `ErrDeltaNeedsBaseRun`, and `--base-run` makes it load.
  - `TestDeltaChainAlreadyLoaded`: the same delta twice gives `ErrDeltaAlreadyLoaded`, exit 0, nothing written. With `OnConflict: "overwrite"` and a first run that kept conflicts, `Rerun` is true.
  - `TestDeltaChainOtherOrg`: a delta whose source org differs from the base run's gives `ErrDeltaOutOfOrder`.
- [ ] **Step 2: Run** `go test ./internal/load/ -run DeltaChain`. Expected: FAIL.
- [ ] **Step 3: Implement.** The check runs after `unfinishedRun` and before the dry-run gate. "Last completed run" means the newest `state='complete'` run for `(tenant, source_org)` by `finished_at`. Remove the refusal at the top of `Run`.
- [ ] **Step 4: Add the flags** `--on-conflict` (refuse values other than keep and overwrite: usage error, exit 1) and `--base-run` in `cmd/salescompel/import_load.go`, with a CLI test in its existing test file.
- [ ] **Step 5: Run the tests.** Expected: PASS.
- [ ] **Step 6: Commit** `feat(plan-84): delta runs apply in order`.

### Task 4: Load-mode update, delete and undelete in `internal/records`

**Files:**
- Modify: `internal/records/audit.go` (`stampUpdate`, `refuseAuditFields`), `internal/records/service.go` (`Tx.Delete` uses `t.loadContext`), `internal/records/load_mode.go` (doc list of relaxations)
- Test: `internal/records/load_mode_delta_test.go`

**Interfaces:**
- Produces: in load mode, `Tx.Update` accepts `LastModifiedDate` and `LastModifiedById` and writes them. `CreatedDate`/`CreatedById` on update are still refused with `INVALID_FIELD_FOR_INSERT_UPDATE`. `Tx.Delete` under load mode defers derived work to `DeferredTouches()`. `Tx.Undelete` works in load mode unchanged.

- [ ] **Step 1: Write the failing tests:**
  - `TestLoadUpdateTakesLastModified`: a load-mode update with `LastModifiedDate: "2026-12-01T10:00:00.000+0000"` and a user id stores both, and `SystemModstamp` moves to now.
  - `TestLoadUpdateRefusesCreatedDate`.
  - `TestLoadDeleteDefersRollups`: deleting an OpportunityLineItem in load mode leaves `Opportunity.Amount` unchanged until `RecomputeDerived`, and `DeferredTouches()` lists the opportunity.
  - `TestLoadUpdateDeleteRunNoAutomation`: with an active workflow rule, a record-triggered flow and a before-delete flow (Plan 87) on Account, a load-mode update and delete run none of them (no field update, no flow interview, no failure row).
- [ ] **Step 2: Run** `go test ./internal/records/ -run 'LoadUpdate|LoadDelete'`. Expected: FAIL on the first three. The fourth may pass already; keep it as a guard.
- [ ] **Step 3: Implement.** Add to the relaxation list in `load_mode.go`: "an update accepts LastModifiedDate and LastModifiedById (Plan 84)".
- [ ] **Step 4: Run the tests.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(plan-84): load mode updates take last-modified, deletes defer derived work`.

### Task 5: The delta row decision in the records phase

**Files:**
- Create: `internal/load/delta_rows.go`, `internal/load/conflict.go`
- Modify: `internal/load/records.go` (route a mapped row to `deltaRow` when `isDelta()`), `internal/load/outcomes.go` (kinds and codes)
- Test: `internal/load/delta_rows_test.go`

**Interfaces:**
- Consumes: `IDMap.WrittenAt`, `IDMap.Touch` (Task 2); `Options.OnConflict`, `deltaRun.Rerun` (Task 3); load-mode `Tx.Update`, `Tx.Undelete` (Task 4).
- Produces:
  - Kinds `kindUpdated = "updated"`, `kindUnchanged = "unchanged"`, `kindRestored = "restored"`, `kindDeleted = "deleted"`.
  - Codes `codeConflictKept = "delta-conflict-kept"`, `codeConflictOverwritten = "delta-conflict-overwritten"`, `codeDeleteNotLoaded = "delete-not-loaded"`, `codeDeleteAlreadyDeleted = "delete-already-deleted"`, `codeMaybeDeleted = "delta-maybe-deleted"`, `codeDeletionsIncomplete = "delta-deletions-incomplete"`.
  - `func (ol *objectLoad) deltaRow(ctx context.Context, tx pgx.Tx, ops *records.Tx, b *rowBuilder, r sourceRow, key, target string) (Outcome, []warning, error)`.
  - `func changedSince(st records.Stamps, written time.Time, known bool) bool`: true when `known && st.System.After(written)`.
  - `func sameValues(current map[string]any, data map[string]any) bool` compares the built row to the record's current values by field, using the same canonical form reconcile uses (`internal/reconcile/canonical.go`). Move the needed helper to a shared place if import cycles demand it.
  - `func conflictColumns(current, data map[string]any) []string`: the field names that differ, sorted.

Decision order, from the spec's "Applying a row" table:
1. Not mapped: the existing insert path.
2. Target in the recycle bin: `Undelete`, then update, giving `restored`.
3. Target purged: insert under the target ID, giving `loaded`.
4. Build `data` from the row with deferred columns left out. An empty cell becomes `nil` (null), not "absent".
5. `sameValues`: `unchanged`, no write, no `Touch`.
6. `changedSince` and `OnConflict == "keep"`: `delta-conflict-kept` (kind `skipped`), no write. With overwrite, update and give `delta-conflict-overwritten` (kind `updated`).
7. Otherwise `Update`, giving `updated`. `Touch` after every write.

On a `Rerun`, only rows whose last outcome was `delta-conflict-kept` are processed; every other row is `unchanged` without a lookup.

- [ ] **Step 1: Write the failing tests** (`delta_rows_test.go`, each a base load then a delta):
  - `TestDeltaRowUpdated`: Account `Name` changed gives `updated`, the new name, `LastModifiedDate` from the row, and `written_at` = modstamp.
  - `TestDeltaRepeatedRowUnchanged`: the delta repeats an unchanged row, giving `unchanged`, with `system_modstamp` not moved.
  - `TestDeltaEmptyCellNulls`: `Phone` set in the base and empty in the delta ends up null.
  - `TestDeltaConflictKept`: the tenant edits `Name` through a normal (non-load) records update between the loads. The delta changing `Phone` gives `delta-conflict-kept`, the tenant's values unchanged, and exit 4.
  - `TestDeltaConflictOverwritten`: same, with `OnConflict: "overwrite"`, gives `delta-conflict-overwritten` and the delta's values.
  - `TestDeltaConflictRerun`: after the kept run, rerunning the same delta with overwrite applies only the kept row. Every other row is `unchanged`, and exit is 0.
  - `TestDeltaRowRestored`: a record deleted in SalesCompel after the base and present in the delta is undeleted and updated, giving `restored`.
  - `TestDeltaRowInserted`: a source ID not in the map is inserted with its source ID, giving `loaded`.
  - `TestDeltaReparentedChild`: a Contact's `AccountId` moves to another loaded Account.
- [ ] **Step 2: Run** `go test ./internal/load/ -run 'DeltaRow|DeltaRepeated|DeltaEmpty|DeltaConflict|DeltaReparented'`. Expected: FAIL.
- [ ] **Step 3: Implement** `deltaRow`, `changedSince`, `sameValues`, `conflictColumns` and the routing in `records.go`, keeping `records.go` under 500 lines (the decision lives in `delta_rows.go`). Read current values with one `SELECT` of the shaped columns per row inside the savepoint; batching is left to the builder.
- [ ] **Step 4: Run the tests.** Expected: PASS. Also run `go test ./internal/load/` to confirm full loads are unchanged.
- [ ] **Step 5: Commit** `feat(plan-84): apply delta rows with the conflict rule`.

### Task 6: References over the rows a delta touched

**Files:**
- Modify: `internal/load/references.go`, `internal/load/idmap.go`
- Test: `internal/load/delta_refs_test.go`

**Interfaces:**
- Produces: `func (m *IDMap) LookupTouched(ctx context.Context, tx pgx.Tx, sourceID, object string) (target string, ok bool, err error)`. It finds rows this run inserted (`run_id`), or rows whose outcome in this run's `sc_load.row_outcomes` is `updated` or `restored`.

- [ ] **Step 1: Write the failing tests:**
  - `TestDeltaReferenceSet`: a delta row's deferred `ParentId` names an Account inserted by the same delta, and the reference is set.
  - `TestDeltaReferenceCleared`: `ParentId` set in the base and empty in the delta ends up null.
  - `TestDeltaReferenceKeptConflict`: a `delta-conflict-kept` row's deferred fields are not touched.
- [ ] **Step 2: Run them.** Expected: FAIL.
- [ ] **Step 3: Implement.** In a delta run the references row uses `LookupTouched`. An empty deferred cell is written as `nil` for touched rows (full loads keep skipping empty cells). Call `Touch` after a write.
- [ ] **Step 4: Run them.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(plan-84): references for updated delta rows`.

### Task 7: The deletions phase

**Files:**
- Create: `internal/load/delta_delete.go`
- Modify: `internal/load/run.go` (`Phases` gains `"deletions"` after `"references"`), `internal/load/run_phases.go` (the step; a no-op for a full load), `internal/load/report.go` (`countPhases`)
- Test: `internal/load/delta_delete_test.go`

**Interfaces:**
- Consumes: `IDMap.WrittenAt`/`Touch`, `changedSince`, the conflict codes (Task 5); load-mode `Tx.Delete` (Task 4).
- Produces: `const phaseDeletions = "deletions"`; `func (l *Loader) loadDeletions(ctx context.Context) error`. Per object in reverse plan order it streams `in.Deleted[obj]` in chunks with the same step checkpoint table (`phase = "deletions"`). Then it handles `delta.fullObjects` (`delta-maybe-deleted`, no delete) and `delta.deletionGaps` (one `delta-deletions-incomplete` warning per object, carried in the step counts).

Per-row decision, from the spec's "Deletions" table: not mapped gives `delete-not-loaded`. Target absent or in the bin gives `delete-already-deleted`. `changedSince` gives the conflict rule (keep, or delete and give `delta-conflict-overwritten`). Otherwise `Delete`, giving `deleted`, and `Touch`.

- [ ] **Step 1: Write the failing tests:**
  - `TestDeltaDeleteToBin`: a deleted Account is in the recycle bin (`BinRoots` lists it), giving `deleted`.
  - `TestDeltaDeleteCascadeListed`: the delta lists the Account and its Contact. The Contact gives `delete-already-deleted`.
  - `TestDeltaReparentedChildSurvivesDelete`: the Contact moves to Account B in the delta's data and Account A is deleted. The Contact still exists under B.
  - `TestDeltaDeleteNotLoaded` and `TestDeltaDeleteConflictKept`.
  - `TestDeltaDeleteRecomputesTotals`: deleting an OpportunityLineItem updates `Opportunity.Amount` after the derived phase.
  - `TestDeltaMaybeDeleted`: a `fullObjects` object with a loaded record missing from the copy gives `delta-maybe-deleted`, and the record is not deleted.
  - `TestDeltaDeletionGapsReported`: a `deletionGaps` entry appears in the report with its reason and `availableFrom`, and exit is 4.
  - `TestDeltaResumeAcrossDeletions`: cancel the context after the first deletions chunk commits, rerun, and the final state and counts equal an uninterrupted run.
- [ ] **Step 2: Run them.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** them and `go test ./internal/load/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(plan-84): delete into the recycle bin from a delta`.

### Task 8: Files and links in a delta

**Files:**
- Modify: `internal/load/files.go`, `internal/load/files_rows.go`
- Test: `internal/load/delta_files_test.go`

**Interfaces:**
- Consumes: the decision table in `deltaRow` (Task 5), applied to file rows through the same `sameValues`/`changedSince` helpers.

- [ ] **Step 1: Write the failing tests:**
  - `TestDeltaAttachmentBodyChanged`: a changed body hash stores the new blob, and `BodyLength` updates.
  - `TestDeltaNewContentVersion`: a new version row of a loaded document becomes `VersionNumber` 2, the document's `LatestPublishedVersionId` moves, and the old version stays.
  - `TestDeltaNewLinkOldDocument`: a new ContentDocumentLink to a document from the base is inserted.
  - `TestDeltaLinkDeleted`: `deleted/ContentDocumentLink.csv` removes the link (the deletions phase runs before files, so Task 7's phase handles it; this test pins the order).
- [ ] **Step 2: Run them.** Expected: FAIL.
- [ ] **Step 3: Implement.** In a delta, a mapped file row goes through the decision table. An unmapped ContentVersion row inserts as a new version.
- [ ] **Step 4: Run them.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(plan-84): files and links in a delta`.

### Task 9: The delta report and conflicts files

**Files:**
- Modify: `internal/load/report.go`, `internal/load/report_md.go`, `internal/load/report_write.go`, `cmd/salescompel/import_load.go` (the summary line), `internal/load/users.go` (a mapped user's row in a delta)
- Test: `internal/load/delta_report_test.go`; `internal/load/codes_doc_test.go` already fails until `docs/migration/load.md` lists each new code

**Interfaces:**
- Produces: `Report.Delta *DeltaSummary` with `Since, CoveredUntil, BaseRun string; Updated, Inserted, Restored, Unchanged, Deleted, DeleteNotLoaded, DeleteAlreadyDeleted, ConflictsKept, ConflictsOverwritten, MaybeDeleted int; DeletionGaps []bundle.DeletionGap`. `conflicts/<Object>.csv` columns: `SourceId,TargetId,EditedAt,Fields` (field names joined by `;`, no values). `Report.ExitCode()` returns 4 when `ConflictsKept`, `MaybeDeleted` or `len(DeletionGaps)` is non-zero, in addition to today's causes.

- [ ] **Step 1: Write the failing tests:** `TestDeltaUserChangeReported`: a delta whose `User.csv` changes a mapped user's `Email` leaves the user unchanged and adds a `delta-user-not-updated` warning to the users step (spec Non-goals, G84-03). `TestDeltaReportCounts`, where the counts add up to the delta's rows plus deletions. `TestDeltaConflictsFile` checks the CSV header and that one kept row names `Phone`. `TestDeltaReportNoValues` checks that no record value appears in the report or the conflicts file.
- [ ] **Step 2: Run them.** Expected: FAIL.
- [ ] **Step 3: Implement.** Write the "Loading a delta" section of `docs/migration/load.md`: flags, order rules, the conflict rule, each new code with its next step. Remove the "No deltas" line. Then `TestCodesDocumented` passes.
- [ ] **Step 4: Run** `go test ./internal/load/ ./cmd/salescompel/ -run 'DeltaReport|DeltaConflictsFile|Codes|ImportLoad'`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(plan-84): delta section in the load report`.

### Task 10: Reconcile a delta

**Files:**
- Create: `internal/reconcile/delta.go`, `internal/reconcile/chain.go`
- Modify: `internal/reconcile/reconciler.go` (drop the refusal, `Options.Bases []string`), `internal/reconcile/codes.go`, `cmd/salescompel/import_reconcile.go` (`--base`, repeatable), `docs/migration/reconcile.md`
- Test: `internal/reconcile/delta_test.go`

**Interfaces:**
- Produces:
  - `Options.Bases []string`.
  - `func openChain(bases []string, delta string, lim bundle.Limits) (*chainInput, error)`. It checks each `delta.base.manifestSha256` against the previous bundle. `chainInput` exposes the merged rows per object (latest bundle wins by `Id`), minus every bundle's deletions, through the same `ObjectFile`-like row iteration `compare` uses.
  - Explained-difference codes `delta-conflict-kept`, `delete-not-loaded` and `delta-deletions-incomplete`, each with a section in `reconcile.md`.
- Behavior: without `Bases`, compare delta rows and check each deletion is absent or in the bin, with no reverse check. With `Bases`, a full load-mode comparison of the chain view, reverse check included.

- [ ] **Step 1: Write the failing tests:**
  - `TestReconcileDeltaAlone`: after a base and delta load, exit 0, and a deliberately undeleted record gives one unexplained difference (exit 4).
  - `TestReconcileDeltaKeptConflictExplained`.
  - `TestReconcileChain`: `--base base delta1` after loading both gives exit 0. A record inserted by hand in the tenant appears in the reverse check (exit 4).
  - `TestReconcileChainOutOfOrder`: exit 3.
- [ ] **Step 2: Run them.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./internal/reconcile/ ./cmd/salescompel/ -run 'Reconcile'`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(plan-84): reconcile a delta and a chain`.

### Task 11: Old-ID lookup (G45-05)

**Files:**
- Modify: `internal/platform/http_sobject_read.go`, the Store (a new `internal/platform/migrated.go`)
- Test: `internal/platform/migrated_test.go`

**Interfaces:**
- Produces: `func (s *Store) MigratedAs(ctx context.Context, tenant, sourceID string) (target string, ok bool, err error)`. It reads `sc_load.id_map` for any source org, with the 15- or 18-character ID normalized, and returns ok only when `target != source`.

- [ ] **Step 1: Write the failing test** `TestGetRemappedIDNamesNewID`: a load that remaps `001…A` to `001…B`. Then `GET /services/data/v65.0/sobjects/Account/<A>` answers 404 `NOT_FOUND` with the exact message `The requested resource does not exist. This record was migrated as <B>`. A plain unknown ID keeps today's message.
- [ ] **Step 2: Run it.** Expected: FAIL.
- [ ] **Step 3: Implement.** Only on the GET's `NOT_FOUND`; PATCH and DELETE are unchanged.
- [ ] **Step 4: Run it.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(plan-84): a remapped ID names its new ID`.

### Task 12: End to end, records and checks

**Files:**
- Create: `internal/platform/delta_load_test.go`
- Modify: `docs/compat/plan-84-delta-load.md` (Evidence, decisions as built), `docs/compatibility.md`, `docs/compat/plan-45-data-load.md` (a dated note under D45-03 and G45-05), `docs/paths/README.md` (Plan 84 status paragraph), `openspec/changes/plan-84-delta-load/tasks.md` (ticks)

- [ ] **Step 1: Write the test** `TestDeltaLoadEndToEnd` against a running SalesCompel source, as Plan 83's end-to-end test does. Extract a base, load it into a second tenant, then change, create, delete (with a child), reparent, add a file version and a link in the source. Extract `--since` the base, load the delta, and run `import reconcile --base`. Expected: exit 0 at each step.
- [ ] **Step 2: Run it.** Expected: PASS.
- [ ] **Step 3: Update the records and docs** listed above.
- [ ] **Step 4: Run the local checks:** `go vet ./...`, `gofmt -l .` (empty), `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh origin/main HEAD`, `go test -p 1 ./internal/load/... ./internal/records/... ./internal/reconcile/... ./cmd/...`, the `internal/platform` subset `-run 'Delta|Load|Reconcile|Migrated'`, and `npm --prefix compat/clients/node run check`. Expected: all pass.
- [ ] **Step 5: Request an independent review** of the branch (superpowers:requesting-code-review), fix what it finds, and record any leftovers as gaps.
- [ ] **Step 6: Commit** `docs(plan-84): records, evidence and status`.

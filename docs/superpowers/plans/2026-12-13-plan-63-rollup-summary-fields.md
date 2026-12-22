# Plan 63 — Roll-up summary fields: implementation plan

> The coder implements one task at a time from the planner's brief, one signed-off commit per task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A roll-up summary field (`COUNT`, `SUM`, `MIN`, `MAX`, with filters) over a custom master-detail relationship is a real, read-only column on the master. Its value is right when the detail write commits, on every write path. A background job calculates it for existing records. Deploy, retrieve, the CLI, the dry run and the app handle it.

**Architecture:** The roll-up is a field of its result's kind (Number, Currency, Percent, Date, DateTime) with `Calculated` set and its definition in `metadata.Options.Summary`. `internal/metadata` derives and checks it. A new package `internal/rollup` sorts definitions into supported, unsupported (stored as today) and invalid, checks filters with `listviews.ValidFilter`, and runs the recalculation job. `internal/records` owns the only code that writes the value: it locks the masters before a detail row is touched, then aggregates the detail rows that exist into the master in the same transaction. A new table `sc_setup.rollup_jobs` holds job state. `internal/soql` and `internal/reports` do not change.

**Tech Stack:** Go 1.25 (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client (`compat/clients/node`). No new dependency.

**Spec:** [docs/superpowers/specs/2026-12-13-plan-63-rollup-summary-fields-design.md](../specs/2026-12-13-plan-63-rollup-summary-fields-design.md) ·
**Record:** [docs/compat/plan-63-rollup-summary-fields.md](../../compat/plan-63-rollup-summary-fields.md) ·
**Issue:** [#111](https://github.com/occupysaas/salescompel/issues/111)

**Open questions, taken as the spec recommends** (the maintainer confirms them in the pull request): Q63-01 the standard parent-child pairs stay out of this plan; Q63-02 the existing opportunity roll-up (`rollUpOpportunity`) moves later; Q63-03 no field editor in the app, only the read-only field and a "Calculating" note.

**No Salesforce org.** The record is built from documentation only (H1, H2, M1). There is no observation task and no probe.

## Departures from the spec (decided while planning)

1. **`IsDeleted` is a system audit field too.** The spec lists five audit fields that cannot be summarized or filtered on. `metadata.IsAuditField` (`internal/metadata/audit_fields.go`) also names `IsDeleted`, which every record object carries. The checks use `IsAuditField`, so all six are refused.
2. **G63-08 wording.** Validation rules are enforced since Plan 62. The roll-up value is a direct write, so a detail write runs no rule of the master. A test pins that. Where roll-ups sit in the order of execution is Plan 65's.
3. **File sizes are higher than the spec says.** `internal/records/write.go` is 432 lines (spec: 420), `internal/metadata/admin_tx.go` is 470 (spec: 468) and `internal/platform/http.go` is 470. These three files get call lines only (at most 10 each). New code goes into new files, named in each task.
4. **`storedOnly` lives in `internal/fieldtype/kind.go`,** not in `internal/metadata`. It does not change: `RollupSummary` stays a stored-only kind for unsupported definitions. A live roll-up has its result's kind.
5. **Runtime privilege matrix.** The endpoint reads job status as the records role. So `internal/platform/runtime_privileges.go` (safety-critical, not named in the spec) lists `sc_setup.rollup_jobs` as metadata-read: forced row-level security and `SELECT` only. The job itself runs as the owner (metadata worker and CLI), like data loads.
6. **The dry run takes its decision from the deploy check.** The dry run already classifies each `CustomField` by the outcome `metadeploy.Check` reports: applied is supported, stored goes to the rule table, failed is `metadata-invalid`. So `field()` in `internal/metadeploy` decides supported, unsupported or invalid once. Before it visits components it collects the bundle's formula and `Summary` fields (the facts `Meta.Computed` holds), so the answer does not depend on component order and deploy and dry run cannot disagree. `Meta.Computed` keeps driving `computed-value-dropped`.
7. **Component order.** `Components` ranks a `Summary` custom field after the other custom fields. One bundle can then carry the master, the detail, the detail's fields and the roll-ups.
8. **Retrieve is in `generateObject`** (`internal/metadeploy/generate.go`), not `retrieve.go`. A roll-up is written with `type` `Summary` also when it has no remainder (otherwise the field's kind, `Currency`, would be written). The four summary members are owned by the live side through `mdapi.Merge`'s `liveOwned` callback.
9. **A detail delete uses the junction path.** The root's own masters and the surviving masters of every cascaded row are locked by the delete's lock step (departure 21). `prepareCascade` gets the lock plan as a parameter and hands the masters to `cascadeEffects`. `fx.run` calculates them after `removeRecord` and before the campaigns.
10. **The undelete step locks the live masters itself** before it calculates, because the calculation requires locked masters. It runs after the opportunity and quote work and before the campaign counts.
11. **Job rows keep the definition they were queued for.** A batch that finds another definition on the field ends the job as `Done`; the change that made it queued its own job. A batch that fails marks the job `Failed` with the error text. The endpoint shows such a field as `failed`.
12. **The list-view equality test lives in `internal/rollup`.** `internal/records` cannot import `internal/listviews`, because `listviews` imports `records`.
13. **Delete guards sit inside `DeleteFieldTx` and `DeleteObjectTx`,** so every caller is covered, and destructive deploy also calls them while it validates, so the deploy reports the message per component. Deleting a master object while its roll-up exists cannot happen: the detail's master-detail column keeps the master table referenced and is itself guarded. The job rows' cascade is pinned at table level in the migration test.
14. **`FilterItem.field` form.** M1 does not show it for roll-ups. Deploy accepts `Detail__c.Field__c` or a bare `Field__c`; retrieve writes the qualified form, like `summarizedField`. Assumed; recorded as gap G63-18.
15. **CLI compatibility.** A `RollupSummary` JSON definition without summary members stays a stored artifact, as today (existing tests rely on it). With members it is classified like a deploy.
16. **`RunOnceTenant` runs no roll-up batch.** It serves one tenant's export and must not do other work.
17. **Overflow shape.** `dbError` already maps SQLSTATE 22003 to `NUMBER_OUTSIDE_VALID_RANGE` (400) without `fields`. The plan keeps that shape and pins it.
18. **No `includes`/`excludes` in the builder.** A multi-select picklist cannot be a filter field, and `ValidFilter` allows those operations only for multi-select fields, so they are always invalid.
19. **`Snapshot.RollupsOver` is indexed in `LoadSnapshot`.** A snapshot built by hand (tests) falls back to a scan. Only `internal/records` uses it. `GuardRollupFieldDelete`, `GuardRollupObjectDelete`, `Classify` and the 25-per-object limit scan every object's fields and never use the index, because a deploy changes its working snapshot as it goes.
20. **A master's own currency change** is calculated after the master's `UPDATE`, whose row lock is the earlier statement the calculation requires. A changed `COUNT`/`SUM` versus `MIN`/`MAX` operation also sets or drops the live column's `DEFAULT 0`.
21. **The delete's lock step sits after `checkDelete` and before `hookDelete`,** not "before `cascadeSet`" as the spec says. `hookDelete` already takes row locks (for example `accountBeforeDelete`), so the masters must be locked earlier. The lock order rule is in one place, "Lock order" under Global Constraints.
22. **An upsert locks the masters before `matchKey`.** `matchKey` locks the matched row `FOR UPDATE OF r` before `update()` runs, which would put the detail row before its masters. A new `lockUpsertRollup` follows `lockUpsertParent` (`upsert_activity.go`): read the matched row's masters without a lock, lock them, then `matchKey`, then recheck. The spec does not name upsert.
23. **No roll-up over rows a hook deletes along with the record.** `binAlong` (`bin.go`) removes rows outside the root's cascade set: other price book entries and their cascade sets. Its only caller is `pricebook_entry.go`. A roll-up over a detail that such a cascade reaches is unsupported: stored, with that reason, like the standard pairs of Q63-01. Reached means the detail has a master-detail field or a `Cascade` lookup to `PricebookEntry`, or to an object that is itself reached. `binAlong` does not change. A later reference field that would make a live roll-up's detail reached is refused (Task 13). The other hook path that deletes outside the bin's foreign keys, `removeLooseChildren` (`files.go`), deletes only standard objects (Attachment, ContentDocumentLink, Task, Event, Note), which cannot be a roll-up's detail (Q63-01). So no other hook shape is left.
24. **A changed roll-up is checked as if the old field were gone.** `BuildField` refuses a name that exists. A redeploy or change of a live roll-up is built against the master without the same-name field, and the 25-per-object limit leaves that field out.
25. **Data loads run deploy jobs only.** `Store.deployMetadata` (`internal/platform/load.go`) calls a new `Engine.RunOnceDeploy`, so a load does not run other tenants' roll-up batches. `load.go` is not an OAuth, session, HTTP, sharing or privilege file, so this is not a safety-critical change.
26. **The job retries passing errors.** A batch that fails with SQLSTATE `40P01`, `40001` or `55P03` rolls back and is tried again, as Bulk ingest does. Only other errors mark the job `Failed`. `Done` job rows are deleted after 30 days, beside the `metadata_jobs` cleanup.
27. **The Node OpenAPI contract registers the endpoint.** The spec names only `api/candidate-openapi.yaml`. The Node contract refuses an unregistered candidate path, so Task 12 adds `compat/clients/node/src/candidate-openapi-rollups.ts` and an inventory file, as Plan 62 did.
28. **Migration number and the job's field key (implementation).** Upstream took 0029 and 0030 while this plan was in progress, so the migration is `0031_rollup_jobs.sql`, manifest entry `{31, "roll-up jobs"}`; where Task 4 says 0029 it means this. The job names its field by `(tenant_id, field_id)`, so the database keeps a job in its field's tenant: foreign key checks and cascades pass row-level security, and a key on `id` alone would let a job point at another tenant's field. The migration adds `UNIQUE (tenant_id, id)` to `sc_catalog.fields` for that key.
29. **A load's derived phase runs an object's own arm before its roll-ups** (implementation of Task 8). The Quote arm (`lockQuote`) locks the quote's opportunity before the quote; roll-ups first would lock the quote first, against every quote-line writer. The Campaign and Opportunity arms lock the same rows at the same strength, so the roll-up step after them waits for nothing. `TestRollupLoadQuoteLockOrder` pins it.
30. **GuardRollupReference takes the object name** (implementation of Task 13): `Field` carries no object, so the signature is `GuardRollupReference(s Snapshot, object string, f Field) error`.

## Global Constraints

- **Clean room** ([CLEAN_ROOM.md](../../../CLEAN_ROOM.md)). Behaviour comes from H1, H2 and M1 only, as the record lists. No Salesforce code, templates, styles, icons or product prose. Every message and doc sentence is in our own words. Each claim in the record is `documented`, `extract` or `assumed`.
- **One write path.** Every roll-up value is written inside `internal/records`, in the transaction of the detail write, or by `(*records.Tx).RollupBatch` for the job. Multi-record work is one transaction.
- **No change** to `internal/soql`, `internal/reports`, `internal/policy`, `.github/`, `scripts/`, `.filesize-allowlist`, `go.mod`, `go.sum`, any `package.json` or lockfile. No new Go module, npm or Python package, no GitHub Action.
- **Every new table** has row-level security and a tenant-isolation test. There is one: `sc_setup.rollup_jobs`.
- **Lock order** (the one place this plan states it). The sort key is the object's level (the length of the longest chain of masters above it, so a master comes before its details; added by Plan 73), then the string `Object.TableSQL()`, then the record id, the last two in byte order (`sort.Strings`). Ids are mixed case, and a plain `ORDER BY id` follows the database collation (see the comment in `upsert.go` near `sort.Strings`). So every roll-up lock orders by `id COLLATE "C"`, which is byte order. The job's paging query (`RollupBatch`) is not a lock: it reads the next ids in the primary key's own order (`id > after ORDER BY id`), which the `(tenant_id, id)` index answers, and `lockRollupMasters` then sorts that page into byte order. One helper, `lockRollupMasters` (Task 5), takes every roll-up lock, the delete's root included: write, upsert, delete, undelete, load and the job use it.
  - A row's masters are always locked before the row.
  - A detail write locks its masters, sorted, then touches the detail row.
  - An upsert locks the matched row's masters before `matchKey` locks the row (departure 22).
  - A delete, in its lock step after `checkDelete` and before `hookDelete` (departure 21): the root, its own masters and the surviving masters of the cascaded rows as one sorted list (one `lockRollupMasters` call with the root passed in: the root `FOR UPDATE` at its sorted place, after its own masters, the masters `FOR NO KEY UPDATE`; before Plan 73 the own masters were a list of their own); then `cascadeSet` locks the cascaded rows. One sorted list matches a junction writer, which locks the same two masters in the same order.
  - Known exceptions go to G63-10. There, two transactions can deadlock. PostgreSQL then ends one with `40P01`, which REST, Collections and Composite answer as 500 `SERVER_UNAVAILABLE` (`db_errors.go`) and Bulk retries. Values stay right, because the losing transaction rolls back. The exceptions:
    - the general case: one transaction that writes detail rows under several masters (a Collections, Composite or Bulk chunk, or a reparent) locks master M2 while it already holds detail row R1, so two such transactions can deadlock;
    - a nested cascade whose second master sorts against this order;
    - a root's master that is also a cascaded row's second master (closed by Plan 73: its level puts it before the root);
    - a junction's master that carries no roll-up over the junction: deleting it locks it `FOR UPDATE` at its sorted place among the surviving masters, while a junction writer locks only the roll-up master and then takes `KEY SHARE` on the other at its `INSERT` (risk review of Task 7);
    - standard parents a delete hook locks after the lock step (`accountBeforeDelete` locks opportunities).
    - an undelete: its roll-up step (departure 10) runs after `applyLinks` updates live rows, after the restore's opportunity locks and after the opportunity and quote work, so it can lock a master after one of that master's rows (risk review of Task 8).
    - a load's derived phase on Campaign masters: the Campaign arm (`recountCampaigns`) locks the campaigns in collation order (`ORDER BY id`), not byte order, before the roll-up step; a job batch on the same campaigns locks in byte order (risk review of Task 8).
  - A 409 `UNABLE_TO_LOCK_ROW` can come without a real conflict: the upsert recheck and the delete's changed-row checks also fire for a row that only arrived during the window between the unlocked read and the locks. The caller may retry. G63-10 says so too.
- **The new endpoint** goes into `api/candidate-openapi.yaml` with `x-source: candidate`, and it is registered in the Node contract (`compat/clients/node/src/candidate-openapi-rollups.ts`, wired into `candidate-openapi-operations.ts` and `operationPolicy` in `candidate-openapi-shell.ts`), as Plan 62's endpoints are.
- **UI text** goes into all five catalogs under `locales/messages/` (`en_US`, `de`, `fr`, `pt_BR`, `iw`). Web work follows [docs/ui-ux.md](../../ui-ux.md); text uses `{{ }}`, never `v-html`.
- **File size:** no `.go`, `.ts`, `.vue`, `.py` or `.sql` file over 500 lines (`sh scripts/check-file-size.sh`).
- **Tests:** new behaviour has a test that fails without it. No `t.Skip` except for an unset database URL. No top-level test name that exists in another package; check with `grep -rhoE '^func (Test|Fuzz|Example|Benchmark)[A-Za-z0-9_]*\(' --include='*_test.go' . | sort | uniq -d` (prints nothing). `internal/reports` already has `TestRollupMinMax`, `TestRollupAverage` and others: every new name below carries a second word (`TestRollupCalc…`, `TestRollupWrite…`).
- **Timing** (AGENTS.md, "Timing in tests"): no test compares elapsed time. Every concurrency test waits with a generous deadline (30 seconds) that only a hang reaches. A test that needs a writer to be blocked polls `pg_stat_activity` for `wait_event_type = 'Lock'` under that deadline.
- **Database tests** need `TEST_DATABASE_URL` on a throwaway PostgreSQL 17 (platform tests also `TEST_RECORDS_URL` and `TEST_IDENTITY_URL`). Every `go test` command below that reaches the database runs with those variables set: `go test -p 1 ./internal/<pkg> -run <Pattern> -count=1`. Several packages in one run use `-p 1`, as CI does. `internal/formula`, if run, runs under `env -u TZ`. `TestRecordLifecycleUpgrade` needs `TZ=UTC`.
- **Before every commit:** `gofmt -l .` prints nothing; `go vet ./...`; the task's focused tests; `sh scripts/check-file-size.sh`; for `web/`: `npm --prefix web test` and `npm --prefix web run build`; for `compat/clients/node/`: `npm --prefix compat/clients/node run typecheck`, `npm --prefix compat/clients/node run format:check` and the focused tests. **After every commit:** `bash scripts/check-dco.sh upstream/main HEAD`; after the migration task also `bash scripts/check-migrations.sh upstream/main HEAD`.
- **Never locally:** `scripts/check-candidate-acceptance.sh` and the Playwright suites. The client and browser steps are written here and run in CI.
- **Commits:** one per task, `git commit -s`. The migration takes the next free number now, `0029` (upstream `main` ends at `0028_usage_limits.sql`), and is renamed with its `manifest()` entry at merge if `main` has moved.

## Review Focus

1. **Two writers on one master.** Two transactions insert detail rows under the same master. The second waits for the first's master lock and both commit with the right `COUNT` and `SUM`. Task 6: `TestRollupWriteConcurrentSameMaster`.
2. **A junction row under a master's delete.** Deleting master A cascades junction rows whose second master B survives, while another transaction writes a junction row under B. Neither deadlocks, B's value is right, and a junction row that changed between the unlocked read and the locks fails the delete with `UNABLE_TO_LOCK_ROW`. Task 7: `TestRollupDeleteJunctionConcurrent`, `TestRollupDeleteJunctionChanged`.
3. **A stale bin copy on undelete.** A master is deleted, a roll-up is created on its object while it is in the bin, and the master is restored. The restored value is the aggregate, not the bin copy's null. Task 8: `TestRollupUndeleteMasterStaleBinCopy`.
4. **A job batch never takes the exclusive catalog lock.** A batch completes while another session holds the shared catalog lock, and a detail writer beside an open batch waits for it and ends right. Task 9: `TestRollupJobNoExclusiveCatalogLock`, `TestRollupJobWriterBesideBatch`.
5. **Overflow.** A `SUM` that no longer fits its column fails the detail write with HTTP 400 `NUMBER_OUTSIDE_VALID_RANGE`, no raw database error, and nothing is stored. Task 5: `TestRollupCalcOverflow`; Task 12: the overflow case of `TestRollupPathsWrite`.
6. **No hidden names leak.** The roll-ups endpoint answers 404 for an object the caller cannot read and leaves out roll-up fields, detail fields and filter fields the caller cannot read. Task 12: `TestRollupsEndpointHidesUnreadable`.
7. **Upsert keeps the lock order.** An upsert that updates a detail row locks its masters before `matchKey` locks the row, and a master that changed in between fails with `UNABLE_TO_LOCK_ROW`. Task 6: `TestRollupWriteUpsertConcurrent`, `TestRollupWriteUpsertMoved`.
8. **The delete's lock step.** It runs after `checkDelete` and before `hookDelete`, in the order "Lock order" gives. An update and a delete of the same detail row end without deadlock and with the right value. Each known exception is in G63-10. Task 7: `TestRollupDeleteUpdateSameRow`, `TestRollupDeleteLockOrder`.

---

### Task 1: Plan-time record and OpenSpec change

Safety-critical: no.

**Files:**
- Modify: `docs/compat/plan-63-rollup-summary-fields.md`
- Create: `openspec/changes/plan-63-rollup-summary-fields/proposal.md`, `tasks.md`, `specs/rollup-summary-fields/spec.md` (same layout as `openspec/changes/plan-62-validation-rules/`)

**Interfaces:**
- Produces: the requirement names below, which `tasks.md` and Task 18 check off; gap G63-18.

- [ ] **Step 1: Record.** Update the status line (plan written, link to this file). Add a "Plan-time corrections" paragraph: `IsDeleted` joins the audit fields (departure 1); the G63-08 wording (departure 2). Add gap G63-18 (departure 14). Add a "Test map" table: each "to build" row of "What the pages say" and each gap that is built, with the test name of the task that pins it. Decisions D63-01…14 stay in the spec until Task 18 moves them.
- [ ] **Step 2: OpenSpec change.** `proposal.md`: why, what changes (packages, the migration, the endpoint, `schema rollup recalculate`), impact, and Q63-01…03 as taken. `tasks.md`: one unchecked line per task of this plan. `spec.md`, one requirement per spec goal, each with scenarios:
  - *Four operations with filters over a custom master-detail relationship* — count, sum, min, max; an empty set gives 0, 0, null, null; filters combine with AND.
  - *The value is right when the detail write commits* — create, update, delete, undelete, reparent; REST, Collections, Composite, Bulk, a data load; a junction row under a master's delete.
  - *Existing records are calculated by a background job* — created or changed definition; resume after a stop; no exclusive catalog lock.
  - *An ordinary read-only field* — describe flags; SOQL and list views read it; every write path refuses it.
  - *Deploy, retrieve, CLI and dry run* — supported, unsupported (stored, with a reason) and invalid definitions; retrieve round trip; no `rollup-not-live` for a calculated roll-up.
- [ ] **Step 3:** Run `openspec validate plan-63-rollup-summary-fields --strict` if the CLI is installed; otherwise say so in the commit message.
- [ ] **Step 4:** Commit: `docs(plan-63): plan-time record and OpenSpec change`.

### Task 2: Metadata — definition, derivation, checks and `RollupsOver`

Safety-critical: yes (`internal/metadata`).

**Files:**
- Create: `internal/metadata/rollup.go`, tests `internal/metadata/rollup_test.go` (no database) and `internal/metadata/rollup_create_test.go` (database)
- Modify: `internal/metadata/model.go` (`Options.Summary`, the snapshot's index field), `internal/metadata/fieldspec.go` (`FieldInput.Summary`; one branch at the top of `BuildField`), `internal/metadata/catalog.go` (build the index at the end of `LoadSnapshot`)

**Interfaces:**
- Produces:
  ```go
  type Summary struct {
      Detail     string          `json:"detail"`
      ForeignKey string          `json:"foreignKey"`
      Operation  string          `json:"operation"` // count|sum|min|max, stored lower case
      Field      string          `json:"field,omitempty"`
      Filters    []SummaryFilter `json:"filters,omitempty"`
  }
  type SummaryFilter struct{ Field, Operation, Value string } // json: field, operation, value
  // Options gains: Summary *Summary `json:"summary,omitempty"`
  // FieldInput gains: Summary *Summary; Type is "RollupSummary".
  const MaxRollupsPerObject = 25
  func buildRollup(in FieldInput, target Object, snapshot Snapshot) (Field, ColumnDDL, error)
  // BuildRollupChange builds in against target without its field named
  // in.Name; the limit leaves that field out (departure 24).
  func BuildRollupChange(in FieldInput, target Object, snapshot Snapshot) (Field, ColumnDDL, error)
  type Rollup struct{ Master string; Field Field }
  func (s Snapshot) RollupsOver(detail string) []Rollup // roll-ups that summarize detail
  func RollupsOn(o Object) []Field                      // o's fields with Options.Summary set
  // BinAlongReaches reports whether a cascade from an object a delete hook
  // removes along with another record (today only PricebookEntry, binAlong)
  // reaches object: a MasterDetail field or Cascade lookup to such an
  // object, or to an object it reaches (departure 23). It scans fields.
  func BinAlongReaches(s Snapshot, object string) bool
  ```
- `BuildField` calls `buildRollup` when `in.Type == "RollupSummary"`, before the active-kind check. The persisted definition stays version 2.
- A roll-up accepts only `Object`, `Name`, `Label`, `Type` and `Summary`. Every other `FieldInput` member that is set is refused by name: `Required`, `ReferenceTo`, `DeleteBehavior`, `Reparentable`, `DisplayFormat`, `StartingNumber`, `VisibleLines`, `RelationshipName`, `ChildRelationshipName`, `Length`, `Precision`, `Scale`, `Default`, `Values`, `Restricted`, `Unique`, `ExternalID`. `Required` would otherwise add `NOT NULL` (`fieldspec.go`).
- The checks scan the snapshot's fields and never use the `RollupsOver` index (departure 19).

- [ ] **Step 1: Failing tests** (`rollup_test.go`):
  - `TestRollupDefinitionKinds`: count → Number(18,0); sum of Currency(16,2) → Currency(18,2); sum of Percent(5,2) → Percent(18,2); min of Date → Date; max of DateTime → DateTime; max of Number(10,3) → Number(10,3). Each is `Calculated`, `Nillable`, not `Createable`, not `Updateable`, no `DefaultValue`, not unique, not an external id. The operation is accepted in any case and stored lower case (D63-13).
  - `TestRollupDefinitionColumnDefault`: count and sum DDL end in `DEFAULT 0` (D63-03); min and max have no default.
  - `TestRollupDefinitionChecks`, one row per check, each with its own message: master is a setup object; detail unknown or not a custom object; foreign key missing, not MasterDetail, or pointing to another object; operation unknown; count with a field; sum, min or max without one; sum of Date; min of Text; an auto number field; a calculated field; each of the six `IsAuditField` names as summarized field and as filter field (D63-10); a filter field that is LongTextArea, MultiselectPicklist, Lookup, MasterDetail or unknown; one row for each of the 17 refused members above, `Required` included.
  - `TestRollupDefinitionLimit`: the 25th roll-up on an object is accepted, the 26th refused (G63-15). Stored artifacts do not count.
  - `TestRollupDefinitionReplace`: `BuildRollupChange` of an existing roll-up's name succeeds where `BuildField` refuses the name; on an object with 25 roll-ups, changing one of them is accepted and adding a 26th is refused.
  - `TestRollupDefinitionRoundTrip`: `EncodeDefinition` then `DecodeDefinition` keeps `Summary`; an unknown key inside `summary` is refused.
  - `TestRollupBinAlongReaches`: a master-detail field and a `Cascade` lookup to `PricebookEntry` reach; one level further down reaches; a `SetNull` lookup does not; an object unrelated to `PricebookEntry` does not.
  - `TestRollupsOver`: a junction detail with two masters gives both; a snapshot built by hand and one from `LoadSnapshot` agree; an object without roll-ups gives none.
- [ ] **Step 2: Failing database test** (`rollup_create_test.go`): `TestRollupCreateFieldColumn`. `CreateField` of a count roll-up on a custom master that already has records: the live column is `numeric(18,0)` with `DEFAULT 0`, the bin twin is bare `numeric(18,0)`, existing masters read 0, and describe shows the flags above.
- [ ] **Step 3:** Run `go test -p 1 ./internal/metadata -run 'RollupDefinition|RollupsOver|RollupBinAlong' -count=1`. Expected: FAIL. Implement.
- [ ] **Step 4:** Run `go test -p 1 ./internal/metadata -count=1`. Expected: PASS, including `TestSchemaInputRules` and `TestSearchableFlag`.
- [ ] **Step 5:** Commit: `metadata: roll-up summary definitions, derivation and checks`.

### Task 3: `internal/rollup` — classification and filter checks

Safety-critical: no.

**Files:**
- Create: `internal/rollup/classify.go`, `internal/rollup/filters.go`, test `internal/rollup/classify_test.go`

**Interfaces:**
- Consumes: `metadata.BuildField`, `listviews.ValidFilter`.
- Produces:
  ```go
  type Verdict int
  const (Supported Verdict = iota; Unsupported; Invalid)
  // Computed reports whether object.field is a formula or roll-up that the
  // catalog keeps or the same bundle adds. nil means the snapshot alone.
  type Computed func(object, field string) bool
  func Classify(s metadata.Snapshot, computed Computed, in metadata.FieldInput) (Verdict, string, error)
  func CheckFilters(detail metadata.Object, filters []metadata.SummaryFilter) (unsupported string, err error)
  func Operation(op string) (string, bool)             // any case → count|sum|min|max
  func FieldRef(detail, ref string) (string, error)    // "Detail__c.Field__c" or "Field__c" → "Field__c"
  ```
- Order inside `Classify`: unsupported reasons first, then `CheckFilters`, then `BuildField` against the master. When the master already has a live roll-up of that name, it calls `metadata.BuildRollupChange` instead (departure 24). Any failure after the unsupported step is `Invalid` with the check's message. `Classify` scans fields and never uses the `RollupsOver` index (departure 19).
- Unsupported reasons (each its own short message): a summarized or filter field that is a formula or a roll-up (a calculated catalog field, a stored `Formula` or `RollupSummary` artifact, or `computed` true) (G63-03, G63-04); a standard detail object (Q63-01); a detail object that a cascade from `PricebookEntry` reaches, so a hook's `binAlong` could delete its rows (departure 23); a relative date value (D63-07, G63-09); a filter item with `valueField` (D63-14). `within` fails `ValidFilter` and is invalid (D63-14).
- The relative-date test applies only to a Date or DateTime filter field, the same test `listviews/filter.go` applies: the value matches the date-literal form `^[A-Z_]+(:[0-9]+)?$` and `soql.Parse` reads it as a `LitDateLiteral` (`TODAY`, `LAST_N_DAYS:5`). That form is unexported in `listviews`, so `internal/rollup` writes its own. A Text or Picklist value such as `WON` is an ordinary value.

- [ ] **Step 1: Failing tests:**
  - `TestRollupClassifySupported`: the four operations, with and without filters; a Text and a Picklist filter field with `equals` `WON` are supported; a filter item's `field` as a bare `Field__c` and as `Detail__c.Field__c` gives the same definition (G63-18).
  - `TestRollupClassifyUnsupported`: one row per reason above, each with its reason text; `TODAY` and `LAST_N_DAYS:5` on a Date and a DateTime filter field; a junction detail with a master-detail field to `PricebookEntry` and a roll-up on its other master; a detail one level further down (its master-detail parent has one to `PricebookEntry`).
  - `TestRollupClassifyRedeploy`: an unchanged and a changed definition of a live roll-up classify as supported; on a master with 25 roll-ups, a change of one is supported and a 26th is invalid.
  - `TestRollupClassifyInvalid`: `within`; an unknown operation; a non-number value on a number field; a `summarizedField` with another object's prefix; a structural failure that surfaces `BuildField`'s message.
  - `TestRollupClassifyFilterOperations`: every operation `ValidFilter` accepts for Text, Picklist, Checkbox, Number, Currency, Date and DateTime filter fields is accepted; `includes` and `excludes` are invalid (departure 18).
- [ ] **Step 2:** Run `go test ./internal/rollup -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run the same command. Expected: PASS.
- [ ] **Step 4:** Commit: `rollup: classify roll-up definitions and check their filters`.

### Task 4: Migration — `sc_setup.rollup_jobs` with row-level security

Safety-critical: yes (`internal/migration`; `internal/platform/runtime_privileges.go`).

**Files:**
- Create: `internal/migration/migrations/0029_rollup_jobs.sql`, test `internal/migration/rollup_jobs_test.go`
- Modify: `internal/migration/migrate.go` (`manifest()` entry `{29, "roll-up jobs"}`), `internal/platform/runtime_privileges.go` (`"rollup_jobs": true` in `metadataRead`)

**Interfaces:**
- Produces the table:
  ```sql
  CREATE TABLE sc_setup.rollup_jobs (
   tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
   id text NOT NULL,
   field_id text NOT NULL REFERENCES sc_catalog.fields(id) ON DELETE CASCADE,
   definition jsonb NOT NULL,
   status text NOT NULL CHECK (status IN ('Pending','Running','Done','Failed')),
   last_id varchar(18),
   error text,
   created_at timestamptz NOT NULL DEFAULT now(),
   updated_at timestamptz NOT NULL DEFAULT now(),
   PRIMARY KEY (tenant_id, id));
  ```
  plus an index on `(tenant_id, created_at, id) WHERE status IN ('Pending','Running')`, owner `salescompel_owner`, `ENABLE` and `FORCE ROW LEVEL SECURITY`, policy `tenant_isolation` as in `0026_validation_rules.sql`, and `GRANT SELECT ... TO salescompel_records`.

- [ ] **Step 1: Failing tests:**
  - `TestRollupJobsMigration`: columns, keys and check as above; deleting the `sc_catalog.fields` row deletes its jobs; deleting the `sc_catalog.objects` row deletes them through the fields (departure 13); the records role can `SELECT` and cannot `INSERT`, `UPDATE` or `DELETE`.
  - `TestRollupJobsTenantIsolation`: with tenant B set, tenant A's rows are invisible, and inserting a row for tenant A is refused by the policy's `WITH CHECK`.
  - `TestRollupJobsUpgrade`, modelled on `TestUsageLimitsUpgrade`: a database migrated to the version before, holding a tenant with a stored `RollupSummary` artifact, upgrades to a table equal to a fresh install (columns, defaults, constraints, policy, grants, forced RLS). The artifact is still an artifact afterwards (D63-09).
- [ ] **Step 2:** Run `TZ=UTC go test -p 1 ./internal/migration -run 'RollupJobs' -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run `TZ=UTC go test -p 1 ./internal/migration -count=1` (includes `TestFreshMigration`, `TestOldestSchemaUpgradeMatchesFresh`, `TestRecordLifecycleUpgrade`) and `go test -p 1 ./internal/platform -run 'AccessMatrix|Runtime' -count=1`. Expected: PASS.
- [ ] **Step 4:** Commit: `migration: sc_setup.rollup_jobs with row-level security`. Then run `bash scripts/check-migrations.sh upstream/main HEAD`.

### Task 5: Records — filter SQL and the calculation

Safety-critical: yes (`internal/records`).

**Files:**
- Create: `internal/records/rollup_filter.go`, `internal/records/rollup_calc.go`, `internal/records/rollup_lock.go`; tests `internal/records/rollup_lock_test.go` (database), `internal/records/rollup_filter_test.go` (no database), `internal/records/rollup_calc_test.go`, `internal/records/rollup_fixture_test.go` (master, detail and roll-up builders, on the pattern of `bin_fixture_test.go`), `internal/rollup/listview_test.go` (database)

**Interfaces:**
- Produces:
  ```go
  // rollupFilterSQL returns a boolean SQL expression over alias for filters,
  // with values appended to args as bind parameters. Identifiers come from
  // Field.Column through pgx.Identifier.Sanitize; values are never inlined.
  func rollupFilterSQL(detail Object, alias string, filters []metadata.SummaryFilter, args []any) (string, []any, error)
  // calculateRollups writes the roll-ups of master over one detail object for
  // ids, one UPDATE per foreign key. The caller holds each master's lock
  // (FOR NO KEY UPDATE or stronger) from an earlier statement.
  func calculateRollups(ctx context.Context, db database, p Principal, master Object, rollups []metadata.Field, ids []string) error
  // calculateMasters calculates every roll-up of each locked master, in
  // lock order; detail "" means all detail objects.
  func calculateMasters(ctx context.Context, db database, p Principal, masters map[string][]string, detail string) error
  // rollup_lock.go: the only code that takes roll-up locks.
  // sortedMasters orders masters by the string Object.TableSQL(), then id,
  // in byte order, and drops duplicate ids.
  type masterRef struct{ Object Object; ID string }
  func sortedMasters(p Principal, masters map[string][]string) ([]masterRef, error)
  // lockRollupMasters locks in that order, each table's ids with
  // ORDER BY id COLLATE "C": masters FOR NO KEY UPDATE, and root, when not
  // nil, FOR UPDATE at its sorted place (the delete's lock step).
  func lockRollupMasters(ctx context.Context, db database, p Principal, masters map[string][]string, root *masterRef) error
  // RollupBatch reads the next limit masters after `after` in primary key
  // order (id > after ORDER BY id LIMIT, no lock), locks them through
  // lockRollupMasters (byte order, FOR NO KEY UPDATE) and calculates field
  // on them. For the job.
  func (t *Tx) RollupBatch(ctx context.Context, master, field, after string, limit int) (last string, done bool, err error)
  ```
- The statement: lock in an earlier statement, then aggregate once in a subquery `agg` and compare against it:
  ```sql
  UPDATE <master> m SET (<c1>, …) = (agg.a1, …), system_modstamp = now()
  FROM (SELECT x.id, <agg1> AS a1, …
        FROM (SELECT DISTINCT id FROM unnest($2::text[]) AS u(id)) AS x(id)
        LEFT JOIN <detail> d ON d.tenant_id = $1 AND d.<fk> = x.id
        GROUP BY x.id) agg
  WHERE m.tenant_id = $1 AND m.id = agg.id
    AND (m.<c1>, …) IS DISTINCT FROM (agg.a1, …)
  ```
  The ids are distinct (`sortedMasters` drops duplicates, and the `SELECT DISTINCT` keeps it so), so each master joins one `agg` row. `<agg>` is `count(d.id)`, `coalesce(sum(d.<col>),0)`, `min(d.<col>)` or `max(d.<col>)`, each with `FILTER (WHERE …)`; `<col>` is the summarized field's column, always qualified with `d.` so it cannot clash with the alias `x(id)`. `count(d.id)` gives 0 for a master with no detail rows. With one column the row forms become plain columns. `LastModifiedDate` and `LastModifiedById` stay (D63-08). No permission of the caller is checked and hidden detail rows count (G63-07).
- Multi-currency (tenant switch on, currency summarized field): each amount is `d.<col> * master rate / detail rate`, joining the master row and `sc_setup.currency_types` inside `agg` as `recountCampaigns` does, then aggregated and rounded to the column's scale.
- `RollupBatch` pages in the primary key's order (the column's collation, so the index answers it) and locks each page through `lockRollupMasters`; within one master table the lock is byte order of ids (`COLLATE "C"`), the order Go's `sort.Strings` gives.
- Filter meaning follows the list view: `notEqual` also matches null; text compares without case; a picklist value list splits on commas; `contains`, `notContain` and `startsWith` escape `%`, `_` and `\`; several filters combine with AND (G63-01).

- [ ] **Step 1: Failing tests:**
  - `TestRollupFilterSQL` (no database): each operation for each filter kind gives the expected SQL text and argument list; a value with `%`, `_`, `\` or a quote stays a bound argument.
  - `TestRollupLockSortOrder` (database): masters of two tables come out sorted by the `TableSQL()` string, then id, in byte order (an upper-case id sorts before a lower-case one), with duplicates dropped; for mixed-case ids the order of `lockRollupMasters`' SQL equals the Go order, and `RollupBatch`'s pages follow the table's `ORDER BY id` and together cover every master once; `TestRollupPageUsesPrimaryKey`: the page query reads the primary key with no sort; a root passed in is locked `FOR UPDATE` at its sorted place.
  - `TestRollupCalcOperations`: the four operations over details that match and do not match a filter.
  - `TestRollupCalcEmptySet`: no matching detail gives count 0, sum 0, min null, max null (D63-03).
  - `TestRollupCalcKeepsLastModified`: `LastModifiedDate` and `LastModifiedById` do not move; `SystemModstamp` moves only when a value changes (D63-08, G63-06).
  - `TestRollupCalcHiddenFieldCounted`: a principal without read access to the summarized field still gets the full sum (G63-07).
  - `TestRollupCalcHiddenRowCounted`: a detail row the principal cannot see through sharing is still counted and summed (G63-07).
  - `TestRollupCalcMultiCurrency`: an EUR master over USD and EUR details sums converted, rounded to scale.
  - `TestRollupCalcOverflow` (Review Focus 5): a sum past `numeric(18,0)` returns `*APIError` 400 `NUMBER_OUTSIDE_VALID_RANGE`.
  - `TestRollupCalcBatch`: `RollupBatch` over 450 masters with limit 200 returns `done` on the third call; `last` is the last id done.
  - `TestRollupFilterMatchesListView` (`internal/rollup`, database): for each operation and filter kind, a count roll-up with that filter equals the number of rows the same filter returns as a list view (`listviews.Compile`, run through `records.Tx.Query`).
- [ ] **Step 2:** Run `go test ./internal/records -run RollupFilterSQL -count=1`, `go test -p 1 ./internal/records -run 'RollupCalc|RollupLockSortOrder' -count=1` and `go test -p 1 ./internal/rollup -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run the same commands. Expected: PASS.
- [ ] **Step 4:** Commit: `records: roll-up filter SQL and calculation`.

### Task 6: Records — create, update and reparent

Safety-critical: yes (`internal/records`).

**Files:**
- Create: `internal/records/rollup_write.go`, `internal/records/rollup_upsert.go`; tests `internal/records/rollup_write_test.go`, `internal/records/rollup_upsert_test.go`
- Modify: `internal/records/write.go` — `insertRecord`: begin after `checkLookups` (so a missing or hidden master keeps its error), finish after the `INSERT`; `updateRecordFrom`: begin after `updateCurrency` and before `runPrecondition` (the first statement that can lock the row), finish after the `UPDATE`; then the master's own currency change. At most 10 added lines. `internal/records/upsert.go` — in `UpsertBy`, call `lockUpsertRollup` next to `lockUpsertParent`, before `matchKey`, and run its recheck after `matchKey`. At most 6 added lines.

**Interfaces:**
- Consumes: `Snapshot.RollupsOver`, `calculateMasters`, `lockRollupMasters`, `deferDerived`.
- Produces:
  ```go
  // rollupWrite is one detail write's roll-up work: the masters it locked.
  type rollupWrite struct{ detail Object; masters map[string][]string }
  // nil when the object has no roll-ups (one map lookup) or nothing relevant changes.
  func beginRollupInsert(ctx context.Context, db database, p Principal, o Object, data map[string]any) (*rollupWrite, error)
  func beginRollupUpdate(ctx context.Context, db database, p Principal, o Object, id string, data map[string]any) (*rollupWrite, error)
  func (w *rollupWrite) finish(ctx context.Context, db database, p Principal) error // nil-safe
  func masterCurrencyChanged(ctx context.Context, db database, p Principal, o Object, id string, data map[string]any) error
  var errRollupMasterMoved = &APIError{Status: 409, Code: "UNABLE_TO_LOCK_ROW", Message: "<own words: the record's master changed; retry>"}
  // lockUpsertRollup reads the masters of the row the key matches without a
  // lock (keyRows, LIMIT 2), adds the masters data names, and locks them all.
  // recheck, called with matchKey's locked ids, reads the locked row's masters
  // again: a changed master, or a match that arrived after the read, is
  // errRollupMasterMoved. No roll-ups over o: a no-op recheck.
  func lockUpsertRollup(ctx context.Context, db database, p Principal, o Object, byID bool, key Field, value, canonical string, data map[string]any) (recheck func(locked []string) error, err error)
  ```
- An update is relevant when `data` names the foreign key, a summarized field, a filter field, or `CurrencyIsoCode` for a currency roll-up in a multi-currency tenant. The old master ids are read without a lock, the old and new masters are locked, and the ids are read again; a difference is `errRollupMasterMoved` (as `activity.go` does).
- An upsert's later `update()` or `create()` locks the same masters again; a lock the transaction holds does not wait.
- In load mode under a collector, `deferDerived(ctx, p, master, ids...)` records the masters and the step takes no lock and calculates nothing.

- [ ] **Step 1: Failing tests:**
  - `TestRollupWriteCreate`, `TestRollupWriteNewMasterZero` (a master created after the roll-up reads 0 for count and sum).
  - `TestRollupWriteUpdate`: a change of the summarized field and of a filter field moves the value; a change of an unrelated field takes no master lock (it completes while another transaction holds that master).
  - `TestRollupWriteReparent`: both masters change.
  - `TestRollupWriteReparentRace`: a test seam between the unlocked read and the locks reparents the row from another connection; the update fails with 409 `UNABLE_TO_LOCK_ROW`.
  - `TestRollupWriteHiddenMaster`: a missing master and one the caller cannot read keep their existing errors.
  - `TestRollupWriteSkipsMasterRule`: an active master rule on the roll-up does not refuse the detail write; the next edit of the master is refused by it (G63-08).
  - `TestRollupWriteCurrency`: a detail's `CurrencyIsoCode` change and a master's `CurrencyIsoCode` change both recalculate; a changed conversion rate recalculates nothing (D63-11, G63-12).
  - `TestRollupWriteTenantIsolation`: a roll-up on Account in tenant A leaves tenant B's accounts and catalog unchanged.
  - `TestRollupWriteConcurrentSameMaster` (Review Focus 1): writer 1 inserts and stays open; writer 2's insert under the same master is seen waiting on a lock; writer 1 commits, writer 2 commits; count 2, sum right. Plus 20 parallel inserts ending at count 20. Deadlines 30 s, no time assertion.
  - `TestRollupWriteUpsertConcurrent` (Review Focus 7, `rollup_upsert_test.go`): an upsert by external id that updates a detail row runs beside a transaction that holds the master and then updates the same row; both end without deadlock and the value is right. An upsert that creates also ends right. Deadlines 30 s.
  - `TestRollupWriteUpsertMoved` (Review Focus 7): a test seam between `lockUpsertRollup`'s read and `matchKey` reparents the matched row from another connection; the upsert fails with 409 `UNABLE_TO_LOCK_ROW` and nothing changes.
- [ ] **Step 2:** Run `go test -p 1 ./internal/records -run RollupWrite -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run it again, then `go test -p 1 ./internal/records -count=1`. Expected: PASS.
- [ ] **Step 4:** Commit: `records: keep roll-ups right on create, update, upsert and reparent`.

### Task 7: Records — deletes and junction rows

Safety-critical: yes (`internal/records`).

**Files:**
- Create: `internal/records/rollup_delete.go`, test `internal/records/rollup_delete_test.go`
- Modify: `internal/records/delete.go` (in `deleteLive`, call `beginRollupDelete` right after `checkDelete` and before `hookDelete`; pass the plan to `prepareCascade`), `internal/records/bin_cascade.go` (`cascadeEffects.rollups`; `prepareCascade` parameter; `run` calculates roll-ups, then campaigns), `internal/records/bin.go` (`cascadeFrom` gets a `lock bool` for the lock step's unlocked read; both existing callers, `cascadeSet` and `binAlong`, pass `true`, so `binAlong` does not change its behaviour, departure 23)

**Interfaces:**
- Produces:
  ```go
  // rollupDelete is the delete's lock step (departure 21). It reads, without
  // locks, the root's masters, the rows the cascade will reach and their
  // surviving masters; locks them in the order "Lock order" gives; then reads
  // the root's masters again (a change is errRollupMasterMoved).
  type rollupDelete struct{ masters map[string][]string }
  func beginRollupDelete(ctx context.Context, db database, p Principal, o Object, id string) (*rollupDelete, error)
  // collect compares the locked cascade set's surviving masters with the plan:
  // one that was not locked is errRollupMasterMoved; the rest go to fx.rollups.
  func (d *rollupDelete) collect(ctx context.Context, db database, p Principal, set binSet, fx *cascadeEffects) error
  func prepareCascade(ctx context.Context, db database, p Principal, object, root string, set binSet, rd *rollupDelete) (*cascadeEffects, error)
  ```
- The lock step makes two `lockRollupMasters` calls: the root's own masters with no root, then the surviving masters with the root passed in, so the root's `FOR UPDATE` takes its sorted place.
- The root's own masters (a detail deleted alone) are locked first and calculated with the surviving masters (departure 9). `fx.run` calls `calculateMasters` before `recountCampaigns`; the masters are already locked, so no new lock is taken there.
- `hookDelete` then locks the root again; a lock the transaction holds does not wait.

- [ ] **Step 1: Failing tests:**
  - `TestRollupDeleteDetail`: deleting a detail moves its master's value.
  - `TestRollupDeleteMasterJunction`: deleting master A cascades junction rows; master B's roll-ups over the junction are right.
  - `TestRollupDeleteNestedCascade`: A → detail D → junction E with second master B; deleting A recalculates B.
  - `TestRollupDeleteJunctionChanged` (Review Focus 2): a seam between the unlocked read and the locks inserts a junction row under the root and another master; the delete fails with 409 `UNABLE_TO_LOCK_ROW` and nothing is deleted.
  - `TestRollupDeleteJunctionConcurrent` (Review Focus 2): deleting A while another transaction writes a junction row under B (and a second, surviving A2) ends without deadlock; B's value is right. Run once with A sorting before B and once after. Deadlines 30 s.
  - `TestRollupDeleteUpdateSameRow` (Review Focus 8): one transaction updates a detail row's summarized field and stays open; a delete of the same row is seen waiting on a lock; the update commits, then the delete; the master's value leaves the row out. Then the same with the delete first. Deadlines 30 s.
  - `TestRollupDeleteLockOrder` (Review Focus 8): a test seam records the lock statements of one delete: the root's masters, then the root and the surviving masters in sort order, all before `hookDelete` runs.
  - `TestRollupDeleteRootMoved`: a seam between the unlocked read and the locks reparents the root detail row; the delete fails with 409 `UNABLE_TO_LOCK_ROW` and nothing is deleted.
- [ ] **Step 2:** Run `go test -p 1 ./internal/records -run RollupDelete -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run it again, then `go test -p 1 ./internal/records -run 'Bin|Cascade|Delete|Undelete|Pricebook|Rollup' -count=1`. Expected: PASS.
- [ ] **Step 4:** Commit: `records: roll-ups on delete, junction rows in a cascade`.

### Task 8: Records — undelete and load mode

Safety-critical: yes (`internal/records`).

**Files:**
- Create: `internal/records/rollup_restore.go`, test `internal/records/rollup_restore_test.go`
- Modify: `internal/records/undelete_hooks.go` (`runUndeletes` calls the step before `recountCampaigns`), `internal/records/load_derived.go` (`recomputeDerived` calculates generic roll-ups after the object's own arm, departure 29; an object with roll-ups and no arm returns nil instead of `INVALID_TYPE`), `internal/records/load_mode.go` (comment: the roll-up step is not a hook and its load behaviour is "deferred")

**Interfaces:**
- Produces:
  ```go
  // rollupsRestored locks the live masters of restored detail rows
  // (lockRollupMasters) and calculates them, and calculates every restored row of an
  // object that carries roll-ups (its bin copy may predate the definition).
  func rollupsRestored(ctx context.Context, db database, p Principal, s *restoreState) error
  // recomputeRollups locks the existing ids of a master object
  // (lockRollupMasters) and calculates all its roll-ups; it reports whether the object has any.
  func recomputeRollups(ctx context.Context, db database, p Principal, object string, ids []string) (bool, error)
  ```

- [ ] **Step 1: Failing tests:**
  - `TestRollupUndeleteDetail`: restoring a detail moves its live master's value.
  - `TestRollupUndeleteMaster`: a master restored with its details has the right value.
  - `TestRollupUndeleteMasterStaleBinCopy` (Review Focus 3): delete a master with details, create a count roll-up on its object, restore: the value is the count, not null.
  - `TestRollupLoadDefers`: load-mode detail inserts record the masters in `DeferredTouches` and take no master lock; `RecomputeDerived` sets the values; a missing master is skipped.
  - `TestRollupLoadOpportunityMaster`: a custom detail of Opportunity; `RecomputeDerived("Opportunity", …)` sets the roll-up and still runs the opportunity's own arm.
  - Added while implementing: `TestRollupUndeleteJunction` (restoring a junction master recalculates the surviving second master), `TestRollupLoadInvalidType` (an object with neither roll-ups nor an arm stays `INVALID_TYPE`), `TestRollupLoadQuoteLockOrder` (departure 29).
- [ ] **Step 2:** Run `go test -p 1 ./internal/records -run 'RollupUndelete|RollupLoad' -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run it again, then `go test -p 1 ./internal/records -run 'Undelete|Load|EveryDeleteHookHasUndelete' -count=1` and `go test -p 1 ./internal/load -run Derived -count=1`. Expected: PASS.
- [ ] **Step 4:** Commit: `records: roll-ups on undelete and in load mode`.

### Task 9: The recalculation job

Safety-critical: yes (`internal/metadata`).

**Files:**
- Create: `internal/metadata/rollup_jobs.go`, test `internal/metadata/rollup_jobs_test.go`; `internal/rollup/job.go`, test `internal/rollup/job_test.go`
- Modify: `internal/metadata/admin_tx.go` (`createFieldTx` queues a job when the field has `Summary`; one call)

**Interfaces:**
- Consumes: `(*records.Tx).RollupBatch`, `records.WithTenantTx`, `records.Bind`, `metadata.Load`.
- Produces:
  ```go
  // metadata
  func QueueRollupJobTx(ctx context.Context, tx pgx.Tx, tenant string, f Field) (string, error) // Pending, keyed to f's Summary
  // rollup
  const BatchSize = 200
  func RunBatch(ctx context.Context, pool *pgxpool.Pool, tenant string) (bool, error)               // one batch of the tenant's oldest open job
  func RunNext(ctx context.Context, pool *pgxpool.Pool, after string) (string, bool, error)         // rotation across tenants after `after`
  func RunToEnd(ctx context.Context, pool *pgxpool.Pool, tenant, fieldID string) error             // the field's open jobs, batch by batch
  func Recalculate(ctx context.Context, pool *pgxpool.Pool, tenant, object, field string) error    // queue, then RunToEnd (D63-12)
  func ResetRunning(ctx context.Context, pool *pgxpool.Pool) error                                 // Running → Pending, every tenant
  func CleanDone(ctx context.Context, pool *pgxpool.Pool, before time.Time) error                  // delete Done rows, every tenant
  func Status(ctx context.Context, q Querier, tenant string) (map[string]string, error)            // field id → "calculating" | "failed"
  ```
- A batch is one `records.WithTenantTx` transaction (shared catalog lock only): take the job row `FOR UPDATE SKIP LOCKED`, load the catalog, end the job as `Done` if the field's definition differs from the job's (departure 11), else `RollupBatch(master, field, last_id, 200)`, save `last_id`, status `Running` or `Done`, `updated_at`. The job never runs inside the change's own transaction (D63-05).
- **Principal.** The batch binds `policy.Principal{Tenant: tenant}` with an `ExecutionContext` of `APIVersion` `"65.0"`, `PrivilegeMode` `"user"` and `SharingMode` `"tenant"` (what `policy` `Validate` requires), on the owner pool. The calculation checks no permission, so none is consulted.
- **Errors** (departure 26). A batch that fails with SQLSTATE `40P01`, `40001` or `55P03` rolls back and stays open: the worker tries it on a later turn, and `RunToEnd` tries it again at once, at most 5 times in a row. Any other error rolls back, and a second transaction marks the job `Failed` with the error text.
- **Across tenants.** `ResetRunning`, `RunNext` and `CleanDone` list the tenants first, then run one tenant-scoped transaction per tenant, as `Engine.tenants` and `Engine.scoped` do (`worker.go`). Forced row-level security hides every row outside the set tenant, also from the owner.
- **`RunToEnd` waits.** It takes the field's oldest open job row with plain `FOR UPDATE`, so it waits for a worker's batch instead of skipping it. It loops until the field has no `Pending` or `Running` job left; it never returns early because a row was locked.

- [ ] **Step 1: Failing tests:**
  - `TestRollupJobQueuedOnCreate` (`internal/metadata`): `CreateField` of a roll-up adds one `Pending` job with its definition; other fields add none.
  - `TestRollupJobRunsToEnd`: 450 masters, three batches, every value right, status `Done`.
  - `TestRollupJobResume`: after one batch set the job `Running`, drift master #1's stored value by a direct owner update, call `ResetRunning` and `RunToEnd`: the job resumes after the saved id (master #1 keeps its drift) and every later master is right.
  - `TestRollupJobSuperseded`: after one batch, change the field's definition and queue a second job; the first ends `Done` without another batch, the second runs.
  - `TestRollupJobFailed`: an overflowing master fails the job with its error; `Status` gives `failed`; another field's job is unaffected.
  - `TestRollupJobRetriesPassingError`: a test seam makes the first batch fail with `40P01`; the job stays open and ends `Done`, not `Failed`, with every value right.
  - `TestRollupJobRunToEndBesideWorker`: another transaction holds the job row as a worker's batch does; `RunToEnd` is seen waiting on a lock; the holder commits; `RunToEnd` returns only when the job is `Done` and every value is right. Deadline 30 s.
  - `TestRollupJobCleanDone`: a `Done` row older than the cut-off is deleted in each of two tenants; a newer one, a `Failed` one and an open one stay.
  - `TestRollupJobNoExclusiveCatalogLock` (Review Focus 4): with another session holding `pg_advisory_lock_shared(739102)`, a batch completes under a 30 s deadline.
  - `TestRollupJobWriterBesideBatch` (Review Focus 4): a batch transaction holds its masters; a detail insert under one of them waits; the batch commits, the insert commits; the value is right.
  - `TestRollupJobTenantRotation`: two tenants with open jobs; `RunNext` alternates between them; `ResetRunning` sets a `Running` job back to `Pending` in both.
  - `TestRollupJobSkipsMasterRule`: a batch moves a value that breaks an active validation rule of the master; the batch ends `Done` and the value is stored (a mass recalculation runs no validation, H1).
  - `TestRollupJobStatus`: `Pending` and `Running` give `calculating`; `Done` gives no entry.
- [ ] **Step 2:** Run `go test -p 1 ./internal/metadata -run RollupJob -count=1` and `go test -p 1 ./internal/rollup -run RollupJob -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run them again, then `go test -p 1 ./internal/metadata ./internal/rollup -count=1`. Expected: PASS.
- [ ] **Step 4:** Commit: `rollup: the recalculation job`.

### Task 10: Metadata worker rotation

Safety-critical: no. `internal/platform/load.go` is not an OAuth, session, HTTP, sharing or privilege file (departure 25).

**Files:**
- Create: `internal/metadeploy/rollup_worker.go`, test `internal/metadeploy/rollup_worker_test.go`
- Modify: `internal/metadeploy/worker.go` (`RunOnce` alternates; `Run` calls `rollup.ResetRunning` at startup next to the interrupted-deploy cleanup; `rollup.CleanDone` runs next to each 30-day `metadata_jobs` cleanup, at startup and in `cleanup()`), `internal/platform/load.go` (`Store.deployMetadata` calls `engine.RunOnceDeploy`; one changed line; not safety-critical, departure 25)

**Interfaces:**
- Consumes: `rollup.RunNext`, `rollup.ResetRunning`, `rollup.CleanDone`.
- Produces: `Engine` gains unexported `rollupTurn bool` and `lastRollup string`, `func (e *Engine) runRollupTurn(ctx context.Context) (bool, error)` and `func (e *Engine) RunOnceDeploy(ctx context.Context) (bool, error)` (the deploy claim of `RunOnce`, every tenant, no roll-up batch). After a turn that ran a deploy job, the next `RunOnce` runs a roll-up batch first if one is open; otherwise deploy claims come first. `RunOnceTenant` runs deploy jobs only (departure 16).

- [ ] **Step 1: Failing tests:**
  - `TestRollupWorkerRotation`: a pending deploy and a roll-up job of two batches: `RunOnce` runs deploy, batch, batch; with a second deploy queued in between, it alternates.
  - `TestRollupWorkerResetsRunning`: `Run` at startup sets a `Running` roll-up job back to `Pending`.
  - `TestRollupWorkerTenantOnly`: `RunOnceTenant` leaves an open roll-up job alone.
  - `TestRollupWorkerDeployOnly`: `RunOnceDeploy` runs a pending deploy and leaves an open roll-up job alone.
  - `TestRollupWorkerCleansDone`: `Run` at startup deletes a `Done` roll-up job older than 30 days and keeps a newer one.
- [ ] **Step 2:** Run `go test -p 1 ./internal/metadeploy -run RollupWorker -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run it again, then `go test -p 1 ./internal/metadeploy -run 'Worker|Engine' -count=1` and `go test -p 1 ./internal/platform -run 'Load' -count=1`. Expected: PASS.
- [ ] **Step 4:** Commit: `metadeploy: roll-up batches in rotation with deploy jobs`.

### Task 11: CLI — field create, recalculate and inspect

Safety-critical: no.

**Files:**
- Create: `cmd/salescompel/schema_rollup.go`, test `cmd/salescompel/schema_rollup_test.go`
- Modify: `cmd/salescompel/schema.go` (summary members in `definitionFile`; the `RollupSummary` branch in `parseDefinition`; kind `rollup` with flags `tenant`, `field`; dispatch for field create and inspect; usage text)

**Interfaces:**
- Consumes: `rollup.Classify`, `rollup.RunToEnd`, `rollup.Recalculate`, `rollup.Status`, `metadata.CreateField`, `metadata.CreateStoredField`.
- Produces:
  - JSON members `summaryForeignKey`, `summarizedField`, `summaryOperation` (any case), `summaryFilterItems` (`field`, `operation`, `value`, `valueField`), named as in M1.
  - `func summaryFrom(d definitionFile) (*metadata.Summary, error)`
  - `func createRollupField(ctx context.Context, pool *pgxpool.Pool, req schemaRequest, out io.Writer) error` — supported: create the field, run its job to the end, print the field; unsupported: keep the raw definition as a stored artifact and print `status: "stored-not-enforced"` with the reason; invalid: an error, nothing stored.
  - `salescompel schema rollup recalculate --tenant T --field Object.Field` → `rollup.Recalculate`, then prints the field and `done`.
  - `func inspectRollups(ctx context.Context, tx pgx.Tx, s metadata.Snapshot, v map[string]any) error` — adds `summary` and `rollupStatus` (`ready`, `calculating`, `failed`) to each roll-up field in `schema inspect`.
- A `RollupSummary` definition without summary members keeps today's stored path (departure 15).

- [ ] **Step 1: Failing tests:**
  - `TestSchemaRollupDefinition` (no database): members parse; the operation in any case; filter items; no members → stored path; an unknown member is refused.
  - `TestSchemaRollupCreate`: a supported roll-up on a master with records is calculated before the command returns.
  - `TestSchemaRollupUnsupported`: a formula operand is stored with its reason.
  - `TestSchemaRollupInvalid`: `within` returns an error and stores nothing.
  - `TestSchemaRollupRecalculate`: a drifted value is repaired.
  - `TestSchemaRollupInspect`: inspect prints the definition and `ready`.
- [ ] **Step 2:** Run `go test -p 1 ./cmd/salescompel -run 'SchemaRollup|SchemaDefinitionFile|SchemaFieldFlags' -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run it again. Expected: PASS.
- [ ] **Step 4:** Commit: `cmd: roll-up fields in schema field create, recalculate and inspect`.

### Task 12: Candidate endpoint, OpenAPI and the HTTP paths

Safety-critical: yes (`internal/platform/http.go`).

**Files:**
- Create: `internal/platform/http_rollups.go`; tests `internal/platform/http_rollups_test.go`, `internal/platform/rollup_paths_test.go`; `compat/clients/node/src/candidate-openapi-rollups.ts` (on the pattern of `candidate-openapi-validation-rules.ts`: `rollupOperations` and `candidateRollupSource(path, id)`); `compat/clients/node/test/candidate-openapi-inventory-plan63.ts` (`plan63Expected`, `plan63Sources`, as `candidate-openapi-inventory-plan62.ts`)
- Modify: `internal/platform/http.go` (route `candidate/sobjects/{object}/rollups`, next to `storedFields`), `api/candidate-openapi.yaml` (operation `candidateRollups` with `x-source: candidate`, and schema `Rollups`), `compat/clients/node/src/candidate-openapi-operations.ts` (spread `rollupOperations`), `compat/clients/node/src/candidate-openapi-shell.ts` (`candidateRollupSource(path, id)` joins the `source !== "candidate"` branch of `operationPolicy`), `compat/clients/node/test/candidate-openapi-contract.test.ts` (spread `plan63Expected`; check `plan63Sources`)

**Interfaces:**
- Consumes: `rollup.Status`, `records.Readable`, `p.Perms.FieldRead`.
- Produces: `GET /services/data/v65.0/candidate/sobjects/{object}/rollups` →
  ```json
  {"rollups":[{"name":"Total__c","label":"Total","operation":"sum","detail":"Line__c",
    "foreignKey":"Order__c","field":"Amount__c",
    "filters":[{"field":"Stage__c","operation":"equals","value":"Won"}],"status":"ready"}]}
  ```
  `status` is `ready`, `calculating` or `failed`. 404 `NOT_FOUND` for an object the caller cannot read (as `storedFields`, D33-02). Only roll-up fields the caller can read are listed. Without read access to the detail object, `detail`, `foreignKey`, `field` and `filters` are left out; an unreadable detail field leaves out its member or filter item. `GET` only.

- [ ] **Step 1: Failing tests:**
  - `TestRollupsEndpoint`: definition and status, `calculating` while a job is open.
  - `TestRollupsEndpointHidesUnreadable` (Review Focus 6) and `TestRollupsEndpointNotFound`.
  - `TestRollupPathsWrite`: REST create, update, delete and undelete; Collections with `allOrNone` true and false; Composite; Bulk ingest — the master's value after each. The overflow case returns 400 `NUMBER_OUTSIDE_VALID_RANGE` and stores nothing (Review Focus 5).
  - `TestRollupPathsRefuseWrite`: writing the roll-up through REST, Collections and Bulk is refused with `INVALID_FIELD_FOR_INSERT_UPDATE`.
  - `TestRollupPathsRead`: describe gives the result type, `calculated: true`, `createable: false`, `updateable: false`, `nillable: true` (G63-05); SOQL selects, filters and sorts on it; a list view filters on it; a report groups masters and shows it; a REST `GET` of the master returns it.
  - Node: `candidate-openapi-contract.test.ts` fails until the new path is registered, and passes with `plan63Expected` and `plan63Sources`.
- [ ] **Step 2:** Run `go test -p 1 ./internal/platform -run 'Rollups|RollupPaths' -count=1`, and from `compat/clients/node` `node --import tsx --test test/candidate-openapi-contract.test.ts`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run them again, then `go test -p 1 ./internal/platform -run 'OpenAPI|StoredFields|AccessMatrix' -count=1`, `go test ./api -count=1`, `npm --prefix compat/clients/node run typecheck` and `npm --prefix compat/clients/node run format:check`. Expected: PASS.
- [ ] **Step 4:** Commit: `platform: roll-ups endpoint and write and read paths`.

### Task 13: Metadata — delete guards, change and conversion

Safety-critical: yes (`internal/metadata`).

**Files:**
- Create: `internal/metadata/rollup_guard.go`, `internal/metadata/rollup_tx.go`, test `internal/metadata/rollup_tx_test.go`; test `internal/metadeploy/rollup_guard_test.go`
- Modify: `internal/metadata/admin_tx.go` (guard calls in `DeleteFieldTx` and `DeleteObjectTx`; `GuardRollupReference` in `createFieldTx`), `internal/metadeploy/destructive.go` (call the guards while validating, as `validation.GuardFieldDelete` is called)

**Interfaces:**
- Produces:
  ```go
  func GuardRollupFieldDelete(s Snapshot, object, field string) error // foreign key, summarized or filter field of a roll-up
  func GuardRollupObjectDelete(s Snapshot, object string) error      // a detail object of a roll-up
  // GuardRollupReference refuses a new MasterDetail field or Cascade lookup
  // after which BinAlongReaches would hold for a live roll-up's detail.
  func GuardRollupReference(s Snapshot, f Field) error
  // RollupChange names what next changes that may not change: "detail object",
  // "foreign key", "type", "precision" or "scale"; "" when allowed.
  func RollupChange(f, next Field) string
  // UpdateRollupTx changes label, operation, summarized field or filters of a
  // live roll-up, sets or drops the live DEFAULT 0, and queues a job when the
  // calculation changed. BuildRollupChange checks `in` (departure 24).
  func UpdateRollupTx(ctx context.Context, tx pgx.Tx, tenant string, in FieldInput) (bool, error)
  // ConvertStoredRollupTx deletes the RollupSummary artifact of the same name
  // and creates the live field (and its job) in the same transaction.
  func ConvertStoredRollupTx(ctx context.Context, tx pgx.Tx, tenant string, in FieldInput) (Field, error)
  ```
- Both guards scan the snapshot's fields and never use the `RollupsOver` index (departure 19), so a destructive deploy sees each deletion it has already made.

- [ ] **Step 1: Failing tests:**
  - `TestRollupGuardFieldDelete`: the foreign key, summarized field and a filter field cannot be deleted; another field can; the roll-up itself can, and its job rows go with it.
  - `TestRollupGuardObjectDelete`: the detail object cannot be deleted while the roll-up exists.
  - `TestRollupGuardReference`: a new master-detail field from a live roll-up's detail to `PricebookEntry` is refused with the guard's message; the same field on an object no roll-up summarizes is created.
  - `TestRollupGuardDestructiveDeploy` (`internal/metadeploy`): a destructive deploy of the foreign key fails with the guard's message; after a deploy that deletes the roll-up it succeeds; one destructive bundle that deletes the roll-up and then its foreign key succeeds.
  - `TestRollupUpdateTx`: label only → no job; operation, field or filters → one job; count → max sets no default; detail, foreign key, kind, precision or scale change → refused with what changed; on a master with 25 roll-ups, a change of one is accepted.
  - `TestRollupConvertStored`: the artifact is gone, the field exists, a job is queued; an artifact of another kind is refused.
- [ ] **Step 2:** Run `go test -p 1 ./internal/metadata ./internal/metadeploy -run 'RollupGuard|RollupUpdate|RollupConvert' -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run it again, then `go test -p 1 ./internal/metadata -count=1` and `go test -p 1 ./internal/metadeploy -run 'Destructive|Guard' -count=1`. Expected: PASS.
- [ ] **Step 4:** Commit: `metadata: roll-up delete guards, changes and conversion of stored roll-ups`.

### Task 14: Deploy and retrieve

Safety-critical: no.

**Files:**
- Create: `internal/metadeploy/rollup_fields.go`, `internal/metadeploy/rollup_retrieve.go`, test `internal/metadeploy/rollup_test.go`
- Modify: `internal/metadeploy/fields.go` (`field()` sends `type` `Summary` without `formula` to `rollupField`), `internal/metadeploy/engine.go` (`Snapshot.computed`; `Components` ranks `Summary` fields after other custom fields), `internal/metadeploy/validate.go` (fill `computed` before the visit loop), `internal/metadeploy/generate.go` (`generateObject` writes roll-ups through `rollupNode`)

**Interfaces:**
- Consumes: `rollup.Classify`, `rollup.Operation`, `rollup.FieldRef`, `metadata.CreateFieldTx`, `UpdateRollupTx`, `ConvertStoredRollupTx`, `RollupChange`.
- Produces:
  ```go
  func rollupField(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step)
  func summaryInput(o metadata.Object, c mdapi.Component) (metadata.FieldInput, error)
  func infoWith(c mdapi.Component, reason string) []mdapi.DeployMessage // stored notice plus the reason, ProblemType Info
  func (s *Snapshot) computedField(object, field string) bool          // bundle formulas and Summary fields, stored Formula/RollupSummary, calculated fields
  func rollupNode(f metadata.Field, rem *mdapi.Node) *mdapi.Node
  ```
- Outcomes: supported new → `CreateFieldTx` step (field and job); supported over a stored artifact → `ConvertStoredRollupTx`; over a live roll-up (classified against the master without that field, departure 24) → `RollupChange` then `UpdateRollupTx`, or "SalesCompel cannot change <what> on an existing field yet"; unsupported → stored artifact with `infoWith`; unsupported over a live roll-up → refused with the same message (it does not replace the field); invalid → `failure` with the check's message.
- `rollupField` first looks for a live field of the same name that is not a roll-up. If one exists, it refuses with the existing "cannot change type … on an existing field yet" failure and does not call `Classify`, so `BuildField`'s "already exists" message never reaches the caller.
- Retrieve: `type` `Summary`, `summaryForeignKey` and `summarizedField` as `Detail__c.Field__c`, `summaryOperation` lower case (G63-16), `summaryFilterItems` with qualified `field` (G63-18). The live side owns these members in `mdapi.Merge` through `liveOwned`, so a stale remainder cannot bring old filter items back.

- [ ] **Step 1: Failing tests:**
  - `TestRollupDeploy`: a supported roll-up is created, its job queued, the message successful.
  - `TestRollupDeployRedeployUnchanged`: no change and no job, also with `SUM` instead of `sum`, and on a master that holds 25 roll-ups.
  - `TestRollupDeployOverArtifact`: a stored roll-up redeployed as supported becomes live.
  - `TestRollupDeployChange`: operation or filters → job; label only → no job.
  - `TestRollupDeployRefusedChange`: foreign key or detail object change → the "cannot change" message; a roll-up over a live Number field of the same name → the "cannot change type" failure, not "already exists".
  - `TestRollupDeployUnsupportedOverLive`: refused; the live field stays.
  - `TestRollupDeployUnsupported`, one row each: formula operand in the same bundle (in both component orders), roll-up operand, standard detail, relative date, `valueField` → stored with the reason.
  - `TestRollupDeployInvalid`, one row each: `within`, unknown field, count with a `summarizedField` → the deploy fails with the message.
  - `TestRollupDeployBundleOrder`: master, detail, detail fields and four roll-ups in one ZIP, with the master's name sorting before the detail's.
  - `TestRollupRetrieveRoundTrip`: deploy, retrieve, deploy again with no change; with a remainder whose filter items are stale, and without a remainder (a CLI-made roll-up); the operation is lower case and `type` is `Summary`.
- [ ] **Step 2:** Run `go test -p 1 ./internal/metadeploy -run 'RollupDeploy|RollupRetrieve' -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run it again, then `go test -p 1 ./internal/metadeploy -count=1`. Expected: PASS.
- [ ] **Step 4:** Commit: `metadeploy: deploy and retrieve roll-up summary fields`.

### Task 15: Dry run

Safety-critical: no.

**Files:**
- Create: test `internal/dryrun/rollup_test.go`
- Modify: `internal/dryrun/metadata.go` (a stored `Summary` field's `rollup-not-live` item carries the reason from the check's Info message), `internal/dryrun/codes.go` (message: the roll-up is stored because SalesCompel cannot calculate this definition yet), `docs/migration/dry-run-codes.md` (`rollup-not-live`: when it appears now, the reasons, how to remove it)

**Interfaces:**
- Consumes: `metadeploy.Check` outcomes (departure 6).
- Produces: the item shape is unchanged; only `Message` gains the reason.
- The new tests run the real `metadeploy.Check` against the test database, not `stubCheck` (`report_test.go`), which stores every `Summary` field and so cannot tell the three outcomes apart.

- [ ] **Step 1: Failing tests** (database):
  - `TestDryRunRollupSupported`: a supported roll-up gives a supported item and no `rollup-not-live`.
  - `TestDryRunRollupUnsupported`: a formula operand gives `rollup-not-live` with the reason in the message.
  - `TestDryRunRollupInvalid`: `within` gives `metadata-invalid` with the deploy's message.
  - `TestDryRunRollupDataColumn`: a data column for a supported roll-up stays `computed-value-dropped`.
- [ ] **Step 2:** Run `go test -p 1 ./internal/dryrun -run 'DryRunRollup|EveryCodeHasMessageAndDoc|Rules' -count=1`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run it again, then `go test -p 1 ./internal/dryrun ./internal/demand -count=1`. Expected: PASS.
- [ ] **Step 4:** Commit: `dryrun: rollup-not-live only for roll-ups SalesCompel does not calculate`.

### Task 16: Web app — read-only field and "Calculating" note

Safety-critical: no.

**Files:**
- Create: `web/test/rollup-calculating.test.ts`
- Modify: `web/src/records/record-data.ts` (`RollupInfo` type), `web/src/records/record-state.ts` (fetch the roll-ups endpoint with the other optional decorations; `calculating: string[]`), `web/src/records/LayoutSection.vue` (optional `calculating` prop; a short note after the value), `web/src/records/RecordView.vue` (pass the prop), `web/src/error-messages.ts` (add `UNABLE_TO_LOCK_ROW` to the known codes), `locales/messages/{en_US,de,fr,pt_BR,iw}.json` (`field.calculating` and the `UNABLE_TO_LOCK_ROW` message: the record changed at the same time, try again)

**Interfaces:**
- Consumes: Task 12's endpoint.
- Produces: `interface RollupInfo { name: string; status: 'ready' | 'calculating' | 'failed' }`.

- [ ] **Step 1: Failing tests** (`rollup-calculating.test.ts`):
  - a calculating roll-up shows the note next to its value; a ready one shows none;
  - a failed or missing endpoint never blocks or fails the record page;
  - a calculated roll-up is not listed in the "Stored, not enforced" panel;
  - the edit form shows the roll-up read-only, as every field that is not updateable;
  - the note text comes from each locale catalog;
  - a save answered with 409 `UNABLE_TO_LOCK_ROW` shows the catalog's message, not the raw code.
- [ ] **Step 2:** Run `npm --prefix web test`. Expected: FAIL. Implement.
- [ ] **Step 3:** Run `npm --prefix web test && npm --prefix web run build`. Expected: PASS.
- [ ] **Step 4:** Commit: `web: read-only roll-up fields and a calculating note`.

### Task 17: Client and browser coverage (run in CI only)

Safety-critical: no.

**Files:**
- Create: `compat/clients/node/src/candidate-rollup-steps.ts`, test `compat/clients/node/test/candidate-rollup-steps.test.ts`
- Modify: `compat/clients/node/src/candidate-acceptance-oauth-steps.ts` (`...rollupSteps` after the validation rule steps), `compat/clients/node/src/candidate-metadata.ts` (call `rollupFlows` after `validationRuleFlows`), `compat/clients/node/test/candidate-acceptance-contract.test.ts` (step list), `compat/clients/node/src/candidate-schema-field-fixtures.ts` (a count roll-up "Children" on the typed parent over the typed child through `schema field create --definition`; a new env `CANDIDATE_FIELD_TYPES_PARENT`), `compat/clients/node/test/candidate-acceptance-group-setup.test.ts` (asserts `CANDIDATE_FIELD_TYPES_PARENT` next to `CANDIDATE_FIELD_TYPES_OBJECT`, and the roll-up's create call), `compat/clients/node/src/candidate-acceptance-browser-coverage.ts` (`connected/rollup-read-only`), `web/test/field-types.spec.ts` (the browser step)

**Interfaces:**
- Produces: `export const rollupSteps = ["rollup-summary/calculated"]`; `export async function rollupFlows(c, o)`; Playwright test `connected/rollup-read-only`.

- [ ] **Step 1:** Write `rollup-summary/calculated`: deploy a master, a detail and four roll-ups (count; sum with a filter; min of a date; max of an amount); wait for `ready` on the endpoint (30 s deadline); write detail records through REST, Collections and Bulk; read the values with SOQL and describe; delete one detail and read again; remove the fixtures with a destructive deploy. Unit-test its response checks in `candidate-rollup-steps.test.ts`.
- [ ] **Step 2:** Write `connected/rollup-read-only`: a typed parent with two children shows "Children" as 2 on its record page, and the edit form shows it read-only.
- [ ] **Step 3:** Run `npm --prefix compat/clients/node run typecheck`, `npm --prefix compat/clients/node run format:check`, and from `compat/clients/node` `node --import tsx --test test/candidate-rollup-steps.test.ts test/candidate-acceptance-contract.test.ts test/candidate-acceptance-group-setup.test.ts`. Expected: PASS. Run `npm --prefix web run build`. Do not run the acceptance script or Playwright.
- [ ] **Step 4:** Commit: `compat: roll-up acceptance step and browser step`.

### Task 18: Finish — record, upgrade notes, OpenSpec tasks, final checks

Safety-critical: no.

**Files:**
- Modify: `docs/compat/plan-63-rollup-summary-fields.md`, `openspec/changes/plan-63-rollup-summary-fields/tasks.md`

- [ ] **Step 1: Finish the record.** Move D63-01…14 into it. Fill the test map with the final test names and counts. List this plan's departures as deviations from the spec. Keep each claim marked `documented`, `extract` or `assumed`. Note what remains: G63-11 (each write aggregates the whole master) and G63-10, which names each known exception to the lock order (Global Constraints, "Lock order"): the general case of one transaction that writes detail rows under several masters (a Collections, Composite or Bulk chunk, or a reparent) and locks master M2 while it holds detail row R1; a nested cascade whose second master sorts against the order; a root's master that is also a cascaded row's second master; a junction's master without a roll-up over the junction, deleted while a junction writer holds the other master; standard parents a delete hook locks after the lock step. For each it says which paths can deadlock (REST, Collections, Composite answer `40P01` as 500 `SERVER_UNAVAILABLE`; Bulk retries) and that values stay right because the loser rolls back. It also says that the upsert recheck and the delete's changed-row checks can return 409 `UNABLE_TO_LOCK_ROW` for a row that only arrived during the window, with no real conflict, and that the caller may retry. The unsupported `PricebookEntry` case (departure 23) is listed with the other unsupported reasons, not in G63-10.
- [ ] **Step 2: Upgrade section** in the record:
  - the field definition is forward-only: an older binary cannot read a catalog that holds a roll-up;
  - stored roll-ups are not converted on upgrade; redeploy them (D63-09);
  - existing records are calculated by the job after creation or a change; `salescompel schema rollup recalculate` repairs or refreshes values;
  - a count or sum roll-up on a standard object adds a `DEFAULT 0` column to that object's shared table; other tenants never see it;
  - the migration is renamed at merge if `main` moved.
- [ ] **Step 3:** Tick every line of `tasks.md`.
- [ ] **Step 4: Final local checks:** `gofmt -l .`; `go vet ./...`; `sh scripts/check-file-size.sh`; the duplicate test-name grep; `go test -p 1 ./internal/metadata ./internal/rollup ./internal/records ./internal/metadeploy ./internal/dryrun ./internal/load ./cmd/salescompel -count=1`; `TZ=UTC go test -p 1 ./internal/migration -count=1`; the platform tests named above; `go test ./api -count=1`; web test and build; the node checks. After the commit: `bash scripts/check-dco.sh upstream/main HEAD` and `bash scripts/check-migrations.sh upstream/main HEAD`. Expected: all pass and the grep prints nothing.
- [ ] **Step 5:** Commit: `docs(plan-63): record, upgrade notes and OpenSpec tasks`. Then the final whole-branch review; the branch is pushed and the pull request opened (`Closes #111`) as CONTRIBUTING.md describes.

## Coverage

| Spec section | Task |
|---|---|
| Goals: four operations with filters | 2, 3, 5 |
| Goals: right at commit on every write path | 6, 7, 8, 12 |
| Goals: background calculation | 4, 9, 10, 11 |
| Goals: ordinary field on reads, refused on writes | 2, 12, 16 |
| Goals: deploy, retrieve, CLI, no `rollup-not-live` | 11, 13, 14, 15 |
| Design: scope of a roll-up | 2, 3 |
| Design: definition and storage (Options, FieldInput, derivation, default 0, checks, 25 limit, forward-only) | 2, 18 |
| Design: unsupported versus invalid | 3, 11, 14 |
| Design: dependency checks, job rows removed with the field | 4, 13 |
| Design: `RollupsOver` | 2 |
| Design: filters (list-view meaning, builder, equality test) | 3, 5 |
| Design: calculation (locks, statement, direct write, multi-currency, overflow) | 5, 6 |
| Design: write table — create, update, reparent; upsert (departure 22) | 6 |
| Design: write table — delete, master delete, junction rows | 7 |
| Departure 23: details a `binAlong` cascade reaches are unsupported; later references guarded | 2, 3, 13 |
| Design: write table — undelete, data load | 8 |
| Design: write table — Bulk, Collections, Composite | 12 |
| Design: lock order, one sort key (`COLLATE "C"`) and one helper with the delete's root, `UNABLE_TO_LOCK_ROW`; delete lock step (departure 21) | Global Constraints, 5, 6, 7 |
| Design: what remains (G63-10 with each known exception, G63-11) | 18 |
| Design: recalculation job, worker, startup reset; retries, `Done` cleanup, deploy-only loads (departures 25, 26) | 4, 9, 10 |
| Design: `schema rollup recalculate`, CLI create, inspect | 9, 11 |
| Design: roll-ups endpoint and OpenAPI; Node contract registration (departure 27) | 12 |
| Design: migration and upgrade test | 4 |
| Design: deploy, artifact conversion, change rules, retrieve; changes built without the old field (departure 24); a same-name field of another kind refused as a type change | 2, 3, 13, 14 |
| Design: dry run and `dry-run-codes.md` | 15 |
| Design: app; `UNABLE_TO_LOCK_ROW` message | 16 |
| Tests: metadata and rollup | 2, 3, 9, 13 |
| Tests: records | 5, 6, 7, 8 |
| Tests: job | 9, 10 |
| Tests: metadeploy | 13, 14 |
| Tests: dryrun | 15 |
| Tests: acceptance (client and browser) | 17 |
| D63-01 real column; D63-10 audit fields | 2 |
| D63-02 full aggregate; D63-08 `LastModifiedDate` untouched | 5 |
| D63-03 empty set | 2, 5 |
| D63-04 masters locked first, junction masters with the root | 6, 7 |
| D63-05 job outside the change's transaction | 9 |
| D63-06 unsupported stays stored, one code | 3, 14, 15 |
| D63-07 relative dates; D63-14 `valueField` and `within` | 3, 14 |
| D63-09 no conversion on upgrade | 4, 18 |
| D63-11 rate change recalculates nothing | 6 |
| D63-12 `schema rollup recalculate` | 9, 11 |
| D63-13 operation in any case, written lower case | 2, 3, 11, 14 |
| Constraints (one write path, safety review, file sizes, timing) | Global Constraints |

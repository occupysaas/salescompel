# Plan 40 — Activities and notes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `Task`, `Event` and classic `Note` work through every API and on
record pages, with polymorphic `WhoId`/`WhatId`/`ParentId`, the observed
Salesforce rules, and `Who.*`/`What.*`/`Parent.*` traversal in SOQL.

**Architecture:** Three catalog objects with their own tables. Rules live in
`internal/records` hooks. Record access is a new sharing clause, like the
file objects'. Polymorphic traversal compiles to one derived table per
relationship: a `UNION ALL` of each readable target's Name-set columns, each
branch carrying that target's sharing clause, joined on id.

**Tech Stack:** Go 1.25, PostgreSQL 17 with forced RLS, pgx v5, Vue 3 /
TypeScript, vue-i18n, JSforce, Playwright. No new dependency.

**Spec:** [Plan 40 design](../specs/2026-12-11-plan-40-activities-notes-design.md).
Issue #30. Observed 2026-12-11 on the reference trial org.

## Global Constraints

- No source file over 500 lines (`sh scripts/check-file-size.sh`).
- Every commit signed off (`git commit -s`).
- Migration number is taken at merge time (CONTRIBUTING, "Migration numbers");
  use the next free number now (`0024`) and recheck at merge.
- No wall-clock limits in tests; waits use deadlines of seconds.
- No local acceptance script or Playwright suite runs; CI only.
- Clean room: no CLI/SDK source reading; behavior comes from the spec's
  observations.
- Error codes and messages are copied verbatim from the spec's "Observed
  behavior"; the recurrence refusal message is "Recurring activities aren't
  supported yet." (ours).
- Web work follows `docs/ui-ux.md`; every new string goes through the
  catalogs.
- Local checks per task: the package's unit tests, `go vet ./...`,
  `gofmt -l .`, and for web tasks `npm run typecheck && npm run build` in
  `web/`, plus `sh scripts/check-file-size.sh` and `sh scripts/check-dco.sh`.
- Local database: container `sc-p40-pg` on port 55440 (memory note
  "local-test-database").

## Review Focus

1. A `WhatId` with a valid prefix but no such record (or a deleted one):
   refused like any lookup to a missing record, not stored. Test in Task 4.
2. A 15-character `WhoId`/`WhatId`: normalized to 18, and the type check
   uses the prefix. Test in Task 4.
3. A custom object created after the tenant exists: it joins `WhatId`'s
   `referenceTo`, `What.Name` resolves for it, and its delete cascades.
   Test in Task 2 and Task 8.
4. A user who can't read the What record: they get `What.Name` null, and
   `WHERE What.Name = '<that name>'` returns no rows. Test in Task 8.
5. Deleting a contact whose tasks belong to another owner the deleting user
   can't see: those tasks still go to the bin with it and come back on
   undelete. Test in Task 7.

---

### Task 0: Compatibility record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-40-activities-notes.md` (the spec's observations
  as D40-NN rows, the gaps as G40-NN rows, same layout as
  `docs/compat/plan-41-campaigns.md`)
- Create: `openspec/changes/plan-40-activities-notes/{proposal.md,tasks.md,specs/activities/spec.md}`
  (shape of `openspec/changes/plan-56-composite-tree/`)

- [ ] **Step 1:** Write both, numbering gaps: G40-01 recurrence, G40-02
  invitees/shared activities, G40-03 reminders, G40-04 `TYPEOF`, G40-05
  `OpenActivities`/`ActivityHistories` subqueries, G40-06 ContentNote
  object, G40-07 archived activities and calendars, G40-08 queue owners,
  G40-09 admin-defined task statuses, G40-10 multi-hop polymorphic
  traversal, G40-11 `NotesAndAttachments` relationship.
- [ ] **Step 2:** `openspec validate plan-40-activities-notes` passes.
- [ ] **Step 3:** Commit `docs: record Plan 40 observations and gaps`.

### Task 1: Storage

**Files:**
- Create: `internal/migration/migrations/0024_activities.sql`
- Modify: `internal/migration/migrate.go` (append entry 24, "activities and notes")
- Test: `internal/migration/activities_test.go`

**Interfaces:**
- Produces: tables `public.tasks`, `public.events`, `public.notes` and bin
  twins, columns named as the catalog in Task 2 (snake case of the field:
  `who_id`, `what_id`, `account_id`, `subject`, `activity_date`, `status`,
  `priority`, `is_high_priority`, `is_closed`, `completed_date_time`,
  `call_duration_in_seconds`, `call_type`, `call_disposition`,
  `call_object`, `reminder_date_time`, `is_reminder_set`,
  `recurrence_*`, `task_subtype`, `who_count`, `what_count`, `is_archived`;
  events add `location`, `is_all_day_event`, `activity_date_time`,
  `duration_in_minutes`, `start_date_time`, `end_date_time`, `end_date`,
  `is_private`, `show_as`, `is_child`, `is_group_event`,
  `group_event_type`, `event_subtype`, `is_recurrence2*`,
  `recurrence2_*`; notes: `parent_id`, `title`, `is_private`, `body`),
  plus the standard tenant/owner/audit/bin columns, copied from
  `0017_campaigns.sql`.

- [ ] **Step 1: Write the failing test** `TestActivitiesMigration`: after
  migrating, each of the three tables and its bin twin exist with matching
  columns (reuse the bin-match helper the campaign test uses), RLS is
  forced, runtime roles have the same grants as `campaigns`, and indexes
  `(tenant_id, who_id)`, `(tenant_id, what_id)`, `(tenant_id, account_id)`
  on tasks and events and `(tenant_id, parent_id)` on notes exist.
- [ ] **Step 2:** Run `go test ./internal/migration -run TestActivitiesMigration`; expect FAIL.
- [ ] **Step 3:** Write the migration; no FKs on `who_id`, `what_id`,
  `parent_id`; `account_id` has no FK either (it is derived and may point
  at a binned account during undelete).
- [ ] **Step 4:** Run the test and the existing migration tests that list
  table counts (`go test ./internal/migration`); fix their expected counts.
- [ ] **Step 5:** Commit `feat(migration): add task, event and note tables`.

### Task 2: Catalog objects and polymorphic targets

**Files:**
- Create: `internal/metadata/seed_activity.go` (`ActivityObjects() []Object`)
- Create: `internal/metadata/activity_targets.go`
- Modify: `internal/metadata/seed.go` (append `ActivityObjects()`; `seededGrants` gains `"Task": true, "Event": true, "Note": true`)
- Modify: `internal/metadata/seed_files.go` (`resolvePolymorphic` also resolves the activity fields)
- Modify: `internal/metadata/seed_sharing.go`, `internal/policy/sharing.go` (Task, Event, Note are `ControlledByParent`, refused for change like OpportunityLineItem)
- Modify: `internal/layout/seed.go` (default layouts for Task, Event, Note), `internal/listviewseed/builtin.go` (Task "My Open Tasks": `IsClosed equals false`, scope Mine)
- Test: `internal/metadata/seed_activity_test.go`, `internal/platform/activity_catalog_test.go`

**Interfaces:**
- Produces:
  - `func IsActivityObject(name string) bool` — Task, Event.
  - `func NameTraversable(object, field string) bool` — true for
    `Task.WhoId`, `Task.WhatId`, `Event.WhoId`, `Event.WhatId`,
    `Note.ParentId`.
  - `var WhoTargets = []string{"Contact", "Lead"}`.
  - `func ActivityTarget(o Object) bool` — standard record objects Account,
    Opportunity, Campaign, Product2, Quote and every
    custom object; never setup, file, share or activity objects.
  - `func NoteParent(o Object) bool` — every record object that is not
    setup, file, share, Task, Event or Note.
  - Child relationships `Tasks`, `Events` on each What target and on
    Contact/Lead; `Notes` on each Note parent; delete behavior Cascade.
  - Prefixes 00T, 00U, 002.

- [ ] **Step 1: Write failing tests**
  - `TestActivityDescribe`: Task describe has every field the spec lists
    with the observed types, defaults (`Status` "Not Started", `Priority`
    "Normal", `ShowAs` "Busy"), unrestricted `Status`/`Priority`, `WhoId`
    `referenceTo` `[Contact Lead]`, relationship `Who`; Event and Note
    likewise; `AccountId` read-only.
  - `TestWhatTargetsIncludeCustomObject`: after creating `Widget__c`,
    `Task.WhatId.referenceTo` contains it and `Widget__c` describes a
    `Tasks` child relationship (Review Focus 3).
  - `TestActivitySharingFixed`: `SetDefaultAccess(…"Task","Private")` fails
    with "Task is controlled by its parent and is always ControlledByParent".
  - `TestActivityProfileGrants`: System Administrator and Standard User
    have CRUD on Task, Event, Note; Read Only has read only.
- [ ] **Step 2:** Run `go test ./internal/metadata ./internal/platform -run 'Activity|WhatTargets'`; expect FAIL.
- [ ] **Step 3:** Implement. `NameTraversable` fields keep `RelationshipName`
  (the `f.RelationshipName = nil` line in `seed_files.go` applies only to
  the file fields).
- [ ] **Step 4:** Run the tests plus `go test ./internal/metadata ./internal/layout ./internal/listviewseed`; fix catalog-enumerating tests' expected lists (searchable describe, access matrix, layout seed counts).
- [ ] **Step 5:** Commit `feat(metadata): add Task, Event and Note`.

### Task 3: Record access

**Files:**
- Create: `internal/soql/sharing_activity.go`
- Modify: `internal/soql/sharing.go` (dispatch to `activityClause` for Task, Event, Note, next to `fileClause`)
- Test: `internal/platform/activity_access_test.go`

**Interfaces:**
- Consumes: `metadata.IsActivityObject`, `sharer.anyParent`, `sharer.principals`.
- Produces: `func (s *sharer) activityClause(alias string, obj metadata.Object, level Level, depth int) string`.
  - Read: owner, OR `anyParent(WhoId)`, OR `anyParent(WhatId)`; Event with
    `is_private` true: owner only.
  - Edit/Delete: owner, OR `anyParent(WhatId, LevelEdit)`, OR (no What and
    `anyParent(WhoId, LevelEdit)`).
  - Note: `anyParent(ParentId, level)`; `is_private` true: owner only.
  - Users with View All / Modify All data bypass as everywhere else.

- [ ] **Step 1: Write failing tests** in `activity_access_test.go` with two
  Standard Users, A and B, Account OWD Private:
  - `TestTaskReadFollowsWhat`: B can't see A's task on A's private account;
    after sharing the account with B, B can.
  - `TestTaskReadFollowsWho`, `TestTaskEditNeedsWhatEdit`,
    `TestPrivateEventOwnerOnly`, `TestPrivateNoteOwnerOnly`,
    `TestOrphanTaskOwnerOnly` (no Who, no What).
- [ ] **Step 2:** Run `go test ./internal/platform -run 'Task|Event|Note|Orphan'`; expect FAIL.
- [ ] **Step 3:** Implement `activityClause`.
- [ ] **Step 4:** Run the tests and `go test ./internal/soql`; expect PASS.
- [ ] **Step 5:** Commit `feat(sharing): activity and note access follows their records`.

### Task 4: Task and Who/What writes

**Files:**
- Create: `internal/records/activity.go` (shared Who/What rules, `AccountId` derivation, Task hook)
- Modify: `internal/records/hooks.go` (register Task)
- Modify: `internal/records/hooks_registration_test.go`
- Test: `internal/platform/activity_rules_test.go`

**Interfaces:**
- Produces:
  - `func checkWhoWhat(p Principal, object string, who, what string) error`
    returning `*APIError` values exactly as observed:
    `FIELD_INTEGRITY_EXCEPTION` "field integrity exception: WhoId, WhatId
    (cannot specify whatID with lead whoID: 1)" fields `[WhoId WhatId]`;
    "Related To ID: id value of incorrect type: <id as sent>" field
    `WhatId`; "Name ID: id value of incorrect type: <id as sent>" field
    `WhoId`.
  - `func deriveAccountID(ctx context.Context, db database, who, what string) (string, error)`:
    What is an Account → that id; What has an `AccountId` field (Opportunity,
    Contact-like custom fields excluded) → its value; else Who is a Contact
    → its `AccountId`; else "".
  - Task Before: sets `AccountId`, `IsClosed` (Status == "Completed"),
    `CompletedDateTime` (now on the write that closes, cleared on reopen,
    unchanged otherwise), `IsHighPriority` (Priority == "High"),
    `TaskSubtype` default "Task", `WhoCount`/`WhatCount` 0 or 1;
    `IsRecurrence` true → `FIELD_INTEGRITY_EXCEPTION` "Recurring activities
    aren't supported yet." field `IsRecurrence` (skipped in load mode).
  - `Load: LoadSkip` (`load_mode.go`): derived values and recurrence come
    from the source row; the hook only fills what the source omits.

- [ ] **Step 1: Write failing tests**, one per rule, against the record
  service: `TestTaskLeadWithWhatRefused`, `TestTaskWhatWrongType`,
  `TestTaskWhoWrongType`, `TestTaskMissingWhatRecord` (deleted account id
  → the existing missing-lookup error, Review Focus 1),
  `TestTaskFifteenCharIDs` (Review Focus 2), `TestTaskAccountFromWhatOpp`,
  `TestTaskAccountWhatBeatsWho`, `TestTaskAccountFromWhoContact`,
  `TestTaskLeadNoAccount`, `TestTaskCompletedSetsClosed`,
  `TestTaskReopenClearsCompleted`, `TestTaskUnknownStatusOpen`,
  `TestTaskNoSubjectAccepted`, `TestTaskRecurrenceRefused`,
  `TestTaskLoadKeepsRecurrence`, `TestTaskBulkMixedRows` (a bulk insert
  where one row has lead+what: that row fails with the observed code, the
  others commit).
- [ ] **Step 2:** Run `go test ./internal/platform -run 'TestTask'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests, `go test ./internal/records`; expect PASS.
- [ ] **Step 5:** Commit `feat(records): task rules and Who/What checks`.

### Task 5: Event times

**Files:**
- Create: `internal/records/event_times.go`
- Modify: `internal/records/hooks.go` (register Event, reusing `checkWhoWhat` and `deriveAccountID`)
- Test: `internal/records/event_times_test.go` (pure), `internal/platform/event_rules_test.go`

**Interfaces:**
- Produces: `func normalizeEventTimes(in eventTimes, zone *time.Location) (eventTimes, error)`
  where `eventTimes` holds `Start, End *time.Time; Duration *int; AllDay bool; ActivityDate *civil date; ActivityDateTime *time.Time`.
  - No start (neither `StartDateTime` nor `ActivityDateTime`) and not
    all-day → two `REQUIRED_FIELD_MISSING` errors, "Required fields are
    missing: [DurationInMinutes]" and "Required fields are missing:
    [ActivityDateTime]"; start but no duration and no end → the
    `[DurationInMinutes]` one only.
  - start + duration → end; start + end → duration; all three disagreeing →
    `INVALID_FIELD_FOR_INSERT_UPDATE` "Duration and EndDateTime must
    match." field `DurationInMinutes`.
  - end before start → `FIELD_INTEGRITY_EXCEPTION` "Event duration cannot
    be negative" field `EndDateTime`; over 14 days (20160 minutes) →
    `FIELD_INTEGRITY_EXCEPTION` "An event can't last longer than 14
    days." field `EndDateTime`.
  - all-day: start = `ActivityDate` 00:00Z, duration default 1440 and a
    multiple of 1440, end = start + duration, `ActivityDateTime` null.
  - `ActivityDate` = start's date in `zone` (not all-day); `EndDate` = end's
    UTC date; `ActivityDateTime` = start.
  - `zone` is the writing user's `TimeZoneSidKey`, read from the user row
    in the hook (the Principal doesn't carry it), UTC if unknown.

- [ ] **Step 1: Write failing table tests** in `event_times_test.go` for
  every bullet, including the observed LA case: start
  `2027-01-05T02:30Z`, 60 min, zone America/Los_Angeles → `ActivityDate`
  2027-01-04, `EndDate` 2027-01-05; and the two-day all-day case
  (2880 min, `EndDate` next day).
- [ ] **Step 2:** Run `go test ./internal/records -run EventTimes`; expect FAIL.
- [ ] **Step 3:** Implement, then the Event hook (Who/What, AccountId,
  recurrence refusal on `IsRecurrence`, `EventSubtype` "Event", `ShowAs`
  default).
- [ ] **Step 4:** `TestEventRules` in platform: create through the service
  with a user in America/Los_Angeles, assert stored values; run both
  packages; expect PASS.
- [ ] **Step 5:** Commit `feat(records): event time rules`.

### Task 6: Notes

**Files:**
- Create: `internal/records/note.go`
- Modify: `internal/records/hooks.go`
- Test: `internal/platform/note_rules_test.go`

- [ ] **Step 1: Failing tests:** `TestNoteNeedsTitle` (`REQUIRED_FIELD_MISSING`
  "Required fields are missing: [Title]"), `TestNoteParentAnyRecord`
  (Account, Opportunity, custom object), `TestNoteParentSetupRefused`
  (a User id → "id value of incorrect type"), `TestNoteOwnerDefaults`.
- [ ] **Step 2:** Run; expect FAIL.
- [ ] **Step 3:** Implement (most rules come from the catalog; the hook only
  checks the parent's type against `NoteParent`).
- [ ] **Step 4:** Run; expect PASS.
- [ ] **Step 5:** Commit `feat(records): classic notes`.

### Task 7: Cascades and propagation

**Files:**
- Modify: `internal/records/bin_cascade.go` (`"Task": insideSet, "Event": insideSet, "Note": insideSet`)
- Create: `internal/records/activity_sync.go`
- Modify: `internal/records/hooks.go` (Contact and Opportunity After: when `AccountId` changed, call `syncActivityAccounts`), `internal/records/undelete_hooks.go` (restored tasks/events recompute `AccountId`)
- Modify: `internal/records/lead_convert.go` (call `moveLeadActivities` in the conversion transaction)
- Test: `internal/platform/activity_cascade_test.go`, `internal/platform/lead_convert_activities_test.go`

**Interfaces:**
- Produces:
  - `func syncActivityAccounts(ctx context.Context, db database, p Principal, recordID string) error`
    — rewrites `account_id` of tasks and events whose `who_id` or `what_id`
    is `recordID`, using `deriveAccountID`, as a system write (no access
    check, no LastModified change on the activities).
  - `func moveLeadActivities(ctx context.Context, db database, p Principal, leadID, contactID, opportunityID, accountID string) error`
    — tasks/events: `who_id` = contact, `what_id` = opportunity or null,
    `account_id` = account; notes: `parent_id` = contact.

- [ ] **Step 1: Failing tests:** `TestDeleteWhatBinsActivities`,
  `TestDeleteWhoBinsActivitiesEvenWithWhat`, `TestUndeleteRestoresActivities`,
  `TestDeleteContactBinsOthersTasks` (Review Focus 5),
  `TestContactMoveMovesTaskAccount`, `TestOpportunityMoveMovesTaskAccount`,
  `TestConvertMovesActivities` (with opportunity), `TestConvertNoOppLeavesWhatNull`,
  `TestConvertMovesNotes`.
- [ ] **Step 2:** Run `go test ./internal/platform -run 'Delete.*Activities|Undelete.*Activities|Move.*Account|Convert'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run, plus the existing lead conversion and bin tests; expect PASS.
- [ ] **Step 5:** Commit `feat(records): activities follow deletes, moves and conversion`.

### Task 8: Polymorphic traversal in SOQL

**Files:**
- Create: `internal/soql/poly.go`
- Modify: `internal/soql/bind_resolve.go` (`resolveRel`: a `NameTraversable` field resolves to the synthetic Name object)
- Modify: `internal/soql/compile.go` (`ensureJoin`: a step whose object is the Name object uses `polySource` and skips `shareAnd`)
- Modify: `internal/metadata` (synthetic `NameObject(targets []string) Object`, not in the catalog, not queryable)
- Test: `internal/soql/poly_test.go` (compile), `internal/platform/activity_soql_test.go`

**Interfaces:**
- Produces:
  - `func metadata.NameObject(via Field) Object` — Name `Name`, fields `Id`,
    `Name`, `Type`, and for Who also `FirstName`, `LastName`, `Email`,
    `Phone`, `Title`; `Type` is a picklist of the targets.
  - `func (c *compiler) polySource(via metadata.Field) string` — a derived
    table `(SELECT tenant_id, id, <name> AS name, '<Object>' AS type, … FROM <table> t WHERE <sharing clause for t at LevelRead> UNION ALL …)`
    over the targets the caller can read; columns a target lacks are NULL.
    Join condition is `alias.tenant_id = root.tenant_id AND alias.id = prev.<col>`.
  - Any other field after `Who.`/`What.`/`Parent.`, or a further hop:
    `INVALID_FIELD`.

- [ ] **Step 1: Failing tests:**
  - compile: `TestPolyJoinOneBranchPerReadableTarget`,
    `TestPolyUnknownFieldInvalid` (`What.StageName`),
    `TestPolyTwoHopsInvalid` (`What.Owner.Name`),
    `TestNonPolyLookupUnchanged` (`Owner.Name` SQL byte-identical to before).
  - platform: `TestWhoWhatNameAndType` (values from the spec's probe),
    `TestWhereWhatType`, `TestWhereWhoName`, `TestGroupByWhatName`,
    `TestOrderByWhatName`, `TestWhatNameHiddenWithoutAccess` and
    `TestWhereWhatNameNoLeak` (Review Focus 4),
    `TestWhatNameCustomObject` (Review Focus 3),
    `TestNoteParentName`, `TestTypeofStillRefused`.
- [ ] **Step 2:** Run `go test ./internal/soql ./internal/platform -run 'Poly|WhoWhat|WhatName|WhereWh|ByWhatName|NoteParentName|Typeof'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run, plus `go test ./internal/soql ./internal/reports`; expect PASS.
- [ ] **Step 5:** Commit `feat(soql): Who, What and Parent name traversal`.

### Task 9: API description

**Files:**
- Modify: `api/candidate-openapi.yaml`, `compat/clients/node/test/candidate-openapi-inventory.ts`
- Test: `compat/clients/node/test/candidate-openapi-activities.test.ts`

- [ ] **Step 1:** Failing test: the document describes Task, Event and Note
  sObject operations with `x-source` naming
  `docs/compat/plan-40-activities-notes.md`.
- [ ] **Step 2:** `npm test -- candidate-openapi-activities` in `compat/clients/node`; expect FAIL.
- [ ] **Step 3:** Add the entries the way Plan 41 added Campaign's.
- [ ] **Step 4:** Run the node tests and typecheck; expect PASS.
- [ ] **Step 5:** Commit `feat(api): describe Task, Event and Note`.

### Task 10: Web app

**Files:**
- Create: `web/src/records/ActivityLists.vue`, `web/src/records/activity-state.ts`, `web/src/records/PolyLookupInput.vue`
- Modify: `web/src/records/RecordView.vue` (show `ActivityLists` on Account, Contact, Lead, Opportunity, Campaign), `web/src/records/FieldInput.vue` (polymorphic reference → `PolyLookupInput`), `web/src/records/FieldValue.vue` (Who/What show the name), `web/src/records/notes-state.ts` (classic notes, kind `classic`), `web/src/records/NotesAttachmentsList.vue`, the i18n catalogs
- Test: `web/test/activity-state.test.ts`, `web/test/notes-attachments.test.ts`

**Interfaces:**
- Produces: `loadActivities(object: string, id: string, query?): Promise<{ open: ActivityRow[]; history: ActivityRow[] }>`
  with `ActivityRow = { id; kind: 'task' | 'event'; subject; who; what; date; status; owner; path }`.
  Open: tasks `IsClosed = false`, events `EndDateTime >= now`; history: the
  rest. Filter on `WhatId`, on `WhoId` for Contact/Lead, and for Account
  also `AccountId`. Open sorted by date ascending (nulls last), history
  descending.
  `newActivityDefaults(kind: 'task' | 'call' | 'event', object, id, today: string)`:
  call → `Status` Completed, `TaskSubtype` Call, `ActivityDate` today in
  the user's zone; Who prefilled for Contact/Lead, What otherwise.

- [ ] **Step 1: Failing tests** in `activity-state.test.ts`: split and sort,
  Account includes `AccountId` matches, call defaults, Lead page sets Who
  only; in `notes-attachments.test.ts`: classic notes listed with title,
  owner, date.
- [ ] **Step 2:** `npm test -- activity-state notes-attachments` in `web/`; expect FAIL.
- [ ] **Step 3:** Implement; buttons open the existing record form in a
  modal per `docs/ui-ux.md`.
- [ ] **Step 4:** `npm test`, `npm run typecheck`, `npm run build`; expect PASS.
- [ ] **Step 5:** Commit `feat(web): activities on record pages`.

### Task 11: Black-box acceptance (runs in CI only)

**Files:**
- Create: `compat/clients/node/src/candidate-activities.ts` (`activityFlows`), `web/test/activities.spec.ts`
- Modify: `compat/clients/node/src/candidate-oauth-worker.ts`, `candidate-acceptance-run.ts`, `candidate-acceptance-contract.ts` (+ its test), `web/playwright.config.ts` (`testMatch` gains `activities.spec.ts`), `internal/acceptance` coverage partition if it lists suites

- [ ] **Step 1:** `activityFlows`: JSforce creates a task, event and note;
  queries `Who.Name, What.Name, What.Type`; hits each observed error;
  closes a task; deletes the account and finds the task in the bin.
  Playwright: from an Account page, Log a Call and New Event, then see
  them under Activity History and Open Activities.
- [ ] **Step 2:** Node and web typecheck and unit tests pass (the contract
  test lists the new flow); do not run the suites locally.
- [ ] **Step 3:** Commit `test(acceptance): activities and notes`.

### Task 12: Documentation and handoffs

**Files:**
- Modify: `docs/compat/plan-40-activities-notes.md` (evidence links per row), compat page rows, roadmap implementation record, `docs/paths/README.md` and `docs/paths/plan-40-activities-notes.md`, the Plan 45 compat record (classic `Note` loads now), `openspec/changes/plan-40-activities-notes/tasks.md`

- [ ] **Step 1:** Update all of them; `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`, `openspec validate plan-40-activities-notes`.
- [ ] **Step 2:** Commit `docs: record Plan 40`.
- [ ] **Step 3:** Final whole-branch review, then push branch
  `plan-40-activities-notes` (never `main`) for CI.

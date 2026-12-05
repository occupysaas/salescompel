# Plan 43 — Basic reports and dashboards Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Tabular and summary reports on one object with parent fields,
dashboards of metric, table and bar chart components, all running as the
viewer, with private and public folders, a localized web UI and an E2E
check that totals per role match the records each role can see.

**Architecture:**
- **Definitions, not SOQL.** Reports and dashboards are rows in
  `sc_ui.reports` and `sc_ui.dashboards`. A new `internal/reports` package
  validates definitions, turns them into SOQL text, parses it, and runs it
  through `soql.RunAST` as the caller. Totals come from one aggregate
  query, rolled up in Go with exact decimals; detail rows from one record
  query capped at 2,000.
- **Folders and permissions.** Two fixed folders (Private, Public) per
  kind, five Salesforce-named permissions, checked in `internal/reports`
  and `internal/dashboards`.
- **Break rules.** New repair hooks in `metadata.DeleteField` and
  `metadata.DeleteObject` keep definitions honest.
- **API and UI.** Candidate-only HTTP routes, and an Analytics area in the
  web app with a builder, run view, dashboard view and editor (plain SVG
  bars).

**Tech Stack:** Go 1.25, PostgreSQL 17 with RLS, pgx v5, Vue 3 /
TypeScript / Vite / Pinia, vue-i18n, Playwright, JSforce.

**Spec:** `docs/superpowers/specs/2026-12-03-plan-43-reports-dashboards-design.md`
(approved 2026-12-03). Brief: `docs/paths/plan-43-reports-dashboards.md`.
Issue #33.

## Global Constraints

- **Migrations.** Forward-only, with an upgrade test. The number is taken
  at merge time; `00NN` means the next free number, `0014` today. Add the
  manifest entry in `internal/migration/migrate.go` like entry 13.
- **RLS.** Every new table has RLS forced and a tenant policy, and is
  granted to `salescompel_records`, like `sc_ui.list_views` (migration
  0012).
- **File size.** No source file over 500 lines
  (`sh scripts/check-file-size.sh`). `internal/platform/http.go` and
  `internal/metadata/admin.go` are long: new logic goes in new files,
  existing files get one-line calls.
- **DCO.** Every commit uses `git commit -s`. The trailer block holds
  `Refs #33` above `Signed-off-by`.
- **OpenAPI.** Every new path goes in `api/candidate-openapi.yaml` with
  `x-source: candidate`, and is covered by traffic validation.
- **Localization.** UI strings go in every catalog in `locales/messages/`
  (`en_US`, `de`, `fr`, `pt_BR`, `iw`). Field and object labels come from
  describe. Report and dashboard names are user text, not translated.
- **Security.**
  - Every report and dashboard run loads records only through
    `soql.RunAST` as the viewer. No SQL against record tables in
    `internal/reports` or `internal/dashboards`.
  - Results are never cached or stored.
  - Error messages name column labels, never record values or filter
    values.
- **Limits (spec):** columns 1–30; filters 0–10 (ANDed); groupings 1–2
  (Summary only); measures 0–5; field paths up to two lookup hops; detail
  rows `LIMIT 2000` (builder preview 20); dashboard components 1–12 in a
  3-column grid; Table components top 10, BarChart top 20.
- **Measures.** `SUM`, `AVG`, `MIN`, `MAX` follow `checkAggKind`
  (`internal/soql/bind_select.go`). Record count is always present.
  Averages are recomputed as `sum / count of non-null`, never averaged.
  Roll-up arithmetic uses exact decimals (`math/big`), never `float64`.
- **Date granularity.** `Day` (`DAY_ONLY`), `Month`, `Quarter`, `Year`
  through the engine's calendar functions, in UTC (inherited; a gap).
- **Permissions (API names):** `PermissionsRunReports`,
  `PermissionsCreateCustomizeReports`,
  `PermissionsCreateCustomizeDashboards`,
  `PermissionsManageReportsInPubFolders`,
  `PermissionsManageDashbdsInPubFolders`. Defaults: System Administrator
  all five; Standard User `RunReports` and `CreateCustomizeReports` (observed in Task 1, D43-02); Read Only `RunReports` only;
  Minimum Access none; custom permission sets all off.
- **ID prefixes.** Reports `00O`, dashboards `01Z`.
- **Acceptance runs in CI only.** Tasks run focused checks: Go tests for
  touched packages, `go vet ./...`, `gofmt -l .`, `npm --prefix web run
  typecheck && npm --prefix web run build`, web unit tests, `npm --prefix
  compat/clients/node run check`, file size and DCO. Never run
  `scripts/check-candidate-acceptance.sh` or Playwright locally. Never
  start background or detached processes.
- **Clean room.** Wire details the spec leaves to Task 1 come from
  `docs/compat/plan-43-reports-dashboards.md`, never from memory. Never
  publish trial record IDs, org IDs or instance names.

## Review Focus

1. **A parent the viewer can't see.** An Opportunity the viewer can read
   whose Account is hidden by sharing still counts in totals; its
   `Account.*` values are blank and it lands in the `(blank)` group.
   Test in Task 4 (`TestReportHiddenParentCountsAsBlank`).
2. **Money adds up exactly.** Summing 10,000 currency values like
   `0.10` gives exactly `1000.00`; an average of 1, 2 and 2 is
   `1.666…` rounded only for display. Test in Task 4
   (`TestRollupExactDecimals`).
3. **Nothing visible.** A viewer who sees zero matching records gets count
   0, sums 0, averages/min/max null, no groups, and the dashboard shows
   "0" or "—", never an error or `NaN`. Tests in Task 4
   (`TestReportNoVisibleRecords`) and Task 10 (`dashboard-format.test.ts`).
4. **Editing a report you can't fully read.** A Standard User with the
   public-folder permission opens a public report whose filter uses a
   field they can't read: the builder shows the filter as "(hidden
   field)", saving keeps it unchanged, and running fails with the column
   label. Tests in Task 5 (`TestReportUpdateKeepsHiddenParts`) and Task 9.
5. **Date group edges.** A record at `2026-12-31T23:30:00Z` groups into
   December 2026 / Q4 2026 / 2026 (UTC), and null dates go to `(blank)`,
   sorted last in both directions. Test in Task 4
   (`TestReportDateGroupingEdges`).

---

### Task 1: Observation and compatibility record

**Files:**
- Create: `docs/compat/plan-43-reports-dashboards.md`
- Create: `openspec/changes/plan-43-reports-dashboards/{proposal.md,design.md,tasks.md,specs/reports/spec.md}`
  (same layout as `openspec/changes/plan-42-list-views-search/`)

**Interfaces:**
- Produces the D43 record later tasks read from:
  - **D43-01 Builder limits.** Columns, filters, groupings observed in the
    Lightning report builder.
  - **D43-02 Default permissions.** The five permissions on Standard User,
    Read Only and Minimum Access.
  - **D43-03 Hidden field.** What a user sees when a report filters,
    groups or shows a field they can't read.
  - **D43-04 Private report on a dashboard.** What a dashboard component
    shows when the viewer can't open its report.
  - **D43-05 Date group labels.** Labels for Day, Month, Quarter, Year
    groups and the blank group.
  - **D43-06 Changelog.** Release notes since 2026-12-03 for reports and
    dashboards.
- Each row marked `observed`, `documented` or `assumed`. A difference
  from the spec's defaults is recorded as a gap (spec call 5), not a
  plan change.

- [ ] **Step 1:** The controller runs the probes in the trial org under
  `CLEAN_ROOM.md` with the admin and restricted aliases, creating and then
  deleting its own test reports. Unobservable rows become `documented`
  with the docs URL, or a gap. Never blocks the plan.
- [ ] **Step 2:** Write the compat page: decisions, D43 tables, gaps
  (G43-xx: Reports API, SOQL on Report/Dashboard, UTC dates and calendar
  quarters, Owner paths needing User read, multi-currency, export,
  scheduling, every spec non-goal) and sources.
- [ ] **Step 3:** Write the OpenSpec change with requirements numbered
  `rpt-NN` (reports), `dsh-NN` (dashboards) and `fld-NN` (folders and
  permissions). Later tests cite them in `// spec:` comments.
- [ ] **Step 4:** Commit:
  `docs: Plan 43 observation record and OpenSpec change`.

### Task 2: Storage, permissions and migration

**Files:**
- Create: `internal/migration/migrations/00NN_reports_dashboards.sql`
- Modify: `internal/migration/migrate.go` (manifest entry, "reports and dashboards")
- Modify: `internal/metadata/seed_setup.go` (`systemPermissionFields`), `internal/metadata/seed.go` (profile defaults)
- Modify: `internal/policy/permissions.go`, `internal/policy/load.go`
- Test: `internal/migration/reports_dashboards_test.go`, `internal/policy/permissions_test.go`

**Interfaces:**
- Produces tables, all `(tenant_id, …)`-keyed with RLS forced:
  - `sc_ui.reports(tenant_id, id varchar(18) CHECK 00O, developer_name,
    label, description, object_id, format CHECK IN ('Tabular','Summary'),
    definition jsonb, folder CHECK IN ('Private','Public'), owner_user_id,
    created_by_id, created_date, last_modified_by_id, last_modified_date,
    last_run_date NULL)`; PK `(tenant_id,id)`, unique
    `(tenant_id, developer_name)`.
  - `sc_ui.dashboards(tenant_id, id CHECK 01Z, developer_name, label,
    description, components jsonb, folder, owner_user_id, audit columns)`;
    same keys.
  - `sc_ui.dashboard_reports(tenant_id, dashboard_id, report_id, PRIMARY
    KEY(tenant_id, dashboard_id, report_id))`, index on
    `(tenant_id, report_id)`. No FK to reports (deletion leaves
    placeholders, spec).
  - `sc_ui.report_objects(tenant_id, report_id, object_id, PRIMARY
    KEY(tenant_id, report_id, object_id))`, index on
    `(tenant_id, object_id)`.
- Produces five boolean permission-set columns (`permissions_run_reports`,
  `permissions_create_customize_reports`,
  `permissions_create_customize_dashboards`,
  `permissions_manage_reports_in_pub_folders`,
  `permissions_manage_dashbds_in_pub_folders`), `NOT NULL DEFAULT false`,
  described with the Global Constraints API names, backfilled with the
  Global Constraints defaults by profile name, like 0012's
  `ManagePublicListViews`.
- Produces `policy.SystemPerms` fields `RunReports`,
  `CreateCustomizeReports`, `CreateCustomizeDashboards`,
  `ManageReportsInPubFolders`, `ManageDashbdsInPubFolders`, unioned like
  `ManagePublicListViews`.

- [ ] **Step 1: Write the failing tests:**
  - `TestReportsDashboardsUpgrade`: migrate to 13, create a tenant with a
    custom permission set, migrate to 14. Assert the four tables exist
    with RLS forced, another tenant's rows are invisible under the records
    role, and the five columns per profile equal the defaults table
    (custom set all false).
  - `TestReportPermissionsUnion`: a permission set granting each of the
    five carries through `Union(...).System()`.
- [ ] **Step 2:** Run `go test ./internal/migration/ ./internal/policy/ -run 'ReportsDashboards|ReportPermissions'`. Expected: FAIL.
- [ ] **Step 3:** Implement migration, manifest entry, seed defaults and
  policy fields.
- [ ] **Step 4:** Run the same tests and `go test -p 1 ./internal/...`
  with the `TEST_*_URL` values as in `.github/workflows/platform.yml`.
  Expected: PASS.
- [ ] **Step 5:** Commit:
  `feat: report and dashboard storage and permissions`.

### Task 3: Report definitions, field paths and validation

**Files:**
- Create: `internal/reports/definition.go` (types), `internal/reports/paths.go`, `internal/reports/validate.go`
- Modify: `internal/listviews/filter.go` (export per-filter rules usable with a resolved field)
- Test: `internal/reports/validate_test.go`, `internal/reports/paths_test.go`

**Interfaces:**
- Produces:
  ```go
  type Format string // "Tabular" | "Summary"
  type Grouping struct{ Path, Order, DateGranularity string } // Order ASC|DESC; granularity Day|Month|Quarter|Year|""
  type Measure struct{ Function, Path string }              // SUM|AVG|MIN|MAX
  type Definition struct {
      Object string; Format Format; Columns []string
      Filters []listviews.Filter // Field holds a path
      Scope string               // Everything|Mine
      Groupings []Grouping; Measures []Measure
      SortPath, SortDirection string; ShowDetails bool
  }
  type Hop struct{ Object metadata.Object; Field metadata.Field } // reference followed
  type Path struct{ Raw string; Hops []Hop; Field metadata.Field; Object metadata.Object; SOQL string }
  func ResolvePath(snap metadata.Snapshot, base metadata.Object, raw string) (Path, error)
  func Validate(snap metadata.Snapshot, d Definition) ([]Path, error) // every distinct path, for report_objects
  func (d Definition) ObjectIDs(paths []Path) []string
  ```
- From `internal/listviews`: `ValidFilter(f metadata.Field, op, value string) bool`
  and `FilterSOQL(fieldSOQL string, f metadata.Field, filter Filter) (string, error)`,
  refactored out of the existing `validOperation`/`validValue`/`filterSQL`
  so list views and reports share them. List view behavior is unchanged.
- Errors are `contract.Invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid report <part>")`,
  mirroring list views.

- [ ] **Step 1: Write the failing tests:**
  - `TestResolvePath`: `Name`, `Account.Industry`, `Account.Owner.Name`
    resolve with the right hops and SOQL text; three hops, an unknown
    field, a non-reference hop, and a polymorphic reference other than
    Owner are refused.
  - `TestValidateDefinition` table: each limit at and one past its bound
    (columns 30/31, filters 10/11, groupings 2/3, measures 5/6); groupings
    or `ShowDetails` on Tabular refused; Summary with no grouping refused;
    `SUM` on a text field refused, `MIN` on a date accepted; granularity
    on a non-date refused and missing on a date defaulted to `Day`;
    address and location columns refused; `Mine` on an object with no
    owner refused; setup objects refused as base.
  - `TestListViewFiltersUnchanged`: the existing list view filter tests
    still pass (run `go test ./internal/listviews/`).
- [ ] **Step 2:** Run `go test ./internal/reports/ ./internal/listviews/`. Expected: FAIL (package missing).
- [ ] **Step 3:** Implement. Validation checks the catalog only, never the
  saving user's access (spec).
- [ ] **Step 4:** Run the same. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: report definitions and field paths`.

### Task 4: Running reports

**Files:**
- Create: `internal/reports/access.go`, `internal/reports/soql.go`, `internal/reports/rollup.go`, `internal/reports/run.go`
- Create: `internal/platform/report_run_test.go`, `internal/platform/report_perf_test.go`
- Modify: `compat/clients/node/src/candidate-acceptance-database.ts` and its test (perf run includes the report test)
- Test: `internal/reports/rollup_test.go`, `internal/reports/soql_test.go`

**Interfaces:**
- Consumes Task 3's `Definition`, `Path`, `Validate`.
- Produces:
  ```go
  type Column struct{ Path, Label, Type string }
  type Totals struct{ Count int64; Measures []*string } // decimal strings; nil = null
  type Group struct {
      Key, Label []string // one per level so far; "" key + "(blank)" label for null
      Totals; Groups []Group; Rows [][]any
  }
  type Result struct {
      Columns []Column; HiddenColumns []string; Groupings []Grouping
      Groups []Group; Total Totals; Rows [][]any; Truncated bool
  }
  type RunOptions struct{ DetailLimit int } // 2000 by default, 20 for preview
  func Run(ctx context.Context, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, d Definition, opt RunOptions) (Result, error)
  ```
- Access errors: `contract.Problem(403, "INSUFFICIENT_ACCESS", "You can't use the column <label> in this report")`.
- Missing field (definition references a deleted path):
  `contract.Invalid("INVALID_FIELD", "The column <label or path> is no longer available. Edit the report to remove it.")`.

- [ ] **Step 1: Write the failing unit tests:**
  - `TestTotalsSOQL`: a Summary definition with groupings `StageName`
    and `CloseDate` (Month) and measures `SUM(Amount)`, `AVG(Amount)`
    produces one aggregate SOQL selecting `COUNT(Id)`, `SUM(Amount)`,
    `COUNT(Amount)`, grouped by `StageName, CALENDAR_YEAR(CloseDate),
    CALENDAR_MONTH(CloseDate)`, with the filters ANDed and `OwnerId =
    <user>` for `Mine`. Tabular has no GROUP BY. Filter values are
    escaped literals (reuse `listviews.FilterSOQL`).
  - `TestDetailSOQL`: columns plus grouping paths, ordered by groupings
    (with their direction, nulls last) then the sort, `LIMIT` =
    `DetailLimit + 1` to detect truncation.
  - `TestRollupExactDecimals` (Review Focus 2), `TestRollupAverage`
    (sum/count of non-null; count 0 → nil), `TestRollupMinMax` across
    groups, `TestRollupBlankGroupLast` for ASC and DESC.
- [ ] **Step 2: Write the failing platform tests** in
  `internal/platform/report_run_test.go`, each comparing `reports.Run`
  totals to a direct `soql.RunAST` aggregate as the same user:
  - `TestReportTotalsMatchVisibleRecords`: Opportunity Private default,
    two role users and an admin; per user, the "pipeline by stage" report
    (count and `SUM(Amount)`) equals that user's SOQL aggregate.
  - `TestReportHiddenParentCountsAsBlank` (Review Focus 1).
  - `TestReportNoVisibleRecords` (Review Focus 3).
  - `TestReportDateGroupingEdges` (Review Focus 5).
  - `TestReportFieldAccess`: unreadable column dropped and listed in
    `HiddenColumns`; unreadable filter, grouping, measure or sort path
    → `INSUFFICIENT_ACCESS` naming the label, message containing no
    record value; `Owner.Name` grouping fails for a user without User
    read and works for one with API Enabled.
  - `TestReportTruncation`: 2,001 matching rows → 2,000 rows,
    `Truncated` true, totals count 2,001.
  - `TestReportGroupLimit`: more groups than the engine's group limit →
    `QUERY_TOO_COMPLICATED`.
- [ ] **Step 3:** Run `go test ./internal/reports/` and `go test -p 1 -run 'TestReport' ./internal/platform/`. Expected: FAIL.
- [ ] **Step 4:** Implement: access check first (object read per hop, FLS
  per field, via the same `policy.Permissions` calls the binder uses);
  build SOQL text; parse with the existing parser; run both queries in
  the caller's transaction via `RunAST`; convert aggregate values to
  `big.Rat` from their exact string form (if `RunAST` returns `float64`
  for SUM/AVG of currency, stop and report it rather than rounding);
  roll up; map picklist values to labels and references to `<path>.Name`
  plus Id.
- [ ] **Step 5: Performance test** `TestReportPerformance` in
  `report_perf_test.go`, gated like `TestSearchPerformance` (skips under
  race, runs with `SEARCH_PERF=1`): 50,000 Opportunities, a role hierarchy
  with a Private Opportunity default and one sharing rule, run as a
  Standard User; Summary with two groupings, two measures and
  `ShowDetails`; 20 runs; log `p95=` and require p95 < 1 s. Change
  `runDatabaseTests` so the non-race run uses
  `-run '^(TestSearchPerformance|TestReportPerformance)$'` and the race
  skip of `TestReportPerformance` is renamed `TestReportPerformance/race`
  like the search one; update the coverage contract and its unit test.
- [ ] **Step 6:** Run the Step 3 commands,
  `SEARCH_PERF=1 go test -p 1 -count=1 -run '^TestReportPerformance$' ./internal/platform/`
  (record p95 in the report), and `npm --prefix compat/clients/node run check`.
  Expected: PASS.
- [ ] **Step 7:** Commit: `feat: run reports as the viewer with exact totals`.

### Task 5: Report store, folders and break rules

**Files:**
- Create: `internal/reports/store.go`, `internal/reports/folders.go`, `internal/reports/repair.go`
- Modify: `internal/metadata/admin.go` (one-line hook calls in `DeleteField` and `DeleteObject`)
- Test: `internal/reports/folders_test.go`, `internal/platform/report_store_test.go`, `internal/platform/report_repair_test.go`

**Interfaces:**
- Produces:
  ```go
  type Report struct {
      ID, DeveloperName, Label, Description, Folder, OwnerID string
      OwnedByMe, CanEdit bool; Definition Definition
      LastModifiedDate time.Time; LastRunDate *time.Time
  }
  func List(ctx, db pgx.Tx, p policy.Principal, folder, q string) ([]Report, error) // folder All|Private|Public
  func Get(ctx, db pgx.Tx, p policy.Principal, snap metadata.Snapshot, id string) (Report, error)
  func Create(ctx, db pgx.Tx, p policy.Principal, snap metadata.Snapshot, r Report) (string, error)
  func Update(ctx, db pgx.Tx, p policy.Principal, snap metadata.Snapshot, id string, r Report) error
  func Delete(ctx, db pgx.Tx, p policy.Principal, id string) error
  func MarkRun(ctx, db pgx.Tx, p policy.Principal, id string) error
  func RepairField(ctx, db pgx.Tx, tenant string, object metadata.Object, field string) error
  func RepairObject(ctx, db pgx.Tx, tenant string, object metadata.Object) error
  ```
  Use the existing principal type the list view store takes (`p.Tenant`,
  `p.User`, `p.Perms`).
- Folder rules (spec "Folders and who can do what"):
  - view: `RunReports` and (owner or Public);
  - create/edit/delete Private: `CreateCustomizeReports`, own only;
  - anything touching Public (create, edit, delete, move in or out):
    `CreateCustomizeReports` and `ManageReportsInPubFolders`; any owner;
  - administrators get no access to others' Private items;
  - unknown or invisible ID → `NOT_FOUND`; visible but not editable →
    `INSUFFICIENT_ACCESS`.
- `Update` merges back filter, grouping, measure, sort and column paths
  the caller can't read, exactly as stored (Review Focus 4).
- `Create`/`Update` keep `report_objects` in step with `Validate`'s
  paths.
- Repair: `RepairField` finds reports through `report_objects` whose
  paths end in that field, removes it from `columns` only;
  `RepairObject` deletes reports based on the object (and their
  `report_objects` rows) and leaves reports reaching it through a path.

- [ ] **Step 1: Write the failing tests:**
  - `TestReportFolderMatrix` (unit, table over the five permissions ×
    owner/other × Private/Public × view/create/edit/delete/move).
  - `TestReportStoreTenantIsolation`, `TestReportStoreNotFoundVsDenied`.
  - `TestReportUpdateKeepsHiddenParts` (Review Focus 4).
  - `TestReportRepairField`: deleting `Account.Custom__c` removes it from
    columns of an Opportunity report using `Account.Custom__c`, keeps a
    filter on it, and the next run fails with `INVALID_FIELD` naming it.
  - `TestReportRepairObject`: deleting a custom object deletes reports
    based on it, keeps reports that reach it through a path (runs fail),
    in the same transaction as the object deletion.
  - `TestReportDeleteUsedByDashboard` is in Task 6.
- [ ] **Step 2:** Run `go test ./internal/reports/` and `go test -p 1 -run 'TestReport(Store|Folder|Update|Repair)' ./internal/platform/`. Expected: FAIL.
- [ ] **Step 3:** Implement, with the hooks as single calls next to
  `repairListViews` in `DeleteField` and at the start of `DeleteObject`'s
  transaction.
- [ ] **Step 4:** Run the same plus `go test -p 1 ./internal/metadata/`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: report store, folders and repair on schema changes`.

### Task 6: Dashboards

**Files:**
- Create: `internal/dashboards/{model.go,validate.go,store.go,run.go}`
- Test: `internal/dashboards/validate_test.go`, `internal/platform/dashboard_test.go`

**Interfaces:**
- Produces:
  ```go
  type Component struct {
      Type     string // Metric|Table|BarChart
      Title    string
      ReportID string
      Measure  int    // -1 = record count, else index into the report's measures
      SortDir  string // Table/BarChart: DESC default
  }
  type Dashboard struct{ ID, DeveloperName, Label, Description, Folder, OwnerID string; OwnedByMe, CanEdit bool; Components []Component; LastModifiedDate time.Time }
  type ComponentResult struct {
      Status string // ok|noAccess|deleted|error
      Error  *contract.Item
      Value  *string          // Metric
      Rows   []ComponentRow   // Table/BarChart: Label, Value; top 10 / top 20
      More   int              // groups beyond the top N
  }
  type RunResult struct{ RanAt time.Time; Components []ComponentResult }
  func List/Get/Create/Update/Delete // same shapes and folder rules as reports, with the Dashboard permissions
  func Run(ctx, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, p policy.Principal, id string) (RunResult, error)
  ```
- Validation: 1–12 components; Table and BarChart need a Summary report;
  `Measure` in range; saving a Public dashboard that uses a Private report
  is refused; `dashboard_reports` kept in step.
- Run: each component runs its report through `reports.Run` as the viewer
  (the same report runs once per dashboard run even if used twice); a
  component's failure doesn't stop the others; deleted report →
  `deleted`; report the viewer can't view → `noAccess`.
- Report deletion and moves (spec): `reports.Delete` and a Public→Private
  move are always allowed for those who may do them; affected components
  become `deleted` / `noAccess` at run time.

- [ ] **Step 1: Write the failing tests:**
  - `TestDashboardValidate` (limits, Summary requirement, measure range,
    Public-uses-Private refused).
  - `TestDashboardFolderMatrix` (same shape as reports, dashboard
    permissions).
  - `TestDashboardRunAsViewer`: one dashboard, two users with different
    visibility; Metric and BarChart values equal each user's
    `reports.Run` totals.
  - `TestDashboardComponentIsolation`: one component's report has a
    hidden-field filter for the viewer → that component `error`, the
    others `ok`.
  - `TestReportDeleteUsedByDashboard`: user B deletes their public report
    used on user A's private dashboard → allowed; A's run shows
    `deleted`; moving another used report to Private → `noAccess`.
- [ ] **Step 2:** Run `go test ./internal/dashboards/` and `go test -p 1 -run 'TestDashboard|TestReportDeleteUsed' ./internal/platform/`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the same. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: dashboards that run as the viewer`.

### Task 7: HTTP routes and OpenAPI

**Files:**
- Create: `internal/platform/http_reports.go`, `internal/platform/http_dashboards.go`
- Modify: `internal/platform/http.go` (one dispatch line each, beside the candidate list view dispatch)
- Modify: `api/candidate-openapi.yaml`, `compat/clients/node/src/candidate-openapi-operations.ts` (or a new `candidate-openapi-reports.ts` like `candidate-openapi-listviews.ts`)
- Test: `internal/platform/http_reports_test.go`

**Interfaces:**
- Routes (spec "Endpoints") under `/services/data/v65.0/candidate/`:
  `GET|POST reports`, `GET|PATCH|DELETE reports/{id}`,
  `POST reports/{id}/run`, `POST reports/run`,
  `GET reports/fields?object=`, `GET|POST dashboards`,
  `GET|PATCH|DELETE dashboards/{id}`, `POST dashboards/{id}/run`.
- JSON shapes are the Go types from Tasks 3–6 with camelCase tags
  (`showDetails`, `hiddenColumns`, `ownedByMe`, `canEdit`, …).
- `POST reports/run` takes a `Definition` and uses `DetailLimit` 20.
- `GET reports/fields` returns `[{path, label, type, groupable,
  aggregatable: [functions], children: bool}]` for base fields and up to
  two hops, only what the caller can read (object read per hop, FLS).
- Bodies are read with the existing `body()`-style limits; errors use the
  `[{message, errorCode}]` shape.

- [ ] **Step 1: Write the failing tests** (`TestHTTPReports*`): status
  codes and shapes for each route as admin and Standard User; `NOT_FOUND`
  for another user's private report; preview limited to 20 rows with
  full totals; `fields` omits an unreadable field and an unreadable
  object's hop; `run` updates `lastRunDate`.
- [ ] **Step 2:** Run `go test -p 1 -run 'TestHTTPReports|TestHTTPDashboards' ./internal/platform/`. Expected: FAIL.
- [ ] **Step 3:** Implement routes and the OpenAPI paths with
  `x-source: candidate`; add traffic-validation operations.
- [ ] **Step 4:** Run the same, the OpenAPI test
  (`go test -run OpenAPI ./internal/platform/`) and
  `npm --prefix compat/clients/node run check`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: candidate report and dashboard routes`.

### Task 8: Web: Analytics lists and report run view

**Files:**
- Create: `web/src/analytics/{api.ts,AnalyticsHome.vue,ReportList.vue,DashboardList.vue,ReportView.vue,ReportTable.vue,format.ts}`
- Modify: `web/src/app/routes.ts`, `web/src/app/navigation.ts` (the three `analytics` items become live, path `/analytics`), `web/src/router.ts` if components are registered there
- Modify: `locales/messages/*.json`
- Test: `web/test/report-table.test.ts`, `web/test/analytics-format.test.ts`, `web/test/navigation.test.ts`

**Interfaces:**
- Consumes the Task 7 routes. Routes: `/analytics` → redirect to
  `/analytics/reports`; `/analytics/reports`, `/analytics/reports/:id`,
  `/analytics/dashboards` (list only here; view in Task 10).
- `format.ts`: `formatMeasure(value: string | null, type: string, locale: string): string`
  (null → "—", decimals exact from the string, currency/percent with the
  record pages' formatting) and `groupLabel(label: string): string`
  (`(blank)` localized).
- `ReportTable.vue` renders groups (collapsible, keyboard toggles),
  subtotal and grand total rows, hidden-column and truncation notices,
  RTL-correct alignment.

- [ ] **Step 1: Write the failing tests:** navigation items live and
  pointing at `/analytics`; `ReportTable` renders two-level groups with
  subtotals and total, a `(blank)` group last, the notices; `formatMeasure`
  handles null, large currency and locale separators for `de` and `iw`.
- [ ] **Step 2:** Run `npm --prefix web test -- report-table analytics-format navigation`. Expected: FAIL.
- [ ] **Step 3:** Implement, with every string in all five catalogs.
- [ ] **Step 4:** Run web unit tests, typecheck and build. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: analytics lists and report view`.

### Task 9: Web: report builder

**Files:**
- Create: `web/src/analytics/{ReportBuilder.vue,builder-state.ts,FieldPicker.vue,GroupingRow.vue,MeasureRow.vue}`
- Modify: `web/src/records/FilterRow.vue` (accept a path and label from the field picker; list view use unchanged), `web/src/app/routes.ts`, `locales/messages/*.json`
- Test: `web/test/report-builder-state.test.ts`, `web/test/list-view-editor.test.ts` (unchanged behavior)

**Interfaces:**
- Routes `/analytics/reports/new` (object picker, then builder) and
  `/analytics/reports/:id/edit`.
- `builder-state.ts` holds a `Definition`, enforces the Global Constraints
  limits in the UI (add buttons disabled at the limit), debounces preview
  calls to `POST reports/run` (300 ms), and keeps unreadable paths from
  the stored definition unchanged, shown as "(hidden field)".
- Save / Save as with folder choice; Public only offered when
  `canEdit`-style permission data from the API allows it (the API remains
  the authority; show its error).
- Keyboard: every control labelled; reorder columns with Move up/Move down
  buttons (no drag-only interactions).

- [ ] **Step 1: Write the failing tests:** limits disable add buttons;
  switching Summary→Tabular clears groupings and `showDetails`; preview
  debounce; hidden parts survive an edit and save round trip; date
  grouping offers granularities only for date fields; list view filter
  rows still behave as before.
- [ ] **Step 2:** Run `npm --prefix web test -- report-builder-state list-view-editor`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run web unit tests, typecheck and build. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: report builder`.

### Task 10: Web: dashboards

**Files:**
- Create: `web/src/analytics/{DashboardView.vue,DashboardEditor.vue,MetricCard.vue,TableCard.vue,BarChart.vue,dashboard-state.ts}`
- Modify: `web/src/app/routes.ts`, `locales/messages/*.json`
- Test: `web/test/bar-chart.test.ts`, `web/test/dashboard-format.test.ts`

**Interfaces:**
- Routes `/analytics/dashboards/:id`, `/analytics/dashboards/new`,
  `/analytics/dashboards/:id/edit`.
- View: 3-column grid in reading order (one column on narrow screens),
  "Refresh" button, "Last ran" time, each card linking to its report;
  `noAccess`, `deleted` and `error` render their messages in place.
- `BarChart.vue`: horizontal SVG bars, scale from 0 to the largest value
  (negative values drawn left of the axis), text labels and values,
  `role="img"` with an accessible summary, theme colors from
  `theme.css`, mirrored for RTL.
- Editor: add, remove, reorder components (buttons), pick report,
  type, measure and sort; up to 12.

- [ ] **Step 1: Write the failing tests:** bar widths proportional with
  negatives and all-zero data; RTL mirroring; Metric shows "0" for count
  0 and "—" for a null average (Review Focus 3); placeholder messages for
  `noAccess` and `deleted`; editor stops at 12 components.
- [ ] **Step 2:** Run `npm --prefix web test -- bar-chart dashboard-format`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run web unit tests, typecheck and build. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: dashboard view and editor`.

### Task 11: Black-box acceptance

**Files:**
- Create: `compat/clients/node/src/candidate-reports.ts` (API flows), `web/test/reports.spec.ts` (browser journey)
- Modify: the acceptance flow registration where `searchFlows` is called (`compat/clients/node/src/candidate-oauth-worker.ts`), `compat/clients/node/src/candidate-acceptance-browser-coverage.ts`, the clients/api coverage contract, and their unit tests

**Interfaces:**
- API flows (reuse the role and sharing fixtures used by
  `candidate-opportunity-sharing.ts`; restore every setting in `finally`
  with labelled cleanup like `searchCleanup`):
  - CRUD and run for admin and a Standard User, folder permission
    refusals, break message after deleting a custom field used by a
    filter.
  - **Roadmap E2E:** for each test role user, a "pipeline by stage"
    summary report (count, `SUM(Amount)`) and a dashboard Metric equal
    `SELECT StageName, COUNT(Id), SUM(Amount) FROM Opportunity GROUP BY
    StageName` run through JSforce as that user.
- Browser test `"report builder and dashboard journey"`: build and save a
  summary report, view it, add it to a dashboard as a BarChart and a
  Metric, then view the dashboard as a second user and see smaller totals.
  Wait on real responses (`waitForResponse` created before the action),
  no sleeps.

- [ ] **Step 1:** Write the flows and the spec; add their ids to the
  coverage contracts.
- [ ] **Step 2:** Run `npm --prefix compat/clients/node run check` and
  `npm --prefix web run typecheck`. Expected: PASS. (The flows themselves
  run in CI only.)
- [ ] **Step 3:** Commit: `test: report and dashboard acceptance`.

### Task 12: Documentation and coordination

**Files:**
- Modify: `docs/compat/plan-43-reports-dashboards.md` (implementation notes, final gaps), `README.md` (one paragraph like Plan 42's), `docs/paths/README.md` if the table tracks status, OpenSpec `tasks.md` checkboxes

**Interfaces:** none.

- [ ] **Step 1:** Update the compat page with what shipped, each G43 gap,
  and the p95 from Task 4.
- [ ] **Step 2:** Add the README paragraph and tick OpenSpec tasks.
- [ ] **Step 3:** Draft (don't post) a comment for issue #28 (Plan 38) that
  its "report totals once Plan 43 lands" E2E is covered by Task 11, in the
  task report for the controller.
- [ ] **Step 4:** Run `npm --prefix compat/clients/node run check`, file
  size and DCO. Commit: `docs: Plan 43 compatibility record and README`.

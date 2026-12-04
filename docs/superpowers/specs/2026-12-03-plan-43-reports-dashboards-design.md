# SalesCompel — Design: Plan 43, basic reports and dashboards

Status: approved by the maintainer, 2026-12-03. Issue [#33](https://github.com/occupysaas/salescompel/issues/33).
Roadmap: [§3, Plan 43](2026-11-04-salescompel-first-release-roadmap-design.md#3-plans).
Brief: [docs/paths/plan-43-reports-dashboards.md](../../paths/plan-43-reports-dashboards.md).

## Intent

A simple sales team expects to answer "how much pipeline do we have by stage",
"how many deals closed each month" and "which accounts does each rep own" without exporting data. The first release gives them basic reports
and a dashboard page that collects the few numbers they look at every
morning.

Every number a person sees must be one they are allowed to see. A report or
dashboard always runs as the person viewing it, so totals under each role
match the records that role can read. That is the roadmap's E2E check and the
thing this plan must never get wrong.

The roadmap names the builder scope as the main size risk in Stage C. The
maintainer chose the narrow builder (2026-12-03): one object per report, with
fields from its parent records.

## Goals

1. Tabular reports: one base object, chosen columns (including parent fields
   through lookups), filters, a sort, and grand totals.
2. Summary reports: the same plus up to two row groupings, with count and
   sum/average/min/max measures, subtotals per group and a grand total.
3. Dashboards: a grid of up to 12 components. Each component is a metric, a
   table or a bar chart fed by one saved summary report.
4. Running-user security everywhere: sharing, object permissions and
   field-level security of the viewer decide what each run sees.
5. Private and public folders with permissions that match Salesforce's
   names, so a later metadata import can map them.
6. A localized web UI (all five catalogs, RTL for `iw`) reachable from the
   existing planned Analytics navigation items (under Sales, Service and
   Marketing; all three open `/analytics`).
7. The E2E: for each test role, report and dashboard totals equal the totals
   of the records that role can see, checked against SOQL aggregates run as
   the same user.

## Non-goals

- The Reports and Dashboards REST API (`/analytics/reports`, roadmap §5).
  Reports are reached through candidate-only routes in this plan.
- Report types that join child objects, cross filters, matrix and joined
  reports, row-level and summary formulas, bucket fields, conditional
  highlighting, charts embedded in reports.
- Scheduled runs, subscriptions, emailing, export to CSV or Excel.
- Dashboards that run as a fixed user, dashboard filters, dynamic dashboards
  with a "view as" picker, scheduled refresh, cached results.
- SOQL on `Report`, `Dashboard`, `Folder` and `DashboardComponent`. Recorded
  as a gap.
- Custom folders, folder sharing to groups or roles, and moving items between
  arbitrary folders.
- Multi-currency conversion and user time zones for date grouping (see
  Constraints).

## Anti-goals

- A total that includes a record the viewer can't see, or a group label that
  reveals a value from a field the viewer can't read. This is a failure even
  if the rest works.
- A report that silently changes meaning: a filter or grouping that stopped
  applying (deleted field, lost access) must make the run fail with a clear
  message, never run without it.
- A dashboard that shows its last-cached numbers to someone else.
- Report definitions that execute anything other than SOQL through the
  existing engine (no hand-built SQL against record tables).

## Constraints

- All record access goes through `soql.RunAST` as the caller, exactly as list
  views and search do (Plans 29, 34, 42). Sharing, FLS and object permissions
  come from there.
- The SOQL engine has GROUP BY, COUNT, COUNT_DISTINCT, SUM, AVG, MIN, MAX and
  the calendar date functions, but no ROLLUP or CUBE. Date functions run in
  UTC and fiscal periods equal calendar periods (`internal/soql/dates.go`).
  Reports inherit both; they are recorded as gaps, not fixed here.
- Aggregate queries refuse more groups than the engine's group limit
  (`internal/soql/paging.go`, `QUERY_TOO_COMPLICATED`). A report that exceeds
  it fails with that message.
- Storage changes through one forward-only migration with an upgrade test.
  The migration takes its number at merge time (CONTRIBUTING.md).
- Endpoints go into `api/candidate-openapi.yaml` with `x-source` provenance
  and traffic validation.
- No source file over 500 lines.
- No new web dependency for charts. Bar charts are plain SVG.
- Acceptance and Playwright run in CI only.
- Never publish trial record IDs, org IDs or instance names.

## Approaches

The builder scope was decided in conversation. These are the options
considered:

1. **One object per report, with parent fields (chosen).** A report picks a
   base object; columns, filters and groupings may use the base object's
   fields and fields reached through lookups (`Account.Industry`,
   `Owner.Name`). Up to 10 filters reusing Plan 42's filter operators, up to
   2 groupings, count/sum/avg/min/max. It maps directly onto one SOQL query
   with relationship paths, so the existing engine enforces security and the
   size stays inside one plan. It covers the questions a simple team asks.
2. **Report types joining child objects, cross filters, matrix reports.**
   Closer to Salesforce, but needs a report-type catalog, outer joins the
   SOQL engine doesn't have, and a second grouping axis in the UI. Roughly
   twice the plan, and the roadmap calls this the stage's biggest risk.
3. **A fixed set of built-in reports.** Smallest, but a team can't answer
   its own questions, and it would be thrown away when a builder arrives.

How a report runs was a builder decision with two options:

- **Translate the definition to a SOQL AST and run it through `RunAST`
  (chosen).** Security, limits and date functions already exist and are
  tested.
- **Generate SQL directly.** Faster to tune, but it would duplicate sharing
  and FLS enforcement, which is the anti-goal above.

## Design

### Report definition

A report is stored as a definition, never as SOQL text:

| Part | Rule |
| --- | --- |
| `object` | A queryable record object the user can read. Setup objects are refused. |
| `format` | `Tabular` or `Summary`. |
| `columns` | 1–30 field paths. Address and location fields are refused (as in list views). |
| `filters` | 0–10 filters. Same `{field, operation, value}` model and operators as Plan 42's list view filters, but `field` may be a path. All filters are ANDed. |
| `scope` | `Everything` or `Mine` (owner is the running user), as list views. Objects without an owner accept only `Everything`. |
| `groupings` | Summary only: 1–2 paths, each with `order` (`ASC`/`DESC`) and, for date and date-time fields, a `dateGranularity` of `Day`, `Month`, `Quarter` or `Year`. |
| `measures` | Summary only: 0–5 of `{function, field}`. Functions `SUM`, `AVG`, `MIN`, `MAX` follow the SOQL engine's type rules (`checkAggKind`). Record count is always present and is not a measure. Tabular reports also accept measures; they become grand totals. |
| `sort` | Tabular: one column path and direction. Summary: detail rows inside a group use the same rule. |
| `showDetails` | Summary only: whether detail rows are shown under each group (default true). |

A **field path** is a field on the base object, or up to two lookup hops
followed by a field (`Account.Owner.Name`). Each hop must be a lookup or
master-detail reference the SOQL engine can follow, with a single target
object. Polymorphic references other than `Owner` (which resolves to User)
are refused. (Call made: two hops covers Opportunity → Account → Owner;
SOQL allows more.)

Validation lives in a new `internal/reports` package. Plan 42's
`listviews.Compile` emits SOQL text from base-object fields only
(`internal/listviews/filter.go`), so the filter operator and value rules are
shared and extended to accept paths; reports build SOQL text from the
definition and parse it into an AST, so execution still goes through
`RunAST`. (Call made: text-then-parse reuses the parser's checks rather than
adding a second AST builder.) Validation checks the definition against the catalog; it does not
check the saving user's field access, because the definition is shared with
people whose access differs. Access is checked at run time.

### Running a report

A run always takes the definition and the caller, and builds SOQL ASTs:

1. **Access check.** Every path in filters, groupings, measures and sort must
   be readable by the caller (object read on each hop, FLS on each field).
   If not, the run fails with `INSUFFICIENT_ACCESS` naming the column label,
   never the hidden value. Columns the caller can't read are dropped from
   the result and listed in `hiddenColumns`, so the report still runs.
   Grouping on a hidden field fails rather than dropping, because dropping a
   grouping changes the meaning.
2. **Totals query.** One aggregate query: the measures, `COUNT(Id)`, and for
   each `AVG` also `SUM(f)` and `COUNT(f)`, grouped by the groupings (date
   groupings through `CALENDAR_MONTH` etc., `Day` through `DAY_ONLY`;
   `Year` through `CALENDAR_YEAR`; `Month` groups by year and month,
   `Quarter` by year and quarter). Tabular reports run it with no GROUP BY.
3. **Roll-up in Go.** Subtotals per first-level group and the grand total are
   computed from the finest groups: counts and sums add, min/max combine,
   averages are recomputed as `sum / count of non-null`, never averaged.
   Null group values form a `(blank)` group, sorted last.
4. **Detail query.** Tabular reports, and summary reports with
   `showDetails`, run one record query for the columns (plus grouping
   fields), ordered by groupings then sort, `LIMIT 2000`. When more records
   match, the response says `truncated: true`; the totals still cover every
   matching record because they come from the totals query.

Both queries run inside one request transaction, as the caller, through
`RunAST`. Group label values for picklists use the picklist label; references
are shown by the target's Name as returned through the path, so grouping by a
lookup groups on `<lookup>.Name` and the target ID.

Paths through `Owner` reach User, a setup object. The SOQL engine allows
reading User only with API Enabled, Manage Users or View All Data
(`internal/policy/permissions.go`), and checks object read on every hop. A
report that groups, filters or sorts on `Owner.*` therefore fails for a user
without one of those, and `Owner.*` columns are hidden for them. Grouping by
`OwnerId` itself (shown as the ID) needs no User access. (Call made: no
report-only exception to the engine's setup-object rules in this plan;
recorded as a gap. The E2E test users have API Enabled.)

Result shape (`ReportResult`):

```json
{
  "columns": [{"path": "Name", "label": "Opportunity Name", "type": "string"}],
  "hiddenColumns": ["Account.Secret__c"],
  "groupings": [{"path": "StageName", "label": "Stage", "granularity": null}],
  "groups": [{"key": ["Prospecting"], "label": ["Prospecting"], "count": 4,
              "measures": [12000], "groups": [], "rows": [["..."]]}],
  "total": {"count": 10, "measures": [55000]},
  "rows": [],
  "truncated": false
}
```

### Storage

One forward-only migration adds, in the existing `sc_ui` schema, with forced
RLS on `tenant_id` like `sc_ui.list_views`:

- `sc_ui.reports`: `tenant_id`, `id` (record ID prefix `00O`),
  `developer_name` (unique per tenant), `label`, `description`, `object_id`,
  `format`, `definition` (jsonb), `folder` (`Private`, `Public`),
  `owner_user_id`, `created_by`, `created_at`, `last_modified_by`,
  `last_modified_at`, `last_run_at`.
- `sc_ui.dashboards`: the same identity columns with prefix `01Z`, plus
  `components` (jsonb), `folder`, owner and audit columns.
- `sc_ui.dashboard_reports`: `(tenant_id, dashboard_id, report_id)`, kept in
  step with `components` so a report used by a dashboard can be found
  without scanning JSON.
- `sc_ui.report_objects`: `(tenant_id, report_id, object_id)` for every
  object a report's paths touch, kept in step with `definition`.

Five permission columns are added to profiles and permission sets with
Salesforce's API names, exposed through the setup objects as existing
permissions are:

| Permission | Standard User | System Administrator |
| --- | --- | --- |
| `PermissionsRunReports` | yes | yes |
| `PermissionsCreateCustomizeReports` | yes | yes |
| `PermissionsCreateCustomizeDashboards` | no (observed in Task 1, D43-02) | yes |
| `PermissionsManageReportsInPubFolders` | no | yes |
| `PermissionsManageDashbdsInPubFolders` | no | yes |

Read Only gets `RunReports` only; Minimum Access gets none. The migration
backfills existing tenants the same way 0012 backfilled
`ManagePublicListViews`: the seeded profiles get the values above, and every
custom permission set gets all five off. (Call made: Standard User and Read
Only defaults are the expected Salesforce values; Task 1 observes them and a
difference is recorded as a gap, not a migration change, unless the
maintainer rules otherwise.)

### Folders and who can do what

There are two folders per tenant for reports and two for dashboards:
**Private** (only the owner sees it) and **Public** (everyone in the tenant
with `RunReports` sees it).

- Run or view: `RunReports`, and the item is the caller's private item or is
  public.
- Create, edit, save as, delete in Private: `CreateCustomizeReports` (or
  `…Dashboards`), own items only.
- Create, edit, delete or move into or out of Public: `CreateCustomize…`
  and `ManageReportsInPubFolders` (or `ManageDashbdsInPubFolders`). A holder
  can edit and delete **any** public item, whoever owns it; without the
  permission a user can't edit a public item even if they own it.
  (Call made: Salesforce's behaviour.)
- An administrator never sees another user's private items. (Call made:
  matches Salesforce's default.)
- "Save as" copies a definition the caller can view into a folder the caller
  can write.

A dashboard component whose report the viewer can't view (a private report
of another user) shows "You don't have access to this report's data" and the
rest of the dashboard renders. Saving a public dashboard that uses a private
report is refused.

### Changes that break a report

- Deleting a field: a new repair step runs next to the list view repair in
  `DeleteField` (`internal/metadata/admin.go`). It cannot reuse
  `listviewseed.RemoveField`, which only looks at the field's own object and
  also removes filters. The report repair finds every report in the tenant
  with a path ending in that field (on any base object, through any hop),
  removes it from `columns`, and keeps filters, groupings, measures and sort
  that use it; runs then fail with "The column <label> is no longer
  available. Edit the report to remove it." (Call made: silently removing a
  filter changes the result.) To make the search cheap, each report stores
  the object IDs its paths touch in `sc_ui.report_objects`.
- Deleting a lookup that a path uses: same as above for every path through
  it.
- Deleting an object: `DeleteObject` gains a hook (it has none today; list
  views are not cleaned either, which this plan does not change). Reports
  based on the object are deleted; reports that only reach it through a
  path are kept and fail as for a deleted field. Dashboard components whose
  report was deleted become "This report was deleted" placeholders.
- Deleting a report used by dashboards: allowed for anyone who may delete
  the report. Components on other dashboards become "This report was
  deleted" placeholders that the dashboard's editors can remove. Moving a
  report from Public to Private is also allowed; other users' components
  then show "You don't have access to this report's data". (Call made:
  Salesforce refuses the delete, but here a private dashboard the owner
  can't see would block it forever, since administrators can't see private
  items either.)

### Dashboards

A dashboard has a label, description, folder and 1–12 components laid out
in a 3-column grid, in reading order (each component is one cell wide; no
spans). (Call made: fixed grid keeps the editor small.)

| Component | Source | Shows |
| --- | --- | --- |
| `Metric` | a Summary or Tabular report | the grand total of one measure or the record count, with a title |
| `Table` | a Summary report | first-level groups with the count or one measure, top 10 by that value (direction chosen), "and N more" |
| `BarChart` | a Summary report | first-level groups as horizontal bars of the count or one measure, top 20 by that value |

Opening a dashboard runs every component's report as the viewer, in one
request, and returns each component's result or error independently.
Results are never cached or stored. There is a "Refresh" button and the page
shows when it last ran. Clicking a component opens its report.

### Endpoints

Candidate-only routes, under the existing candidate prefix, in
`api/candidate-openapi.yaml` with `x-source: candidate`:

| Method and path | Purpose |
| --- | --- |
| `GET candidate/reports?folder=&q=` | List reports the caller can view |
| `POST candidate/reports` | Create |
| `GET`/`PATCH`/`DELETE candidate/reports/{id}` | Read, update, delete |
| `POST candidate/reports/{id}/run` | Run a saved report |
| `POST candidate/reports/run` | Run an unsaved definition (builder preview) |
| `GET candidate/reports/fields?object=` | Field paths available for the builder (base, one hop, two hops), with labels and types, already filtered to what the caller can read |
| `GET candidate/dashboards?folder=&q=` | List dashboards |
| `POST candidate/dashboards` | Create |
| `GET`/`PATCH`/`DELETE candidate/dashboards/{id}` | Read, update, delete |
| `POST candidate/dashboards/{id}/run` | Run every component |

Errors use the existing `[{message, errorCode}]` shape. Unknown and
not-visible IDs both return `NOT_FOUND`.

### Web app

The planned **Analytics** navigation item becomes live and opens
`/analytics`, with two tabs, **Reports** and **Dashboards**, each a list with
a folder filter (All, Private, Public) and a name search. Routes:

| Route | Page |
| --- | --- |
| `/analytics/reports` | report list |
| `/analytics/reports/new` | choose base object, then the builder |
| `/analytics/reports/:id` | run view |
| `/analytics/reports/:id/edit` | builder |
| `/analytics/dashboards` | dashboard list |
| `/analytics/dashboards/new`, `/analytics/dashboards/:id/edit` | dashboard editor |
| `/analytics/dashboards/:id` | dashboard view |

Builder layout (sketch):

```
+---------------------------------------------------------------+
| Opportunities report        [Tabular|Summary]  Save  Save as   |
+----------------+----------------------------------------------+
| Fields   [ q ] | Filters: Show [My|All] opportunities          |
|  Amount        |   Stage  equals  Closed Won     [x]   + Add   |
|  Stage         | Group rows by: [Stage v]  then [none v]       |
|  Account >     | Columns: Name | Account.Name | Amount   + Add  |
|   Industry     | Measures: Sum of Amount  + Add                |
|   Owner >      +----------------------------------------------+
|                | Preview (first 20 rows, live totals)          |
+----------------+----------------------------------------------+
```

The builder previews through `POST candidate/reports/run` with a 20-row
detail limit (totals still full). The run view shows the grouped table with
collapsible groups, subtotal and total rows, hidden-column and truncation
notices. All chrome text goes through the catalogs (en_US, de, fr, pt_BR,
iw); numbers, currency and dates use the user's locale formatting already
used by record pages. Bar charts are SVG with text labels, readable in light
and dark themes and mirrored for RTL. Keyboard: every builder control is
reachable and has a label; drag and drop has button alternatives.

### Observation (Task 1)

On the reference trial org, under `CLEAN_ROOM.md`: the report builder's
limits (columns, filters, groupings), Standard User's default report and
dashboard permissions, what a user sees when a report filters on a field
they can't read, how a dashboard component behaves when its report is in a
private folder, and the date grouping labels. Results go into the private
capture file and a public summary without IDs. Anything not observable is
logged as a gap; Task 1 never blocks the plan.

## Tests and evidence

- **Unit (Go):** definition validation (every limit and refusal), path
  resolution (hops, polymorphic refusal), AST building per format and
  granularity, roll-up math including averages, nulls and the `(blank)`
  group, access-check outcomes (hidden column dropped, hidden filter
  refused, hidden grouping refused), folder and permission matrix, break
  rules on field, lookup, object and report deletion.
- **Database (Go, platform package):** runs as users under different roles
  and sharing settings, comparing report totals to `RunAST` aggregates for
  the same user; tenant isolation of definitions; RLS on the three tables;
  migration upgrade test.
- **Performance:** a summary report with two groupings, two measures and
  `showDetails` on (totals query plus the 2,000-row detail query) over
  50,000 Opportunity records, run as a Standard User under a role hierarchy
  with a Private Opportunity default and sharing rules, so the sharing
  predicate is exercised; p95 under 1 second in the non-race CI run (the
  same mechanism as `TestSearchPerformance`, logging p95). (Call made: Plan
  42 showed CI timings vary by about 40%, so the bound leaves room.)
- **Web unit:** builder state, result rendering, roll-up display, chart
  scaling, RTL mirroring.
- **Acceptance (CI only):**
  - API: create, run, update, delete reports and dashboards for an admin and
    a Standard User; folder permissions; break messages.
  - E2E (roadmap): for each test role, a "pipeline by stage" summary report
    (count and sum of Amount) and a dashboard metric equal the SOQL
    aggregates run as that role through JSforce. This also covers Plan 38's
    "report totals once Plan 43 lands".
  - Browser: build and save a summary report, view it, add it to a dashboard
    as a bar chart and a metric, and view the dashboard as a second user who
    sees smaller totals.

## Coordination

- Plan 42 adds the list view filter model this plan extends; Plan 43 starts
  after Plan 42 merges.
- Plan 38's Opportunity objects supply the E2E data.
- The roadmap's Reports API (§5, item 9) will build on the stored definition;
  the definition keeps field paths and operators close to Salesforce's
  report metadata so that mapping stays simple.

## Left to the builder

- Package layout inside `internal/reports` and how filter compilation is
  shared with `internal/listviews`.
- The exact jsonb shape of `definition` and `components`, within the table
  above.
- Component styling, the bar chart's axis and tick choices.
- How the dashboard run batches its reports within one transaction.

## Calls made in this design (check while reading)

1. Field paths allow up to two lookup hops; polymorphic lookups other than
   Owner are refused. `Owner.*` paths need User read (API Enabled, Manage
   Users or View All Data), as everywhere else in SOQL.
2. Columns the viewer can't read are dropped with a notice; filters,
   groupings, measures and sort on them make the run fail.
3. Deleting a field keeps filters and groupings that use it and makes the
   report fail until edited, instead of removing them.
4. Two fixed folders (Private, Public) per kind; administrators don't see
   other users' private items. Public-folder managers can edit any public
   item; others can't edit public items even their own.
5. Five Salesforce-named permissions; Read Only gets Run Reports, Minimum
   Access none, custom permission sets all off. Task 1 differences become
   gaps.
11. Deleting or hiding a report used by others' dashboards is allowed; their
    components show a placeholder.
12. Reports build SOQL text and parse it, rather than building ASTs
    directly.
6. Detail rows are capped at 2,000; totals always cover every match.
7. Dashboards: fixed 3-column grid, up to 12 components, three component
   types, no caching, always run as the viewer.
8. Report performance bound: p95 under 1 second for 50,000 records, two
   groupings.
9. Date grouping uses UTC and calendar quarters, inherited from the SOQL
   engine, recorded as gaps.
10. Plain SVG charts, no new web dependency.

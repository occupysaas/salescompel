# Plan 43 — Reports and dashboards: observations and decisions

Plan 43 implements the candidate report and dashboard builders, storage and
viewer-secured execution. Full CI acceptance and the CI p95 are pending.

Design: [approved spec](../superpowers/specs/2026-12-03-plan-43-reports-dashboards-design.md).
Plan: [implementation plan](../superpowers/plans/2026-12-03-plan-43-reports-dashboards.md).
Contract: [OpenSpec reports](../../openspec/changes/plan-43-reports-dashboards/specs/reports/spec.md).
Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md).

## Reference review (2026-12-03)

The controller supplied captures from an authorized trial org, using its
admin alias and public interfaces. The restricted alias session had expired.
Profile values were queried through SOQL as admin; no restricted-user UI
behavior was captured. API and client versions, exact probe commands and
fixture cleanup results were not recorded in the supplied capture summary.
They must not be inferred from Plan 42's separate captures.

The private Task 1 capture summary is the only source of observed values.
This task made no live requests, ran no Salesforce CLI commands, and used
no proprietary source or UI assets. No identifiers or instance names are
published. Prefixes below describe types, not individual records.

- `observed`: established by the controller's supplied captures.
- `documented`: established by a specific public documentation source;
  no D43 row currently qualifies.
- `assumed`: candidate policy or unverified behavior from the approved spec
  and plan. This includes pending review, never evidence of reference parity.

## Decisions

1. **Binding controller override (D43-02):** Standard User gets
   `RunReports` and `CreateCustomizeReports` only. The observed
   `CreateCustomizeDashboards = false` overrides the approved spec's
   expected true value and the plan's first-three-permissions default.
   Both new-tenant seeds and the existing-tenant migration use false (G43-27).
2. Read Only keeps `RunReports` only, **assumed** because that profile did
   not exist in this trial edition. Minimum Access gets none; System
   Administrator gets all five. Custom permission sets start all five off
   (candidate policy, not observed).
3. Every run uses the viewer through `soql.RunAST`; no fixed user, stored
   results or cached numbers. Saving validates catalog paths, while run
   time enforces sharing, object read and FLS.
4. Missing observations never block this plan. D43-01/03/04/05 retain the
   approved candidate defaults below. Exact messages and limits are
   candidate decisions, not quotations from Salesforce.
5. Private/Public folders and the narrow builder remain the approved
   scope. Unsupported surfaces and unverified behavior have separate gaps.

### D43-01 Builder limits

| Part | Candidate contract | Status |
| --- | --- | --- |
| Object and format | One readable queryable record object, not setup; `Tabular` or `Summary`. | assumed |
| Columns | 1–30 field paths; no address/location fields. | assumed |
| Filters | 0–10 ANDed Plan 42 typed filters; paths allowed. | assumed |
| Groupings | Summary only, 1–2 row groupings; ASC/DESC and date granularity. | assumed |
| Measures | 0–5 SUM/AVG/MIN/MAX, engine type rules; count always present. Tabular measures are grand totals. | assumed |
| Paths and scope | Up to two lookup hops; single target only except Owner resolving to User. Everything/Mine; no-owner objects accept Everything only. | assumed |
| Detail and sort | One column sort; at most 2,000 detail rows, preview 20; totals cover every match. Summary showDetails defaults true. | assumed |

No Lightning builder limit was observed. These bounds define SalesCompel,
not Salesforce's builder limits (G43-23).

### D43-02 Default permissions

Column names below are the exact setup-object API names. An admin query
establishes stored defaults, not the result of exercising each permission.

| Profile | PermissionsRunReports | PermissionsCreateCustomizeReports | PermissionsCreateCustomizeDashboards | PermissionsManageReportsInPubFolders | PermissionsManageDashbdsInPubFolders | Status |
| --- | --- | --- | --- | --- | --- | --- |
| System Administrator | true | true | true | true | true | observed |
| Standard User | true | true | false | false | false | observed |
| Minimum Access - Salesforce | false | false | false | false | false | observed |
| Read Only | true | false | false | false | false | assumed |

The capture also records ApiEnabled true for System Administrator and
Standard User, false for Minimum Access. This is context for Owner paths,
not a sixth reports permission or a new migration requirement.

Report prefix `00O` and Dashboard prefix `01Z` were observed. SOQL reads of
Report (Tabular, Summary, Matrix formats), Dashboard and Folder (Report and
Dashboard types), plus Analytics REST report listing with describe, fields
and instances URLs, were observed. They establish the deferred surfaces in
G43-01/02, not their complete contracts.

### D43-03 Hidden field

| Use of unreadable path | Candidate result | Status |
| --- | --- | --- |
| Display column | Omit from output; list in hiddenColumns and show a notice. | assumed |
| Filter, grouping, measure or sort | Fail with INSUFFICIENT_ACCESS naming the column label, never its value; never silently remove it. | assumed |
| Editor round trip | Show `(hidden field)` and preserve hidden stored parts unchanged on save. | assumed |
| Readable child with parent hidden by sharing | Keep the child in totals; parent values are blank and group under `(blank)`. | assumed |

Restricted-user behavior was not observed (G43-24). Missing/deleted paths
instead fail with `The column <label> is no longer available. Edit the
report to remove it.`; deleted display columns are removed during repair.

### D43-04 Private report on a dashboard

| Case | Candidate result | Status |
| --- | --- | --- |
| Viewer cannot open source report | Component says `You don't have access to this report's data`; other components render independently. | assumed |
| Save public dashboard with private source report | Refuse the save. | assumed |
| Delete referenced report | Allow authorized deletion; component says `This report was deleted`. | assumed |
| Move source report Public → Private | Allow authorized move; other viewers see the access placeholder. | assumed |

No dashboard access probe succeeded (G43-25). Allowing deletion despite
references is an intentional candidate choice (G43-29), not an observed
Salesforce behavior.

### D43-05 Date group labels

| Granularity | Candidate key/label behavior | Status |
| --- | --- | --- |
| Day | DAY_ONLY, UTC date; display using the viewer's locale date formatting. Exact reference label unknown. | assumed |
| Month | Year + calendar month; English example `December 2026`. | assumed |
| Quarter | Year + calendar quarter; English example `Q4 2026`. | assumed |
| Year | CALENDAR_YEAR; example `2026`. | assumed |
| Null | Empty key, `(blank)` label; last in ASC and DESC. UI localizes blank label. | assumed |

For `2026-12-31T23:30:00Z`, candidate Month/Quarter/Year labels are
`December 2026` / `Q4 2026` / `2026` before locale formatting. No reference
labels were observed (G43-26); UTC and calendar periods are deliberate
inherited gaps (G43-03/04), independent of localized display.

### D43-06 Changelog

| Window | Finding | Status |
| --- | --- | --- |
| Reports/dashboard release notes since 2026-12-03 | **no review performed in Task 1**; no claim about changes or absence of changes. | assumed |

G43-28 tracks review. Existing repository release-note links are review
targets, not evidence that a review happened.

## Implementation and verification

The Analytics pages and candidate API support creating, editing and running
Tabular and Summary reports in Private and Public folders. Creating, editing,
moving into or out of, and deleting items in Public require the matching
CreateCustomize permission and `ManageReportsInPubFolders` (Manage Reports
in Public Folders) or `ManageDashbdsInPubFolders` (Manage Dashboards in
Public Folders). Anyone with Run Reports can run a Public report. Reports apply
the viewer's sharing and field access to details, subtotals and grand
totals. The preview returns up to 20 detail rows and a saved run up to
2,000. Both compute totals over all matching rows. AVG values are decimal
strings, exact for terminating decimals or rounded to 32 fractional digits
half away from zero for recurring decimals.

The dashboard editor supports Metric, Table and BarChart components. Each
component runs only its source report totals as the viewer, skipping detail
queries. An inaccessible or deleted report displays a placeholder while the other components render.
`GET /services/data/v65.0/candidate/analytics/permissions` returns the
caller's five permissions for the web app.

`reports.Get` redacts filter values on unreadable fields and lists
`hiddenPaths`. List uses the same redaction on its loaded rows without per-report
queries. Submitted definitions and dashboard components reject unknown and
wrong-case JSON keys, including nested keys; preview uses JSON_PARSER_ERROR
and create/patch uses FIELD_INTEGRITY_EXCEPTION with static messages.
Stored rows remain lenient to future properties. Editing preserves hidden
parts, and Save as is unavailable while a report contains them. When a manager moves another user's Public
report to Private, it stays private to its owner. Deleting an object runs
report repair after acquiring the revision lock in the same transaction.

The local non-race benchmark measured **p95=514.114196ms** over 20 runs of
a 50,000-record Summary Opportunity report grouped by stage and close
month, as a Standard User under a role hierarchy and sharing rule. The
first measurement was 3.07 s. PostgreSQL JIT compilation dominated, so
report execution disables JIT with `SET LOCAL` for its statements and
restores the caller's setting afterward. CI p95 awaits confirmation.

Task 11 added CI coverage comparing each viewer's Opportunity stage counts
and sums from JSforce SOQL with report groups, grand totals and dashboard
metrics. The browser journey builds a report and dashboard, then checks the
second user's restricted totals. Runtime results await CI.

## Gaps

The evidence statuses below refer to the reference review. Entries marked
`implemented` describe limitations verified in the candidate.

| Gap | Missing surface, divergence or evidence | Status | Follow-up owner |
| --- | --- | --- | --- |
| G43-01 | Reports and Dashboards REST API, including /analytics/reports and describe/fields/instances; only candidate routes implemented. | observed | Roadmap §5 Reports API |
| G43-02 | SOQL on Report, Dashboard, Folder and DashboardComponent excluded; first three observed, DashboardComponent unprobed. | observed / assumed | Future setup-object compatibility |
| G43-03 | UTC grouping instead of user time zones. | implemented | Future SOQL/report date compatibility |
| G43-04 | Calendar quarters/years instead of fiscal periods. | assumed | Future fiscal-calendar support |
| G43-05 | Owner.* requires User read via API Enabled, Manage Users or View All Data; OwnerId alone needs no User read. | assumed | Future setup-object policy review |
| G43-06 | Multi-currency conversion absent. | assumed | Future currency support |
| G43-07 | CSV and Excel export absent. | assumed | Future report export |
| G43-08 | Scheduled runs absent. | assumed | Future scheduling |
| G43-09 | Subscriptions and emailing absent. | assumed | Future report delivery |
| G43-10 | Report types joining child objects absent. | assumed | Future report builder |
| G43-11 | Cross filters absent. | assumed | Future report builder |
| G43-12 | Matrix and joined reports absent; Matrix format observed in reference. | observed / assumed | Future report builder |
| G43-13 | Row-level and summary formulas absent. | assumed | Future report builder |
| G43-14 | Bucket fields absent. | assumed | Future report builder |
| G43-15 | Conditional highlighting absent. | assumed | Future report presentation |
| G43-16 | Charts embedded in reports absent. | assumed | Future report presentation |
| G43-17 | Fixed-running-user dashboards absent. | assumed | Future dashboard security design |
| G43-18 | Dashboard filters absent. | assumed | Future dashboard builder |
| G43-19 | Dynamic dashboards with a view-as picker absent. | assumed | Future dashboard security design |
| G43-20 | Scheduled dashboard refresh and cached results absent. | assumed | Future dashboard execution |
| G43-21 | Custom folders and folder sharing to groups/roles absent. | assumed | Future folder sharing |
| G43-22 | Moving items between arbitrary folders absent; only Private/Public. | assumed | Future folder management |
| G43-23 | Lightning builder limits not observed; candidate bounds in D43-01. | assumed | Future authorized UI capture |
| G43-24 | Hidden field and restricted-parent behavior not observed. | assumed | Future authorized restricted-user capture |
| G43-25 | Private report/dashboard component behavior not observed. | assumed | Future authorized restricted-user capture |
| G43-26 | Day/Month/Quarter/Year/blank reference labels not observed. | assumed | Future authorized UI capture |
| G43-27 | Standard User dashboard creation false differs from spec; controller override is binding. Read Only absent, so its default is unverified. | observed / assumed | Plan 43 seed/migration; future Read Only capture |
| G43-28 | No release-note review since 2026-12-03 performed in Task 1. | assumed | Maintainer release review |
| G43-29 | Referenced report deletion allowed, unlike spec's stated Salesforce refusal; that refusal was not captured. | assumed | Candidate lifecycle policy; future capture |
| G43-30 | Two lookup hops, no other polymorphic paths; narrow candidate builder, not full reference path scope. | assumed | Future report builder |
| G43-31 | Detail 2,000/preview 20 truncation, 12-cell three-column dashboard, top 10 tables/top 20 bars are candidate limits. | assumed | Future capacity/layout work |
| G43-32 | Capture API/client versions, exact commands and fixture cleanup evidence unavailable in supplied summary. | assumed | Controller provenance follow-up |
| G43-33 | Save as is unavailable for reports with hidden parts. | implemented | Report builder |
| G43-34 | Field-deletion acceptance uses the schema fixture remover. The product DeleteField path lacks end-to-end coverage here. | implemented | Metadata acceptance |
| G43-35 | JIT is disabled only for report statements. Performance of other query paths needs separate measurement. | implemented | Query performance |
| G43-36 | Text MIN/MAX and text group ordering use byte order instead of database collation. | implemented | Report aggregation |
| G43-37 | For reference groupings, detail rows order by Id while groups order by label. | implemented | Report ordering |
| G43-38 | Report/dashboard description and component title lengths are not capped beyond the 1 MiB request body limit; Salesforce caps descriptions at 255 and component titles at 80 characters (review-supplied limits, not captured here). | implemented | Analytics validation |
| G43-39 | Field enumeration walks every two-hop path; measure cost on wide schemas. | implemented | Analytics field discovery performance |
| G43-40 | Deleting and recreating a field with the same name and type rebinds saved filters by name. | implemented | Metadata/report lifecycle |
| G43-41 | Dashboard components address source measures by index; reordering a source report's measures retargets components. | implemented | Stable dashboard measure references |
| G43-42 | Reports exceeding 2,000 finest-level groups fail with QUERY_TOO_COMPLICATED and “This report has more than 2,000 groups. Add filters or change the groupings.” Totals are not partial; add filters or change groupings. | implemented | Report aggregation capacity |

## Sources

Primary observation evidence: controller Task 1 captures dated 2026-12-03,
kept in the private plan workspace. Only independently described findings
are published here. The approved spec and implementation plan linked above
provide candidate defaults; the controller ruling provides the D43-02
override. Plan 42's compatibility/OpenSpec package supplies document format,
not report observations.

Existing repository public review targets (not fetched or reviewed here):

- [Release Note Changes](https://help.salesforce.com/s/articleView?id=release-notes.rn_change_log.htm&language=en_US&type=5).
- [API release notes](https://help.salesforce.com/s/articleView?id=release-notes.rn_api.htm&language=en_US&type=5).

No undocumented row is promoted to `documented` by merely listing a URL.

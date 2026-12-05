# Spec: reports

## Purpose

Provide viewer-secured reports and dashboards with fixed Private/Public
folders. The [D43/G43 record](../../../../../docs/compat/plan-43-reports-dashboards.md)
defines evidence and gaps. These requirements describe intended candidate
behavior, not runtime completion or reference parity. Tests cite stable
IDs using `// spec: rpt-NN`, `// spec: dsh-NN` or `// spec: fld-NN`.

## ADDED Requirements

### Requirement: Report definition and bounds
<!-- id: rpt-01 -->
Reports SHALL store a definition for one readable queryable record object,
excluding setup objects, in Tabular or Summary format. Columns SHALL number
1–30, excluding address/location fields. There SHALL be 0–10 ANDed filters
using Plan 42's typed operators/values, Everything or Mine scope, and one
optional column sort with ASC/DESC. Objects without owners SHALL accept only
Everything. Summary SHALL have 1–2 row groupings and showDetails default true.
Both formats SHALL accept 0–5 SUM/AVG/MIN/MAX measures following engine type
rules; Tabular measures SHALL be grand totals. Count SHALL always be present.

#### Scenario: bounds are enforced

- **WHEN** a definition has 31 columns, 11 filters, 3 groupings or 6 measures
- **THEN** validation refuses it instead of truncating the definition

### Requirement: Field paths and validation
<!-- id: rpt-02 -->
Columns, filters, groupings, measures and sort SHALL accept base fields or
paths through at most two lookup/master-detail hops to a terminal field.
Each reference SHALL have a single target except Owner resolving to User;
other polymorphic references SHALL be refused. Saving SHALL validate catalog
existence and types without requiring the author's FLS on every saved path.
The fields picker SHALL expose only caller-readable paths with labels/types.

#### Scenario: parent path

- **WHEN** a report selects Account.Owner.Name with valid catalog references
- **THEN** its two-hop path is accepted and run-time access is checked separately

### Requirement: Viewer execution and safe access errors
<!-- id: rpt-03 -->
Every report, including unsaved preview, SHALL compile definition-derived
SOQL text, parse it and execute only through soql.RunAST as the caller.
Sharing, object read at each hop, FLS and tenant isolation SHALL apply before
totals or details. Unreadable columns SHALL be omitted and listed in
hiddenColumns. Unreadable filters, groupings, measures or sort SHALL fail
with INSUFFICIENT_ACCESS naming the column label without hidden values or
filter values. Owner.* SHALL require the existing User-read policy (API
Enabled, Manage Users or View All Data); OwnerId alone SHALL not require it.
Definitions SHALL never execute direct SQL against record tables.

#### Scenario: hidden grouping

- **WHEN** a viewer lacks read access to a grouping field
- **THEN** the run fails and never silently drops that grouping or reveals its values

#### Scenario: hidden parent by sharing

- **WHEN** a readable child references a parent hidden by sharing
- **THEN** the child still counts and its parent values group as blank

### Requirement: Aggregation and exact roll-up
<!-- id: rpt-04 -->
Totals SHALL include every matching visible record, using one aggregate
query with COUNT(Id), measures and finest groupings. AVG SHALL also obtain
SUM(field) and COUNT(field). First-level subtotals and grand totals SHALL
roll up with exact decimal arithmetic: counts/sums add, min/max combine and
averages recompute sum/non-null count, never averages of averages. Zero
matches SHALL yield count 0, sums 0, averages/min/max null and no groups.
Engine group overflow SHALL fail with QUERY_TOO_COMPLICATED.

#### Scenario: unequal groups and exact money

- **WHEN** groups of unequal size contain decimal currency values
- **THEN** totals add exactly and AVG weights by non-null record count

### Requirement: Date grouping, labels and nulls
<!-- id: rpt-05 -->
Date/date-time groupings SHALL accept Day, Month, Quarter or Year, defaulting
to Day when omitted; non-date granularity SHALL be refused. Day SHALL use
DAY_ONLY, Month year plus CALENDAR_MONTH, Quarter year plus CALENDAR_QUARTER,
and Year CALENDAR_YEAR. Grouping SHALL use UTC and calendar periods. Null
keys SHALL be empty with `(blank)` labels, sorted last for ASC and DESC.
Picklists SHALL display labels; lookup grouping SHALL use target Name plus
target identity. UI dates/numbers/currency and blank labels SHALL localize.

#### Scenario: UTC boundary

- **WHEN** a record has date-time 2026-12-31T23:30:00Z
- **THEN** English Month/Quarter/Year labels are December 2026, Q4 2026 and 2026
- **AND** null dates form the last blank group

### Requirement: Details and response
<!-- id: rpt-06 -->
Totals and detail queries SHALL run in one request transaction as the caller.
Tabular and Summary with showDetails SHALL load at most 2,000 detail rows
ordered by groupings then the selected sort; builder preview SHALL use 20.
When more rows match, truncated SHALL be true while totals remain complete.
The response SHALL contain columns (path/label/type), hiddenColumns,
groupings, nested groups (key/label/count/measures/groups/rows), total, rows
and truncated as described by the approved ReportResult contract.

#### Scenario: detail limit

- **WHEN** 2,001 visible records match a report
- **THEN** at most 2,000 detail rows return with truncated true and count 2,001

### Requirement: Preserve meaning during edits and deletion repair
<!-- id: rpt-07 -->
Editors SHALL show unreadable stored parts as `(hidden field)` and preserve
them unchanged on save. Field or lookup deletion SHALL find affected paths
across all base objects, remove affected display columns and retain filters,
groupings, measures and sort. Runs using unavailable semantic paths SHALL
fail with `The column <label> is no longer available. Edit the report to
remove it.` Deleting a base object SHALL delete its reports; reports merely
traversing that object SHALL remain and fail until edited. report_objects
SHALL track every touched object transactionally for repair.

#### Scenario: filter field deletion

- **WHEN** a saved filter field is deleted
- **THEN** running fails until the definition is explicitly repaired, without widening results

### Requirement: Candidate API and localized report UI
<!-- id: rpt-08 -->
Under /services/data/v65.0/candidate, reports SHALL expose GET/POST reports,
GET/PATCH/DELETE reports/{id}, POST reports/{id}/run, POST reports/run and
GET reports/fields?object=. Lists SHALL support folder and q filters.
Unknown and invisible IDs SHALL both return NOT_FOUND; errors SHALL use
[{message, errorCode}]. Every route SHALL carry x-source: candidate in the
candidate OpenAPI and have traffic validation.

Analytics navigation under Sales, Service and Marketing SHALL open
/analytics. Report list/new/view/edit routes SHALL support folder/name
filtering, builder preview, save/save-as, collapsible groups, subtotals,
grand totals and hidden/truncation notices. Chrome SHALL localize through
en_US, de, fr, pt_BR and iw; user labels SHALL remain user text. Controls
SHALL be keyboard reachable, labelled and offer button reorder alternatives.

#### Scenario: preview totals

- **WHEN** the builder previews a definition with more than 20 matching rows
- **THEN** it shows at most 20 details and full viewer-visible totals

### Requirement: Viewer-secured acceptance and performance
<!-- id: rpt-09 -->
CI acceptance SHALL compare pipeline-by-stage count/SUM(Amount) and dashboard
metrics against same-user SOQL aggregates for each test role. The non-race
performance case SHALL target p95 below one second on 50,000 Opportunities,
as Standard User with Private default, hierarchy/sharing rules, two groupings,
two measures and showDetails enabled. Acceptance and Playwright SHALL run
in CI only; local tests SHALL remain focused.

#### Scenario: restricted role

- **WHEN** a second role can read fewer Opportunities
- **THEN** report and dashboard totals match that role's SOQL aggregates

### Requirement: Dashboard definitions and components
<!-- id: dsh-01 -->
Dashboards SHALL have label, description, folder and 1–12 components in a
fixed three-column grid in reading order, one cell each without spans.
Metric SHALL accept Tabular/Summary and show count or one grand-total measure.
Table SHALL require Summary and show first-level groups, top 10 by selected
count/measure with chosen direction and an `and N more` notice. BarChart
SHALL require Summary and show first-level groups, top 20 by selected value.
Invalid measure references SHALL be refused. dashboard_reports SHALL track
component report references transactionally.

#### Scenario: component source format

- **WHEN** a Table or BarChart references a Tabular report
- **THEN** saving is refused while a Metric may use that format

### Requirement: Viewer runs and independent component errors
<!-- id: dsh-02 -->
Opening or refreshing a dashboard SHALL run all source reports as the viewer
in one request, returning each result/error independently. Results SHALL
never be cached or stored. A report the viewer cannot open SHALL show
`You don't have access to this report's data`. Authorized report deletion
SHALL be allowed and yield `This report was deleted` placeholders. Moving
Public to Private SHALL be allowed and yield access placeholders for others.
Saving a public dashboard using any private source report SHALL be refused.

#### Scenario: inaccessible component

- **WHEN** one source report is another user's private report
- **THEN** only its component shows the access placeholder and others render

### Requirement: Dashboard routes and accessible presentation
<!-- id: dsh-03 -->
Candidate routes SHALL expose GET/POST dashboards, GET/PATCH/DELETE
dashboards/{id}, POST dashboards/{id}/run, folder/q filters and the same
provenance, error and traffic-validation rules as rpt-08. Web list/new/edit/
view routes under /analytics/dashboards SHALL provide component editing,
Refresh, last-run display and click-through to reports. Bars SHALL use plain
SVG without a new dependency, with text labels, negative values left of the
axis, light/dark themes and RTL mirroring. Zero/null SHALL render 0/— without
NaN or errors. All five catalogs and keyboard labels SHALL be supported.

#### Scenario: RTL dashboard

- **WHEN** the viewer uses iw
- **THEN** controls and charts mirror and numeric results retain correct values

### Requirement: Permission seeds and upgrade
<!-- id: fld-01 -->
Profiles and permission sets SHALL expose PermissionsRunReports,
PermissionsCreateCustomizeReports, PermissionsCreateCustomizeDashboards,
PermissionsManageReportsInPubFolders and PermissionsManageDashbdsInPubFolders.
System Administrator SHALL get all five. Standard User SHALL get only
RunReports and CreateCustomizeReports, with dashboard creation false per
controller override. Read Only SHALL get RunReports only (assumed reference
default); Minimum Access and custom permission sets SHALL get none. A single
forward-only migration SHALL backfill existing tenants with those defaults
and provide upgrade tests; its number SHALL be assigned at merge time.

#### Scenario: Standard User upgrade

- **WHEN** an existing tenant receives the migration
- **THEN** Standard User can run/create reports and lacks dashboard creation

### Requirement: Fixed folders and authorization
<!-- id: fld-02 -->
There SHALL be Private and Public folders per tenant per kind. Run/view SHALL
require RunReports plus ownership for Private or Public visibility. Private
create/edit/save-as/delete SHALL require the corresponding CreateCustomize
permission and ownership. Public create/edit/delete and moves into/out of
Public SHALL require both CreateCustomize and the matching ManageReportsInPubFolders
or ManageDashbdsInPubFolders permission. Managers SHALL edit any public item;
owners without public management SHALL not edit their own public items.
Administrators SHALL not bypass Private ownership. Save-as SHALL copy a
viewable definition into a writable folder.

#### Scenario: public ownership alone

- **WHEN** an owner lacks the public-folder management permission
- **THEN** that owner cannot edit their public item

### Requirement: Tenant-isolated definitions and provenance
<!-- id: fld-03 -->
sc_ui.reports, dashboards, dashboard_reports and report_objects SHALL force
tenant RLS and tenant policies with records-role grants. Reports SHALL use
00O IDs, dashboards 01Z, tenant-unique developer names, ownership, folder and
audit data. Report definitions SHALL also record last run. References and
object indexes SHALL stay consistent with definitions in the transaction.
Published evidence SHALL omit record/org identifiers and instance names and
distinguish observed, documented and assumed facts as in D43.

#### Scenario: tenant isolation

- **WHEN** another tenant requests a saved item by identity
- **THEN** it is not visible and cannot contribute records or totals

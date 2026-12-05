# Design: plan-43-reports-dashboards

The [approved design](../../../docs/superpowers/specs/2026-12-03-plan-43-reports-dashboards-design.md)
is refined by the [D43/G43 record](../../../docs/compat/plan-43-reports-dashboards.md).
The controller's Standard User override takes precedence over the spec and
plan: CreateCustomizeDashboards is false. Read Only RunReports-only is
assumed, since no Read Only profile existed in the reference edition.

## Definitions and execution

Store definitions, never executable SOQL. Validate one queryable record
object, 1–30 columns, at most 10 ANDed filters, 1–2 Summary groupings,
0–5 measures, and paths through up to two lookup hops. Reuse Plan 42 filter
operator/value rules with paths. Compile text, parse to AST and execute
solely through soql.RunAST as the caller, within one request transaction.

One aggregate query supplies every matching record's totals. Roll up finest
groups in Go using exact decimal arithmetic; averages use sum/non-null count.
A second query supplies at most 2,000 details (preview 20), with explicit
truncation. Never average averages. UTC calendar grouping inherits engine
limits and QUERY_TOO_COMPLICATED; null groups sort last in both directions.

Check read access on every object hop/field. Drop unreadable display columns
with hiddenColumns; unreadable filters/groupings/measures/sort fail safely.
Hidden-by-sharing parent values become blank without losing readable child
counts. Owner.* follows existing User-read policy; no report exception.
Saving validates the catalog rather than the author's FLS. Editors preserve
hidden stored parts instead of silently widening a definition.

## Storage and lifecycle

One forward-only migration creates sc_ui.reports (00O), dashboards (01Z),
dashboard_reports and report_objects with forced tenant RLS. Join tables
track component references and every object touched by paths. Tenant-unique
developer names, ownership, folders and audit fields accompany definitions.
Seed and upgrade permissions with the controller override; custom permission
sets start all five off. Assign the migration number at merge time.

DeleteField repairs paths on any base object: remove affected display
columns, retain semantic parts so runs fail until explicitly edited.
Deleting a lookup applies the same rule to paths through it. DeleteObject
deletes reports based on it; reports merely traversing it remain broken.
Deleting a referenced report is allowed and leaves component placeholders;
moving it private leaves access placeholders. These are candidate policies.

## Folders and dashboards

Two fixed folders per kind: Private owner-only, Public visible with
RunReports. Administrators have no bypass to another owner's Private items.
Public writes require both create/customize and the corresponding public
folder management permission, regardless of ownership. Save-as copies a
viewable definition into a writable folder.

Dashboards contain 1–12 Metric/Table/BarChart cells in a fixed three-column
grid. Metrics accept Tabular/Summary; tables and bars require Summary and
show first-level groups, top 10/top 20 by selected count or measure.
Every component runs as the viewer with independent errors, no stored or
cached results. Public dashboards cannot be saved with private reports.

## API, UI and verification

Candidate CRUD/run routes and report fields use the existing error envelope,
NOT_FOUND for unknown/invisible IDs, x-source: candidate and traffic validation.
The Analytics lists, builder, run view and dashboard editor localize chrome
in en_US, de, fr, pt_BR and iw; formatting follows the viewer's locale.
SVG charts need no dependency and support RTL, themes and accessible labels.

Task 1 uses controller captures only; D43 statuses never improve merely
because candidate tests pass. Changelog review remains pending (G43-28).
Later tasks verify permission matrices, role totals against same-user SOQL,
tenant isolation, upgrade, repair, exact decimals, blank parents, hidden
editor round trips and date edges. The non-race CI performance target is
p95 below one second over 50,000 Opportunities with sharing, two groupings,
two measures and details. Full acceptance and Playwright run in CI only.

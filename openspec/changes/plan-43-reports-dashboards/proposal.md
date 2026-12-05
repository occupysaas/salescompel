# Change: plan-43-reports-dashboards

## Why

Sales teams need pipeline and ownership reports whose totals match the
records each viewer can read, plus dashboards collecting those results.
The [approved design](../../../docs/superpowers/specs/2026-12-03-plan-43-reports-dashboards-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-03-plan-43-reports-dashboards.md)
define scope. The [D43/G43 record](../../../docs/compat/plan-43-reports-dashboards.md)
carries reference evidence and the binding controller permission override.

## What Changes

- Add Tabular/Summary definitions for one object with parent paths,
  typed filters, grouped measures, exact totals and viewer-secured runs.
- Add Private/Public report and dashboard folders and five permissions;
  Standard User gets report run/create only, dashboard creation false.
- Add Metric/Table/BarChart dashboards, executed as the viewer without caches.
- Add repair hooks, candidate-only HTTP/OpenAPI and localized Analytics UI.
- Add focused security, upgrade and performance checks; acceptance in CI only.

## Capabilities

### New Capabilities

- `reports`: reports (`rpt-NN`), dashboards (`dsh-NN`), folders and
  permissions (`fld-NN`) in specs/reports/spec.md.

### Modified Capabilities

- Catalog: five Salesforce-named profile/permission-set permissions.
- Metadata deletion: preserve report meaning and dashboard placeholders.
- Application shell: Analytics routes under Sales, Service and Marketing.

## Impact

New reports/dashboards packages, sc_ui storage under forced tenant RLS,
one forward-only migration, permission seeds/backfill, metadata hooks,
candidate REST/OpenAPI, Vue and all five locale catalogs. Reuse Plan 42's
typed filter rules and Plan 29's SOQL execution/security. Plan 38 supplies
Opportunity data; future Reports API work maps stored definitions.

Task 1 supplies contracts only. Builder, hidden-field, dashboard-access and
date-label behavior remain assumed; release-note review was not performed.
The candidate-only API and every approved non-goal remain explicit G43 gaps.

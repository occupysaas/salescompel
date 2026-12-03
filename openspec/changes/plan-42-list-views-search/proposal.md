# Change: plan-42-list-views-search

## Why

Users need saved filtered lists and a search box that finds visible CRM
records across objects. Existing fixed lists cannot serve those workflows.
The [approved design](../../../docs/superpowers/specs/2026-12-03-plan-42-list-views-search-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-03-plan-42-list-views-search.md)
define the change. The controller's Task 1 rulings in the
[D42/G42 record](../../../docs/compat/plan-42-list-views-search.md)
override their conflicting wire details.

## What Changes

- Add a transactional PostgreSQL field search index, tenant backfill,
  readable-field matching and stable candidate relevance ranking.
- Add braces-only SOSL, GET search and GET parameterizedSearch; accept
  snippet/highlight as no-ops and refuse other unsupported clauses safely.
- Add saved Private/Everyone list views, built-ins, typed filters and the
  Salesforce-shaped list-view read resources, plus candidate-only writes.
- Add top-level SOQL FOR VIEW tracking and permission-filtered /recent.
- Add localized list view editing, header search, results and recent UI.
- Add focused security, upgrade and performance checks and CI-only
  unmodified-client/browser acceptance.

## Capabilities

### New Capabilities

- `search`: SOSL and parameterized search (`srch-NN`), saved list views
  (`lv-NN`) and recently viewed records (`rv-NN`).

### Modified Capabilities

- SOQL: top-level FOR VIEW acceptance and root-record view reporting.
- Catalog/permissions: Searchable and PermissionsManagePublicListViews.
- Application shell: saved lists, header search and recent navigation.

## Impact

Catalog, record write/delete paths, startup backfill, SOQL, REST/OpenAPI,
Vue, locale catalogs and compatibility clients. One forward-only migration
adds tenant-RLS index/list/recent storage and upgrades existing tenants.
Plan 30 must reindex undeletes; Plan 35 maps Metadata ListView onto the
shared store; Plan 43 reuses typed filter compilation.

Task 1 records supplied REST v65.0 trial observations; runtime implementation
and acceptance remain pending. D42-07 changelog review is assumed and pending
maintainer review; no web browsing was performed. Ranking, object scope,
no-echo messages and other G42 limits are explicit candidate choices.

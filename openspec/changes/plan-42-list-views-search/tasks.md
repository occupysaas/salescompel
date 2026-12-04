# Tasks: plan-42-list-views-search

Mirrors the [implementation plan](../../../docs/superpowers/plans/2026-12-03-plan-42-list-views-search.md).
The [controller rulings](../../../docs/compat/plan-42-list-views-search.md)
override conflicting task interfaces and expected tests. Only Task 1 is
complete here; no runtime or acceptance completion is implied.

- [x] 1. Observation and compatibility record: use controller probes,
  publish redacted D42-01–07, decisions, owned G42 gaps and this OpenSpec
  package; record changelog review as pending, not reviewed.
- [ ] 2. Catalog flag, permission, storage and migration: Searchable,
  Manage Public List Views, forced RLS, new/existing tenant upgrade.
- [ ] 3. Search index maintenance and backfill: same-transaction writes,
  cascade cleanup, field changes, startup backfill and rollback tests.
- [ ] 4. Search terms and execution: revised field types and phone/email
  tokens, leading wildcard empty, strict FLS, no-cap visible ranking.
- [ ] 5. SOSL, search and parameterizedSearch: braces only, safe errors,
  no-op snippet/highlight, RETURNING groups, raw q escaping, Id projection.
- [ ] 6. List views: typed filters, permissions, built-in names, observed
  describe/results, NULLS FIRST, limit clamp and offset errors.
- [ ] 7. FOR VIEW and recent: accept any valid top-level query including
  aggregates/relationships; record root identities only; pruning and access
  recheck. Replace old tests expecting those queries to be rejected.
- [ ] 8. Web list view picker/editor: saved selection, filters, sorting,
  columns, sharing, validation, localization, accessibility and RTL.
- [ ] 9. Web header search/results/recent: raw parameterizedSearch input,
  debounce/race guard, keyboard navigation and localized grouped results.
- [ ] 10. Black-box acceptance and performance: unmodified clients,
  restricted-user/security journeys, browser flows and benchmark; CI only.
- [ ] 11. Documentation and coordination: actual results and remaining
  gaps, Plan 30/35/43 integration, maintainer changelog review and final docs.

# Tasks: plan-43-reports-dashboards

Mirrors the [implementation plan](../../../docs/superpowers/plans/2026-12-03-plan-43-reports-dashboards.md).
The [D43 decision](../../../docs/compat/plan-43-reports-dashboards.md) overrides
Standard User's dashboard permission default in all later tasks. Task 1
records missing observations and release review as gaps, not completed probes.

- [x] 1. Observation and compatibility record: supplied controller captures,
  D43-01–06 evidence statuses, binding permission ruling, G43 gaps and OpenSpec.
- [x] 2. Storage, permissions and migration: forced tenant RLS, seed and
  existing-tenant upgrade with Standard User dashboard creation false.
- [x] 3. Report definitions, field paths and validation: limits and typed filters.
- [x] 4. Running reports: caller-secured AST execution, exact roll-up,
  full totals, truncated details, date edges and performance.
- [x] 5. Report store, folders and break rules: permission matrix,
  hidden-part preservation and metadata/report deletion repair.
- [x] 6. Dashboards: components, validation, viewer execution and placeholders.
- [x] 7. HTTP routes and OpenAPI: candidate CRUD/run/fields, safe errors,
  provenance and traffic validation.
- [x] 8. Web Analytics lists and report run view: routes, formatted results,
  localized hidden/truncation notices and grouped tables.
- [x] 9. Web report builder: paths, filters, measures, preview, hidden-state
  round trips, keyboard access and all five locales.
- [x] 10. Web dashboards: editor, metric/table/SVG bar rendering, RTL and themes.
- [x] 11. Black-box acceptance: same-role SOQL/report/dashboard totals,
  restricted-user flows and browser journey, CI only.
- [x] 12. Documentation and coordination: shipped behavior, local p95, pending CI verification,
  remaining gaps (including release-note review), and Plan 38 coordination draft.

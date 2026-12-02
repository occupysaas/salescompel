# Tasks: plan-38-opportunities

Mirrors [the implementation plan](../../../docs/superpowers/plans/2026-12-02-plan-38-opportunities.md).
Tasks 1–7 are implemented. Completion marks delivery, not Salesforce parity
or a passing acceptance run. Acceptance coverage is added; first run in CI
on plan-38-opportunities (not run yet). See the
[implementation record and remaining gaps](../../../docs/compat/plan-38-opportunities.md),
including G38-08: share-limited users can see path actions, with saves
enforced by the server.

- [x] 1. Observation and compatibility record: D38-01–07, G38 gaps,
  changelog review and this OpenSpec change; documentation-only, with live
  observation and remaining release-note verification explicitly pending.
- [x] 2. Catalog, storage, permissions, layout and migration: consume
  D38-01–04; seed objects/stages/layout/grants, upgrade tenants and describe
  the public API with provenance.
- [x] 3. Write hooks: stage rules, history and the single primary: consume
  D38-01/02/05/06; cover no-op updates, explicit Probability, rollback,
  forbidden writes and history field security.
- [x] 4. Sharing for opportunities: consume D38-04/07; enforce all query and
  write paths, role/account-share/rule access and implicit parent access.
- [x] 5. Web app: sales path, close dialog, related lists and tab: consume
  stage/describe metadata, enforce action permissions, localize and support
  keyboard/screen-reader use.
- [x] 6. Black-box acceptance steps: unmodified JSforce, simple-salesforce,
  CLI and English/Hebrew browser journeys; CI-only acceptance execution.
- [x] 7. Documentation and coordination: record actual checks and remaining
  gaps, update Plan 32 routing and Plan 37 conversion notes, and finish the
  plan's documentation.

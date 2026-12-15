# Tasks: plan-63-rollup-summary-fields

See the [implementation plan](../../../docs/superpowers/plans/2026-12-13-plan-63-rollup-summary-fields.md).

- [x] Write the plan-time record and this change.
- [x] Add roll-up definitions, their derivation and checks, and `RollupsOver` to the metadata catalog.
- [x] Classify definitions as supported, unsupported or invalid and check their filters.
- [x] Add `sc_setup.rollup_jobs` with row-level security.
- [x] Add the filter SQL, the lock helper and the calculation to the record service.
- [x] Keep roll-ups right on create, update, upsert and reparent.
- [x] Keep roll-ups right on delete, junction rows in a cascade included.
- [x] Keep roll-ups right on undelete and in load mode.
- [x] Add the recalculation job.
- [x] Run roll-up batches in turn with deploy jobs in the metadata worker.
- [x] Handle roll-ups in `schema field create` and `schema inspect`, and add `schema rollup recalculate`.
- [x] Serve the roll-ups endpoint, register it in the OpenAPI contracts and cover every read and write path.
- [x] Guard the fields and objects a roll-up names, and change and convert roll-ups.
- [x] Deploy and retrieve roll-up summary fields.
- [x] Report `rollup-not-live` in the dry run only for roll-ups SalesCompel does not calculate.
- [x] Show roll-ups read-only with a "Calculating" note in the app.
- [x] Add the client acceptance step and the browser step.
- [x] Finish the record, the upgrade notes and this change.

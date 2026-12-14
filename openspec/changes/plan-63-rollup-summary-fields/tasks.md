# Tasks: plan-63-rollup-summary-fields

See the [implementation plan](../../../docs/superpowers/plans/2026-12-13-plan-63-rollup-summary-fields.md).

- [ ] Write the plan-time record and this change.
- [ ] Add roll-up definitions, their derivation and checks, and `RollupsOver` to the metadata catalog.
- [ ] Classify definitions as supported, unsupported or invalid and check their filters.
- [ ] Add `sc_setup.rollup_jobs` with row-level security.
- [ ] Add the filter SQL, the lock helper and the calculation to the record service.
- [ ] Keep roll-ups right on create, update, upsert and reparent.
- [ ] Keep roll-ups right on delete, junction rows in a cascade included.
- [ ] Keep roll-ups right on undelete and in load mode.
- [ ] Add the recalculation job.
- [ ] Run roll-up batches in turn with deploy jobs in the metadata worker.
- [ ] Handle roll-ups in `schema field create` and `schema inspect`, and add `schema rollup recalculate`.
- [ ] Serve the roll-ups endpoint, register it in the OpenAPI contracts and cover every read and write path.
- [ ] Guard the fields and objects a roll-up names, and change and convert roll-ups.
- [ ] Deploy and retrieve roll-up summary fields.
- [ ] Report `rollup-not-live` in the dry run only for roll-ups SalesCompel does not calculate.
- [ ] Show roll-ups read-only with a "Calculating" note in the app.
- [ ] Add the client acceptance step and the browser step.
- [ ] Finish the record, the upgrade notes and this change.

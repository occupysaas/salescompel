# Tasks: plan-84-delta-load

See the [implementation plan](../../../docs/superpowers/plans/2026-12-22-plan-84-delta-load.md) and the [design](../../../docs/superpowers/specs/2026-12-21-plan-84-delta-load-design.md).

- [x] Observe the delta behaviors, write the compatibility record and this change.
- [x] Add `id_map.written_at` and keep it current on every load write.
- [x] Check the delta chain and refuse out-of-order or repeated deltas.
- [x] Apply rows: insert, update, unchanged, conflict, restore.
- [x] Apply deletions into the recycle bin and report deletion gaps and maybe-deleted rows.
- [x] Load files and links of a delta.
- [x] Reconcile a delta and, with `--base`, base plus delta.
- [x] Answer a remapped source ID with a 404 naming the new ID.
- [x] Update the load, reconcile and compatibility guides.
- [ ] Run the local checks and an independent review.

# Tasks: plan-84-delta-load

See the [implementation plan](../../../docs/superpowers/plans/2026-12-22-plan-84-delta-load.md) and the [design](../../../docs/superpowers/specs/2026-12-21-plan-84-delta-load-design.md).

- [ ] Observe the delta behaviors, write the compatibility record and this change.
- [ ] Add `id_map.written_at` and keep it current on every load write.
- [ ] Check the delta chain and refuse out-of-order or repeated deltas.
- [ ] Apply rows: insert, update, unchanged, conflict, restore.
- [ ] Apply deletions into the recycle bin and report deletion gaps and maybe-deleted rows.
- [ ] Load files and links of a delta.
- [ ] Reconcile a delta and, with `--base`, base plus delta.
- [ ] Answer a remapped source ID with a 404 naming the new ID.
- [ ] Update the load, reconcile and compatibility guides.
- [ ] Run the local checks and an independent review.

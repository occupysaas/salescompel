# Tasks: plan-83-delta-extraction

See the [implementation plan](../../../docs/superpowers/plans/2026-12-19-plan-83-delta-extraction.md).

- [x] Read the public replication pages and write the compatibility record and this change.
- [x] Add bundle format 1.1: `coveredUntil`, `delta`, the `deleted/` folder, a manifest-only reader and a resumable writer.
- [x] Save the extraction's state after every object and continue from it with `--resume`.
- [x] Extract a delta with `--since`: changed records, deleted records, files, links and deletion gaps.
- [x] Report a delta in the dry run, compare it with `--base`, and refuse it in load and reconcile.
- [x] Update the extract, bundle format, dry run and reason code guides.
- [x] Run the local checks and an independent review.

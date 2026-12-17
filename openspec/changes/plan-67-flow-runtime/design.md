# Design: plan-67-flow-runtime

The full approved design is
[Plan 67](../../../docs/superpowers/specs/2026-12-16-plan-67-flow-runtime-design.md).
The [compatibility record](../../../docs/compat/plan-67-flow-runtime.md)
provides the observations (1–14), the D67-xxa decisions that refine the
design, the gaps G67-01…09 and the open questions.

## Maintainer decisions (2026-12-16)

- One interpreter over a checked graph; interviews of a call run in lockstep
  so record elements are bulkified now, because Plan 68 needs it.
- Flow record access goes only through `records.Automation`, so every write
  runs the Plan 65 save order and counts against its limits.
- Task 1 ran on the reference org before planning; where it contradicted the
  design (a fault connector catches a limit its element would reach), the
  observation wins and the record says so.

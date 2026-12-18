# Design: plan-69-after-save-flows

The binding design is
[docs/superpowers/specs/2026-12-17-plan-69-after-save-flows-design.md](../../../docs/superpowers/specs/2026-12-17-plan-69-after-save-flows-design.md),
as changed by the decisions in
[docs/compat/plan-69-after-save-flows.md](../../../docs/compat/plan-69-after-save-flows.md)
(D69-01a to D69-07a). In short: one interview per flow and record in a
`"*"` slot of the after-save-flows stage, each record element charged once
per chunk (approach B); a record's second save in a transaction runs no
record-triggered flow; record-element faults keep the element's error code.

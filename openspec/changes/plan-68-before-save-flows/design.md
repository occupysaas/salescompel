# Design: plan-68-before-save-flows

The binding design is
[docs/superpowers/specs/2026-12-17-plan-68-before-save-flows-design.md](../../../docs/superpowers/specs/2026-12-17-plan-68-before-save-flows-design.md),
as changed by the decisions in
[docs/compat/plan-68-before-save-flows.md](../../../docs/compat/plan-68-before-save-flows.md)
(D68-01a to D68-08a). In short: one interview per record in a `"*"` slot of
the before-save-flows stage (approach B); flows ordered 1–1,000, then
unordered, then 1,001–2,000; system context; no flow on a roll-up master
save (issue 156 later added it).

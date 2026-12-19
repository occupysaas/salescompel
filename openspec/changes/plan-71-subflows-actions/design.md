# Design: plan-71-subflows-actions

The binding design is
[docs/superpowers/specs/2026-12-18-plan-71-subflows-actions-design.md](../../../docs/superpowers/specs/2026-12-18-plan-71-subflows-actions-design.md),
as changed by the plan's "Refinements of the spec" and by the decisions in
[docs/compat/plan-71-subflows-actions.md](../../../docs/compat/plan-71-subflows-actions.md)
(D71-01a to D71-06a). In short: a failed subflow always fails its parent;
flow mail is a `sc_flow.email_outbox` row written in the flow's transaction
and sent by leased workers; failures go to a sink bound to the transaction, which
`Store.withinTx` flushes after commit or rollback into
`sc_flow.interview_failures`.

# Design: plan-70-scheduled-flows

The binding design is
[docs/superpowers/specs/2026-12-18-plan-70-scheduled-flows-design.md](../../../docs/superpowers/specs/2026-12-18-plan-70-scheduled-flows-design.md),
as changed by the decisions in
[docs/compat/plan-70-scheduled-flows.md](../../../docs/compat/plan-70-scheduled-flows.md)
(D70-01a to D70-05a). In short: scheduled work lives in
`sc_flow.scheduled_items`, written through the save's unit; leased workers
in `serve` claim it tenant by tenant and run it in batches through `run.Run`
under the definition's active version, as the user who queued it; failed
interviews retry 15, 30, 60, 120 and 240 minutes later.

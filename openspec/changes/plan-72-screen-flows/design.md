# Design: plan-72-screen-flows

The binding design is
[docs/superpowers/specs/2026-12-19-plan-72-screen-flows-design.md](../../../docs/superpowers/specs/2026-12-19-plan-72-screen-flows-design.md),
as changed by the plan's "Refinements of the spec" and by the decisions in
[docs/compat/plan-72-screen-flows.md](../../../docs/compat/plan-72-screen-flows.md).
In short: a run is a `sc_flow.interviews` row with a revision; each request
locks it, runs to the next screen and saves in one transaction; the browser
gets only the description of the current screen.

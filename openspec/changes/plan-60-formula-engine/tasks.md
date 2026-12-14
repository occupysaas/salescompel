# Tasks: plan-60-formula-engine

See the [implementation plan](../../../docs/superpowers/plans/2026-12-13-plan-60-formula-engine.md).

- [x] Capture reference results and compile diagnostics in a reproducible corpus.
- [x] Parse expressions with positions and observed operator precedence.
- [x] Bind metadata, check types and limits, and detect formula cycles.
- [x] Emit PostgreSQL expressions carrying a typed value and error flag.
- [x] Implement logical, numeric, text and date functions.
- [x] Resolve stored rows and evaluate transient batches in the caller's transaction.
- [x] Exercise the recorded cases and document compatibility gaps.

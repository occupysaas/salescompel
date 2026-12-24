# Plan 122 — Apex resource limits and isolation

Issue: [#218](https://github.com/occupysaas/salescompel/issues/218)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 109](plan-109-apex-interpreter.md) ([#205](https://github.com/occupysaas/salescompel/issues/205))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Apex is customer code running in a shared server. [Plan 19](../compat/plan-19-apex-execution-feasibility.md) recorded heap accounting and hostile programs as production blockers.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Heap accounting that matches Salesforce's limit closely enough, and a hard cap that protects the server.
- CPU time and wall-clock caps per transaction, and per-tenant concurrency limits.
- A review of every way Apex can reach the host (files, network, other tenants), with tests that try each.
- The security review section for Apex in `docs/compat/plan-48-security-review.md`'s format.

## Out of scope

- Async limits (Plan 116).

## Code areas

Likely to touch:

- `internal/apex`
- `docs/compat/plan-122-apex-isolation.md`

## Risks

- Go has no per-goroutine memory limit: the design may need a separate process per tenant or per transaction.

## Decisions needed

- Whether Apex runs in-process or in a separate worker process.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Lower every cap through a setting, so a test reaches it in milliseconds.
- Tests that really exhaust memory or CPU depend on the machine. Run them only with `TIMING_TESTS=1` on a dedicated server.
- If the design uses processes, reuse one started process for the cases that don't kill it.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-122-apex-isolation-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-122-apex-isolation.md`
5. OpenSpec change: `openspec/changes/plan-122-apex-isolation/`
6. Branch on your fork: `plan-122-apex-isolation`. The pull request says `Closes #<issue>`.

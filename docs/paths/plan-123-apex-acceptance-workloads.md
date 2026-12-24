# Plan 123 — Open-source Apex as acceptance workloads

Issue: [#219](https://github.com/occupysaas/salescompel/issues/219)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 114](plan-114-apex-tests.md) ([#210](https://github.com/occupysaas/salescompel/issues/210))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Synthetic tests can't show that real code runs. Open-source Apex libraries, deployed unmodified with their own test classes, are the closest thing to a real org that CI can run.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Deploy and run the tests of [soql-lib](https://github.com/beyond-the-cloud-dev/soql-lib) and at least one widely used trigger framework, unmodified, in CI acceptance.
- Record which pass, and file gaps for the rest.

## Out of scope

- Changing the libraries; they run as black boxes and none of their code is reused (licences need attribution, see the parity roadmap).

## Code areas

Likely to touch:

- `compat/clients/`, `ci/`
- `docs/compat/plan-123-apex-acceptance-workloads.md`

## Decisions needed

- Which libraries and which pinned versions.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Give the workloads their own acceptance group, selected by changes to `internal/apex` and the packages it runs on, such as `internal/soql` and `internal/records`. Most other changes then don't wait for them.
- Cache the pinned sources. If one library takes more than about 15 minutes, give each library its own job.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-123-apex-acceptance-workloads-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-123-apex-acceptance-workloads.md`
5. OpenSpec change: `openspec/changes/plan-123-apex-acceptance-workloads/`
6. Branch on your fork: `plan-123-apex-acceptance-workloads`. The pull request says `Closes #<issue>`.

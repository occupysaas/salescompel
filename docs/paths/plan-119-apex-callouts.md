# Plan 119 — Apex callouts

Issue: [#215](https://github.com/occupysaas/salescompel/issues/215)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 110](plan-110-apex-database.md) ([#206](https://github.com/occupysaas/salescompel/issues/206)), [Plan 104](plan-104-named-credentials-callouts.md) ([#200](https://github.com/occupysaas/salescompel/issues/200))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Apex integrations call other systems with `Http` and Named Credentials.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `Http`, `HttpRequest`, `HttpResponse`, with `callout:` Named Credential endpoints from Plan 104.
- Callout limits and the rule against callouts after uncommitted DML.
- `Test.setMock` with `HttpCalloutMock`, and `WebServiceMock`.

## Out of scope

- Continuations.
- `WSDL2Apex`.

## Code areas

Likely to touch:

- `internal/apex`
- `docs/compat/plan-119-apex-callouts.md`

## Risks

- Outbound network access from customer code: reuse Plan 104's address rules.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Use mocks and local listeners. Inject the timeout, so no test waits for a real one.
- Plan 104 tests the address rules. Check here once that Apex goes through them.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-119-apex-callouts-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-119-apex-callouts.md`
5. OpenSpec change: `openspec/changes/plan-119-apex-callouts/`
6. Branch on your fork: `plan-119-apex-callouts`. The pull request says `Closes #<issue>`.

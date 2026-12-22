# Plan 112 — Apex standard library: core classes

Issue: [#208](https://github.com/occupysaas/salescompel/issues/208)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 109](plan-109-apex-interpreter.md) ([#205](https://github.com/occupysaas/salescompel/issues/205))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Real code calls the standard library on almost every line. This covers the classes nearly every org uses.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `String`, `Integer`, `Long`, `Double`, `Decimal`, `Boolean`, `Id`, `Blob`, `Math`.
- `Date`, `Datetime` and `Time`, with the user's time zone and locale.
- `System` (`debug`, `assert*`, `now`, `today`), `Limits`, `UserInfo`, `Crypto` and `EncodingUtil` (the common methods).
- Collection methods not already in Plan 109.

## Out of scope

- JSON, Schema and dynamic Apex (Plan 113).

## Code areas

Likely to touch:

- `internal/apex`
- `docs/compat/plan-112-apex-system-library.md`

## Risks

- The library is large: list what is implemented and refuse the rest at compile time with a clear error, so nothing runs half-supported.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Tables of input and expected output, in parallel, without a database.
- Pass the clock, time zone and locale in, so tests need no users for them.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-112-apex-system-library-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-112-apex-system-library.md`
5. OpenSpec change: `openspec/changes/plan-112-apex-system-library/`
6. Branch on your fork: `plan-112-apex-system-library`. The pull request says `Closes #<issue>`.

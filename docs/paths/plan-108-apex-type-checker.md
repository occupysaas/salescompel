# Plan 108 — Apex type checking and symbol resolution

Issue: [#204](https://github.com/occupysaas/salescompel/issues/204)

## Track and dependencies

- **Track:** X — Apex
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 106](plan-106-apex-parser.md) ([#202](https://github.com/occupysaas/salescompel/issues/202))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Apex is statically typed: a deploy fails on a misspelled field or a wrong argument. Without a type checker SalesCompel would accept code that Salesforce rejects, and couldn't resolve method overloads at run time.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Symbol tables across a tenant's classes: inheritance, interfaces, virtual and abstract members, inner classes, statics and visibility.
- sObject types and fields from the tenant's catalog, including relationship paths and polymorphic lookups.
- Built-in types (primitives, collections, `Id`, `Object`) and the signatures of the standard library the later plans implement.
- Overload resolution, implicit conversions and the compile errors Salesforce gives for each failure.

## Out of scope

- Standard library behavior (Plans 112, 113).
- Running anything.

## Code areas

Likely to touch:

- `internal/apex`, `internal/metadata`
- `docs/compat/plan-108-apex-type-checker.md`

## Risks

- Changing a field or class can break other classes: the design says when classes are rechecked.

## Decisions needed

- How the standard library's signatures are declared so later plans can add to them.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Check types against an in-memory catalog, with parallel corpus files. Only the step that loads a tenant's catalog needs a database.
- Test rechecking by counting which classes are checked again.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-108-apex-type-checker-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-108-apex-type-checker.md`
5. OpenSpec change: `openspec/changes/plan-108-apex-type-checker/`
6. Branch on your fork: `plan-108-apex-type-checker`. The pull request says `Closes #<issue>`.

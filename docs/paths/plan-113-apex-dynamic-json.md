# Plan 113 — Dynamic Apex, Schema and JSON

Issue: [#209](https://github.com/occupysaas/salescompel/issues/209)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 110](plan-110-apex-database.md) ([#206](https://github.com/occupysaas/salescompel/issues/206))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Trigger frameworks and integrations rely on describe calls, dynamic queries and JSON. Without them most frameworks can't load.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `Schema` describe (`getGlobalDescribe`, `DescribeSObjectResult`, `DescribeFieldResult`, `SObjectType`, `SObjectField`).
- `Database.query`, `Database.countQuery` and dynamic SOSL, with bind maps; `sObject.get`, `put` and `getSObject`.
- `JSON.serialize`, `deserialize`, `deserializeUntyped`, `JSONGenerator` and `JSONParser`.
- `Type.forName` and `newInstance`.

## Out of scope

- Reflection beyond `Type`.

## Code areas

Likely to touch:

- `internal/apex`
- `docs/compat/plan-113-apex-dynamic-json.md`

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Describe, JSON and `Type` cases run against an in-memory catalog and fake host, in parallel.
- Use the database for a few dynamic SOQL and SOSL cases on one tenant.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-113-apex-dynamic-json-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-113-apex-dynamic-json.md`
5. OpenSpec change: `openspec/changes/plan-113-apex-dynamic-json/`
6. Branch on your fork: `plan-113-apex-dynamic-json`. The pull request says `Closes #<issue>`.

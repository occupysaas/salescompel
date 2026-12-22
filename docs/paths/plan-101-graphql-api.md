# Plan 101 — GraphQL API

Issue: [#197](https://github.com/occupysaas/salescompel/issues/197)

## Track and dependencies

- **Track:** I — Integration surfaces (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 99](plan-99-ui-api-records.md) ([#195](https://github.com/occupysaas/salescompel/issues/195))
- **Roadmap:** §5 item 9 ([#93](https://github.com/occupysaas/salescompel/issues/93)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Salesforce's GraphQL API lets a client fetch exactly the records and fields it needs in one request. LWC and newer integrations use it.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `/services/data/v65.0/graphql` with the `uiapi` query: records with filters, ordering, paging and relationships, aggregates and `objectInfos`.
- Introspection, so clients and code generators can read the schema.
- Errors, limits and field-level security as Salesforce applies them.

## Out of scope

- Mutations, unless the design finds them small (a later plan otherwise).

## Code areas

Likely to touch:

- `internal/soql`, `internal/platform`
- a new GraphQL package
- `docs/compat/plan-101-graphql-api.md`

## Risks

- A per-tenant schema built from the catalog must stay fast and cached.

## Decisions needed

- Which GraphQL library, if any, and how queries translate to the SOQL engine.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Parse, validate and build the schema from an in-memory catalog, in parallel and without a database. Most cases fit there.
- Run the execution cases as subtests on one seeded tenant.
- A check that the schema stays fast is a timing test, so it runs only with `TIMING_TESTS=1`. Prove caching by counting builds instead.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-101-graphql-api-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-101-graphql-api.md`
5. OpenSpec change: `openspec/changes/plan-101-graphql-api/`
6. Branch on your fork: `plan-101-graphql-api`. The pull request says `Closes #<issue>`.

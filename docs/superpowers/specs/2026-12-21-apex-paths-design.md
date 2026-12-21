# Apex paths: Plans 106–123

Status: requested by the maintainer, 2026-12-21. Short design.

## Intent

Roadmap §5 item 6 (Apex) was held back when items 7–9 became Plans 88–105,
because it is large. The maintainer then asked for it to be split as well.
Like Plans 60–105, these are scheduled ahead of the first release and never
hold it up.

Vote: [#90](https://github.com/occupysaas/salescompel/issues/90). It closes
with this change, and `demand-tally` still counts its votes. Budget: 25–48
plans ([estimates](../../plans/2026-12-12-parity-roadmap-and-estimates.md#plans-to-parity)).

## What exists

- [Plan 19](../../compat/plan-19-apex-execution-feasibility.md) ran a bounded
  synthetic subset in `internal/compat/apex`: a hand-written parser and tree
  interpreter with budgets, a staged host and rollback. Decision: continue,
  for that subset only. It listed the production blockers: the full language
  and types, static checking, metadata and version resolution, sharing, CRUD
  and field-level security, trigger ordering, heap accounting and hostile-code
  isolation, and database integration.
- ApexClass and ApexTrigger are stored and reported `apex-not-run`.
- The save pipeline (Plan 65) has the stages where triggers run, and Flow
  (Plans 66–72) has the actions an invocable method plugs into.

## Approaches

1. **A sequential core, then independent features (chosen).** Parser → type
   checker → execution core → database → triggers is a hard chain: each needs
   the one before. Once the execution core and database access exist, the
   standard library, tests, async, web services, invocable methods, callouts,
   email and events touch different parts and can run in parallel.
2. **Grow Plan 19's experiment feature by feature.** Its grammar is
   case-sensitive and deliberately differs from Apex, and it has no type
   checker. Plan 19 itself says not to promote it. Rejected as the base; it
   stays the reference for the architecture choice.
3. **One very large runtime plan.** Too big to review, and it leaves
   contributors idle. Rejected.

## The split

| Track | Plans |
|---|---|
| X — Apex | 106 Parser and runtime architecture → 108 Type checking → 109 Execution core → 110 SOQL, SOSL and DML → 111 Triggers |
| X, independent | 107 Storage and deploy (needs 106); 112 Core library (needs 109); 122 Limits and isolation (needs 109); 113 Dynamic Apex and JSON, 114 Tests and coverage, 115 Anonymous Apex and logs, 116 Async Apex, 117 Web services, 118 Invocable Apex, 120 Email (each needs 110); 119 Callouts (needs 110 and 104); 121 Platform events (needs 111 and 93); 123 Open-source workloads (needs 114) |

18 plans, below the 25–48 budget on purpose. The standard library and the
gaps that real code finds will need more plans, which get added as the core
lands. Plans 106, 108, 109, 110, 111, 114, 116 and 122 are **Full**. Only Plan
106 needs nothing open. Issues are #202–#219.

## Decisions

- **Scheduled ahead of the first release** (maintainer, 2026-12-21).
- **Vote issue #90 closes** with a comment linking the plans.
- **New label `track:x`**. *(Call made in drafting.)*
- **The runtime architecture is decided in Plan 106's design**, building on
  Plan 19's comparison, not in this split. *(Call made in drafting.)*
- **A new `internal/apex` package**, not Plan 19's experiment code.
  *(Call made in drafting.)*
- **`@AuraEnabled` stays with roadmap item 11** (LWC and Aura).
  *(Call made in drafting.)*
- **Isolation is its own plan (122)** so it gets a full security review,
  separate from making code run. *(Call made in drafting.)*

## Risks

- **Clean room.** This is where copying is most tempting. The grammar comes
  from the public documentation, never from a third-party grammar or
  Salesforce's compiler or language server (CLEAN_ROOM.md).
- **Running customer code on a shared server.** Until Plan 122 merges, Apex
  must not be advertised as safe for untrusted tenants.
- **Reference org.** Observations need a Developer Edition org with Apex; the
  trial org expires on 2027-01-03.
- **The chain is long.** Five sequential Full plans set the pace of the whole
  item; most parallel work can't start until Plan 110 merges.

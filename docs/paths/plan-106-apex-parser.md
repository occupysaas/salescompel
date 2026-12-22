# Plan 106 — Apex parser and runtime architecture

Issue: [#202](https://github.com/occupysaas/salescompel/issues/202)

## Track and dependencies

- **Track:** X — Apex
- **Size:** Full (needs its own design first)
- **Needs:** none open
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Every other Apex plan needs source it can read. [Plan 19](../compat/plan-19-apex-execution-feasibility.md) parsed a small synthetic subset with a hand-written parser and recommended keeping that approach for the next step; it didn't parse real classes, and it treated keywords as case-sensitive, which Apex doesn't.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- A parser for the whole Apex language: classes, interfaces, enums, inner classes, triggers, annotations, generics of the built-in collections, inline SOQL and SOSL, and every statement and expression form.
- Case-insensitive keywords and identifiers, and error messages with line and column, in the shape deploy results report.
- The runtime architecture for the plans after it, written down in this plan's design: interpreter, bytecode or transpilation, building on Plan 19's comparison.
- A corpus of independently written test classes that the parser must accept or reject.

## Out of scope

- Type checking (Plan 108).
- Running anything (Plan 109).

## Code areas

Likely to touch:

- a new `internal/apex` package (Plan 19's `internal/compat/apex` is the experiment, not the base)
- `docs/compat/plan-106-apex-parser.md`

## Risks

- Clean room: write the grammar from the public Apex documentation. Don't copy a third-party grammar (for example an ANTLR Apex grammar) or read Salesforce's compiler or language-server code (CLEAN_ROOM.md).

## Decisions needed

- Interpreter, bytecode or transpilation, and why.
- Which API version's language the parser targets first.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- The corpus is files read by parallel subtests in `internal/apex`. It needs no database or server.
- Keep a short fuzz seed corpus in the normal run. Longer fuzzing is run by hand.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-106-apex-parser-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-106-apex-parser.md`
5. OpenSpec change: `openspec/changes/plan-106-apex-parser/`
6. Branch on your fork: `plan-106-apex-parser`. The pull request says `Closes #<issue>`.

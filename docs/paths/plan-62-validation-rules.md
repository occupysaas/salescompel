# Plan 62 — Validation rules enforced

Issue: [#110](https://github.com/occupysaas/salescompel/issues/110)

## Track and dependencies

- **Track:** F — Formulas (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 60](plan-60-formula-engine.md)
- **Roadmap:** §5 item 1 ([#85](https://github.com/occupysaas/salescompel/issues/85)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Validation rules are stored inactive today, which the first release reports as the blocker `validation-rule-inactive`. Orgs rely on them to keep data clean, and an import that silently stops enforcing them is one of the roadmap's anti-goals.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Active validation rules run on every write that goes through the record service: REST, Composite, Collections, Bulk, the app and Metadata-driven loads, with the documented `FIELD_CUSTOM_VALIDATION_EXCEPTION` error and error location (top of page or a field).
- `ISNEW`, `ISCHANGED` and `PRIORVALUE`, which only make sense on a write.
- Partial success and all-or-none behave as documented when a rule fails some rows.
- What a data load does with validation rules, decided in the design and stated in the load guide (Salesforce runs them on loads).
- Deploy and retrieve of `ValidationRule`, activation, and an admin page to list, create, edit and activate rules, with the syntax check.
- The dry run stops reporting `validation-rule-inactive` for rules the engine accepts.

## Out of scope

- Where validation rules sit relative to other automation in one save (Plan 65 places them in the full order).

## Code areas

Likely to touch:

- `internal/records` (write path, `validation.go`), `internal/formula`
- `internal/metadeploy`, `internal/load`, `internal/dryrun`, `web/src/`
- `docs/compat/plan-62-validation-rules.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- Whether a data load runs validation rules by default, given the load must also accept historical data that today's rules would reject.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-62-validation-rules-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-62-validation-rules.md`
5. OpenSpec change: `openspec/changes/plan-62-validation-rules/`
6. Branch on your fork: `plan-62-validation-rules`. The pull request says `Closes #<issue>`.

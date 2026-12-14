# Plan 76 — Lead assignment rules

Issue: [#124](https://github.com/occupysaas/salescompel/issues/124)

## Track and dependencies

- **Track:** H — Other automation (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 65](plan-65-order-of-execution.md)
- **Roadmap:** §5 item 3 ([#87](https://github.com/occupysaas/salescompel/issues/87)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Web-to-lead and imported leads are routed by assignment rules. Without them every new lead stays with whoever created it.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `AssignmentRules` for Lead: one active rule, ordered entries with criteria or formulas, assignment to a user or queue, and optional notification email.
- The `Sforce-Auto-Assign` REST header, the SOAP `AssignmentRuleHeader` where SOAP exists, and the app's "Assign using active assignment rule" checkbox.
- Running at its documented point in the order of execution.
- Deploy, retrieve and activation; the dry run reports assignment rules by what runs.

## Out of scope

- Case assignment rules and escalation rules: they need Case, which belongs to Service Cloud (roadmap item 14).

## Code areas

Likely to touch:

- `internal/records`, `internal/metadeploy`, `internal/platform`, `web/src/`
- `docs/compat/plan-76-lead-assignment-rules.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-76-lead-assignment-rules-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-76-lead-assignment-rules.md`
5. OpenSpec change: `openspec/changes/plan-76-lead-assignment-rules/`
6. Branch on your fork: `plan-76-lead-assignment-rules`. The pull request says `Closes #<issue>`.

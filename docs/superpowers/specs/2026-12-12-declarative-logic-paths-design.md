# Declarative logic paths: Plans 60–77

Status: approved by the maintainer, 2026-12-12. Short design.

## Intent

Every open `path` item is claimed. Roadmap §5 items 1–3 (formulas, validation
rules and roll-ups; common Flow and the order of execution; the remaining
declarative automation) are the most valuable next work: they unblock the
most existing orgs, and Flow and Apex depend on them. This turns them into
claimable items now, ahead of the first release, which they never hold up.

Votes: [#85](https://github.com/occupysaas/salescompel/issues/85),
[#86](https://github.com/occupysaas/salescompel/issues/86),
[#87](https://github.com/occupysaas/salescompel/issues/87). Budget: 20–34
plans for the three items ([estimates](../../plans/2026-12-12-parity-roadmap-and-estimates.md#plans-to-parity)).

## What exists

- Formula and roll-up summary fields are stored, not calculated
  (`internal/fieldtype`, `storedOnly`). Validation rules and flows are stored
  inactive, and the dry run reports `formula-not-live`, `rollup-not-live`,
  `validation-rule-inactive`, `flow-inactive`, `automation-inactive` and
  `duplicate-rule-inactive`.
- Every write goes through one record service with per-object hooks
  (`internal/records/hooks.go`), the seam roadmap §6 kept for automation.
- Plan 20 (Flow feasibility) has a design and no code.

## Approaches

1. **Foundations first, then fan out (chosen).** One formula engine (60), one
   save pipeline (65) and one Flow runtime (67) that every later plan builds
   on. Plans 60, 63 and 66 need nothing open, so three people can start at
   once, and most later items are independent.
2. **One plan per Salesforce feature, each self-contained.** More parallel at
   first, but validation rules, formula fields, Flow and Workflow Rules would
   each grow their own evaluator and their own idea of save order. Rejected.
3. **Item by item, sequentially.** Simplest to coordinate, but leaves
   contributors idle while item 1 finishes. Rejected.

## The split

| Track | Plans |
|---|---|
| F — Formulas | 60 Formula engine → 64 Default values, globals, remaining functions; 61 Formula fields, 62 Validation rules, 63 Roll-up summary fields (independent) |
| G — Order of execution and Flow | 65 Order of execution → 67 Flow runtime → 68 Before-save flows → 69 After-save flows → 70 Scheduled flows; 66 Flow storage and activation, 71 Subflows and actions (independent) |
| H — Other automation (each independent) | 72 Screen flows, 73 Workflow Rules, 74 Process Builder, 75 Approval processes, 76 Lead assignment rules, 77 Duplicate and matching rules |

18 plans, at the low end of the 20–34 budget; the rest is reserve. Plans 60,
65, 67, 72 and 75 are **Full** and need their own design first. Dependencies
are in each brief and the [paths README](../../paths/README.md).

## Decisions

- **Escalation rules move to roadmap item 14** (Service Cloud), with Case
  assignment rules, because they only apply to Case, which SalesCompel does
  not have (maintainer, 2026-12-12).
- **Scheduled ahead of the first release** by maintainer decision. They never
  hold up the release.
- New track labels: `track:f`, `track:g`, `track:h`. *(Call made in drafting.)*
- Outbound messages, Apex actions, platform events and custom components in
  screens stay with their later roadmap items. *(Call made in drafting.)*

## Risks

- The reference trial org expires on 2027-01-03, and Task 1 of the Flow plans
  needs an org with Flow. A Developer Edition org is the planned replacement.
- `internal/demand/map.json` still titles item 3 with "escalation"; update it
  in the next code change that touches the map.

# Plan 86 — Custom Error elements in record-triggered flows

Issue: [#158](https://github.com/occupysaas/salescompel/issues/158)

## Track and dependencies

- **Track:** G — Order of execution and Flow (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 69](plan-69-after-save-flows.md)
- **Roadmap:** §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Admins use the Custom Error element to stop a save with their own message, often instead of a validation rule. Plans 68 and 69 refuse any flow that contains one at activation (G68-01, G69-01), so an org that uses them can't activate those flows here.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Activation accepts Custom Error elements in before-save and after-save flows. Plan 87 extends this to before-delete flows.
- At run time, the element fails the triggering record with Salesforce's observed shape. Plan 68 observed `FIELD_CUSTOM_VALIDATION_EXCEPTION`, the element's message and `fields: []` for a before-save flow. Task 1 also observes field-level errors (`isFieldError`), several messages in one element, the after-save shape, and bulk and partial-success behavior.
- Rollback: an error from an after-save flow rolls back what that flow and earlier flows wrote, as an unhandled fault does (D69-05a).
- The dry run stops reporting these flows as `flow-inactive`.

## Out of scope

- Custom errors in screen flows (Plan 72).

## Code areas

Likely to touch:

- `internal/flow` (checker), `internal/flow/run` (before-save and after-save slots), `internal/dryrun`
- `docs/compat/plan-86-flow-custom-errors.md`

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with Flow (a Developer Edition org works). If none is available, follow the documentation and Plan 68's observation 1c, and log the gap.

## Decisions needed

- Whether a field-level custom error lists the field in `fields`, and whether several errors from one element arrive as one error or several.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-86-flow-custom-errors-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-86-flow-custom-errors.md`
5. OpenSpec change: `openspec/changes/plan-86-flow-custom-errors/`
6. Branch on your fork: `plan-86-flow-custom-errors`. The pull request says `Closes #<issue>`.

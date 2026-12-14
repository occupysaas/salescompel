# Plan 72 — Screen flows

Issue: [#120](https://github.com/occupysaas/salescompel/issues/120)

## Track and dependencies

- **Track:** H — Other automation (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design before planning)
- **Needs:** [Plan 67](plan-67-flow-runtime.md)
- **Roadmap:** §5 item 3 ([#87](https://github.com/occupysaas/salescompel/issues/87)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Screen flows are guided forms that users run from a record page, a button or the app's navigation. They are the remaining Flow type that small orgs use most.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- A screen flow runtime in the app: the standard screen components (text, number, date, picklist, checkbox, lookup, display text), navigation (next, previous, finish), and validation.
- Launching a screen flow from a record page with `recordId`, from a quick action and from a URL.
- Pausing and resuming where the flow allows it.
- Localized and accessible, following [docs/ui-ux.md](../ui-ux.md).

## Out of scope

- Custom Lightning components inside screens (roadmap item 11).

## Code areas

Likely to touch:

- `internal/flow`, `internal/platform` (screen flow API), `web/src/`
- `docs/compat/plan-72-screen-flows.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- The wire shape between the app and the runtime, since Salesforce's own is internal.
- Which screen components are in scope.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation. This plan is **Full**: write its design and get it approved before planning.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-72-screen-flows-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-72-screen-flows.md`
5. OpenSpec change: `openspec/changes/plan-72-screen-flows/`
6. Branch on your fork: `plan-72-screen-flows`. The pull request says `Closes #<issue>`.

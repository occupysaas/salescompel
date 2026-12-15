# Plan 71 — Subflows, core actions and flow errors

Issue: [#119](https://github.com/occupysaas/salescompel/issues/119)

## Track and dependencies

- **Track:** G — Order of execution and Flow (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 69](plan-69-after-save-flows.md)
- **Roadmap:** §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Real flows call other flows, send email and post notifications, and admins need to see why a flow failed. Without these, many flows that pass the element check still can't be activated.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Subflows with input and output variables.
- Core actions that SalesCompel can run: send email (through Plan 52's outbound email), email alerts, create a task, and others the design picks from the documentation.
- Flow error emails to the flow's last modifier or the configured recipient, as documented.
- A flow run log in the app: failed interviews, the element that failed and the error.

## Out of scope

- Apex actions, external services and platform events, which come with later roadmap items.

## Code areas

Likely to touch:

- `internal/flow`, `internal/records`, outbound email from Plan 52, `web/src/`
- `docs/compat/plan-71-subflows-actions.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Seams from Plan 52

Plan 52's outbound email is built for this reuse. `mail.Sender` (`internal/mail`) is the transport, and `Store.SendEmail` (`internal/platform`) is the one entry that checks the transport, the Send Email permission and the daily allowance, then sends and optionally logs in one transaction. A Flow Send Email action calls `Store.SendEmail` rather than `mail.Sender` directly. See the [Plan 52 record](../compat/plan-52-activity-email.md).

## Decisions needed

- Which core actions are in scope; the rest stay stored, not enforced.
- If Plan 52 (outbound email) hasn't merged, email actions stay stored, not enforced, and the record lists the gap.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-71-subflows-actions-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-71-subflows-actions.md`
5. OpenSpec change: `openspec/changes/plan-71-subflows-actions/`
6. Branch on your fork: `plan-71-subflows-actions`. The pull request says `Closes #<issue>`.

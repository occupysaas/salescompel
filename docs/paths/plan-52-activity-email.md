# Plan 52 — Outbound email from activities

Status: implemented on branch `plan-52-activity-email`; candidate acceptance runs in CI on the pull request. [Decisions, gaps and operator guide](../compat/plan-52-activity-email.md).

Issue: [#59](https://github.com/occupysaas/salescompel/issues/59)

## Track and dependencies

- **Track:** C — CRM objects (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 40](plan-40-activities-notes.md)
- **Roadmap:** [§4, "If ready, never waited for"](../superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md#4-release-tiers-and-exit-criteria). The first release ships without this item; it merges whenever it is ready.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Send an email from a record page and log it as an activity (`EmailMessage` or a completed Task, whichever Task 1 observes).
- A pluggable outbound transport (SMTP first), configured per deployment, off by default.
- Sending as the user, with permission checks like any write.
- *E2E:* browser and API, against a test mail sink in CI.

## Out of scope

- Deliverability settings, bounce handling, email templates, mass email and email-to-case (roadmap §5, item 4).

## Code areas

Likely to touch:

- `internal/metadata` catalog, `internal/records`
- a new outbound mail package
- `web/src` record page

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-52-activity-email-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-52-activity-email.md`
5. OpenSpec change: `openspec/changes/plan-52-activity-email/`
6. Branch on your fork: `plan-52-activity-email`. The pull request says `Closes #<issue>`.

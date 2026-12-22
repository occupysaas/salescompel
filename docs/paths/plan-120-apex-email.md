# Plan 120 — Email from Apex

Issue: [#216](https://github.com/occupysaas/salescompel/issues/216)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 110](plan-110-apex-database.md) ([#206](https://github.com/occupysaas/salescompel/issues/206))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Code sends notifications with `Messaging.SingleEmailMessage`, and some orgs receive email with an Apex handler.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `Messaging.SingleEmailMessage` and `sendEmail`, with templates (Plan 79), through the existing mail path and its limits.
- `Messaging.InboundEmailHandler` and email services, where Plan 80's inbound path allows.

## Out of scope

- Mass email from Apex, unless Plan 80 makes it small.

## Code areas

Likely to touch:

- `internal/apex`, `internal/mail`
- `docs/compat/plan-120-apex-email.md`

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Build messages in memory and compare them. Plan 79 and 80's tests cover templates and delivery.
- One send and one inbound message with the database are enough.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-120-apex-email-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-120-apex-email.md`
5. OpenSpec change: `openspec/changes/plan-120-apex-email/`
6. Branch on your fork: `plan-120-apex-email`. The pull request says `Closes #<issue>`.

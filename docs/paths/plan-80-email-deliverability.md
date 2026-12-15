# Plan 80 — Email deliverability and list email

Issue: [#142](https://github.com/occupysaas/salescompel/issues/142)

## Track and dependencies

- **Track:** C — CRM objects (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 79](plan-79-email-templates.md) ([#141](https://github.com/occupysaas/salescompel/issues/141))
- **Roadmap:** §5 item 4 ([#88](https://github.com/occupysaas/salescompel/issues/88)). Scheduled on 2026-12-15 by maintainer decision ([design](../superpowers/specs/2026-12-15-sales-cutover-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Sending is only half of email: an org needs to control whether mail goes out at all (a sandbox must not mail customers), see which addresses bounce, and send one message to a list. `IsBounced` and `IsOpened` are stored and never set today (G52-03).

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- The deliverability access level (no access, system email only, all email), as an org setting enforced on every send path.
- Bounce handling: a bounce address per org, processing of bounce messages, `IsBounced` on EmailMessage and `EmailBouncedDate` and `EmailBouncedReason` on Contact and Lead, with the app's bounce warning.
- List email: one template to many Contacts or Leads, each logged, within the org's daily limit.
- Queued sending with retries for list email, so one SMTP failure doesn't fail the whole list.

## Out of scope

- Open and click tracking (a tracking image and links), unless the design finds it small.
- Marketing-tool features: unsubscribe pages and campaigns of emails.

## Code areas

Likely to touch:

- `internal/mail`, `internal/platform` (`email_*.go`)
- `internal/records`, `internal/metadata`
- `web/src/`, `locales/messages/`
- `docs/compat/plan-80-email-deliverability.md`
- a migration (it takes its number at merge)

## Risks

- Reading bounces needs an inbound path (a mailbox the server polls, or a webhook); the design picks one that works without a hosted mail service.

## Decisions needed

- How bounces reach the server.
- The daily list-email limit and how it relates to `DailySingleEmails`.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-80-email-deliverability-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-80-email-deliverability.md`
5. OpenSpec change: `openspec/changes/plan-80-email-deliverability/`
6. Branch on your fork: `plan-80-email-deliverability`. The pull request says `Closes #<issue>`.

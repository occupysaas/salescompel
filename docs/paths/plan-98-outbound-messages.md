# Plan 98 — Outbound messages

Issue: [#194](https://github.com/occupysaas/salescompel/issues/194)

## Track and dependencies

- **Track:** V — Events (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** none open
- **Roadmap:** §5 item 8 ([#92](https://github.com/occupysaas/salescompel/issues/92)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Workflow Rules and flows send outbound messages to notify other systems. They are stored and never sent today (G73-02).

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Outbound message metadata deployed and retrieved, and its WSDL for the receiving endpoint.
- The workflow and flow action that queues a message after commit.
- Delivery as SOAP notifications, with retries over 24 hours and the acknowledgment rules.
- A Setup page of queued and failed deliveries.

## Out of scope

- Mutual TLS client certificates, unless small.

## Code areas

Likely to touch:

- `internal/workflow`, `internal/flow`, `internal/metadeploy`
- `internal/platform`, `web/src/`, `locales/messages/`
- `docs/compat/plan-98-outbound-messages.md`
- a migration (it takes its number at merge)

## Risks

- Calls to customer endpoints are outbound network access from the server: refuse private addresses by default, as the security review would expect.

## Decisions needed

- Which addresses outbound messages may reach by default.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Use a fake clock for the 24 hours of retries, and a local HTTP listener as the endpoint.
- Test the SOAP body and the acknowledgment rules without a database.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-98-outbound-messages-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-98-outbound-messages.md`
5. OpenSpec change: `openspec/changes/plan-98-outbound-messages/`
6. Branch on your fork: `plan-98-outbound-messages`. The pull request says `Closes #<issue>`.

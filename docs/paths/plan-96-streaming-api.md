# Plan 96 — Streaming API (CometD)

Issue: [#192](https://github.com/occupysaas/salescompel/issues/192)

## Track and dependencies

- **Track:** V — Events (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 93](plan-93-event-bus-platform-events.md) ([#189](https://github.com/occupysaas/salescompel/issues/189))
- **Roadmap:** §5 item 8 ([#92](https://github.com/occupysaas/salescompel/issues/92)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Older integrations, the Lightning `empApi` and many libraries (JSforce streaming, simple-salesforce users) subscribe over CometD at `/cometd/65.0`.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- The Bayeux handshake, connect, subscribe and unsubscribe at `/cometd/65.0`, with long polling.
- Channels for platform events (`/event/`), change events (`/data/`, once Plan 95 lands), PushTopics (`/topic/`) and generic streaming (`/u/`).
- The replay extension, and PushTopic queries on the SOQL engine.

## Out of scope

- WebSocket transport, unless clients need it.

## Code areas

Likely to touch:

- `internal/events`, `internal/soql`
- `docs/compat/plan-96-streaming-api.md`

## Risks

- Long-polling connections count against server resources; the design sets per-tenant limits.

## Decisions needed

- Which PushTopic query features are supported.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Test the Bayeux handshake, channels and replay extension against an in-memory event source.
- Make the long-poll timeout a setting that tests shorten, so an idle poll doesn't hold a test for its real length.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-96-streaming-api-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-96-streaming-api.md`
5. OpenSpec change: `openspec/changes/plan-96-streaming-api/`
6. Branch on your fork: `plan-96-streaming-api`. The pull request says `Closes #<issue>`.

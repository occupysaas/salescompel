# Plan 93 — Event bus and platform events

Issue: [#189](https://github.com/occupysaas/salescompel/issues/189)

## Track and dependencies

- **Track:** V — Events
- **Size:** Full (needs its own design first)
- **Needs:** none open
- **Roadmap:** §5 item 8 ([#92](https://github.com/occupysaas/salescompel/issues/92)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Every event surface (Pub/Sub, CDC, Streaming, event-triggered automation) needs one place events are published, stored with replay ids and read back. Platform event objects (`__e`) are refused today, and the bulk job outbox has no reader (G32-05).

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Platform event objects (`__e`) deployed through the Metadata API, with describe.
- Publishing through REST, Composite, Collections, Bulk and flows, with publish-after-commit and publish-immediately behavior.
- An event store with replay ids, the retention window and per-tenant isolation.
- A publisher that reads the transactional outbox, including bulk job events (G32-05).
- Event usage limits and their `/limits` entries.

## Out of scope

- Each delivery protocol (Plans 94, 96).
- Change events (Plan 95).
- Standard platform events beyond what the design needs.

## Code areas

Likely to touch:

- `internal/records`, `internal/metadata`, `internal/bulk` (`events.go`)
- a new `internal/events` package
- `docs/compat/plan-93-event-bus-platform-events.md`
- a migration (it takes its number at merge)

## Risks

- Replay ids are opaque in Salesforce and must not leak ordering assumptions (roadmap 2026-10-14).
- Storage growth: retention must be enforced, not assumed.

## Decisions needed

- Where events are stored (Postgres or a separate store) and how long.
- How replay ids are formed.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Pass a clock to the event store, so retention and expiry need no waiting.
- Subscribers in tests wait on a notification with a generous deadline, not a sleep.
- Test publish behavior once per write path as subtests on one tenant.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-93-event-bus-platform-events-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-93-event-bus-platform-events.md`
5. OpenSpec change: `openspec/changes/plan-93-event-bus-platform-events/`
6. Branch on your fork: `plan-93-event-bus-platform-events`. The pull request says `Closes #<issue>`.

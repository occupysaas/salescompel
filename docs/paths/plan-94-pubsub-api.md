# Plan 94 — Pub/Sub API

Issue: [#190](https://github.com/occupysaas/salescompel/issues/190)

## Track and dependencies

- **Track:** V — Events (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 93](plan-93-event-bus-platform-events.md) ([#189](https://github.com/occupysaas/salescompel/issues/189))
- **Roadmap:** §5 item 8 ([#92](https://github.com/occupysaas/salescompel/issues/92)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Pub/Sub API is Salesforce's current way to subscribe and publish over gRPC. New integrations and middleware use it in place of CometD.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- The gRPC service: `GetTopic`, `GetSchema`, `Subscribe`, `Publish` and `PublishStream`, with Avro payloads.
- Replay presets (latest, earliest, custom), flow control by requested events, and keepalives.
- OAuth sessions and tenant routing in gRPC metadata.

## Out of scope

- Managed subscriptions, unless the design finds them small.

## Code areas

Likely to touch:

- `internal/events`
- a gRPC listener in `cmd/salescompel`
- `docs/compat/plan-94-pubsub-api.md`

## Risks

- The public proto repository was archived on 2026-08-08 (roadmap 2026-10-14): pin the interface from the developer guide or a verified successor, as an interface, under CLEAN_ROOM.md.

## Decisions needed

- How the gRPC port is exposed in the Docker and Compose deployments.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Test Avro encoding, replay presets and flow control against an in-memory event store and an in-process gRPC connection.
- Shorten keepalives through a setting. Use the database for one subscribe-and-publish round trip and for tenant isolation.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-94-pubsub-api-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-94-pubsub-api.md`
5. OpenSpec change: `openspec/changes/plan-94-pubsub-api/`
6. Branch on your fork: `plan-94-pubsub-api`. The pull request says `Closes #<issue>`.

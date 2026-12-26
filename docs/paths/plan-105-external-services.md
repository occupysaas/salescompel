# Plan 105 — External Services

Issue: [#201](https://github.com/occupysaas/salescompel/issues/201)

## Track and dependencies

- **Track:** I — Integration surfaces (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 104](plan-104-named-credentials-callouts.md) ([#200](https://github.com/occupysaas/salescompel/issues/200))
- **Roadmap:** §5 item 9 ([#93](https://github.com/occupysaas/salescompel/issues/93)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

External Services turn an OpenAPI document into flow actions. Orgs that use them can't move until registrations import and run.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- External Service registrations from OpenAPI 2.0 and 3.0 input, converted to and stored as the latest OpenAPI version (`docs/compat/contracts/external-services.yaml`).
- Registration through the Metadata API and Setup, bound to a Named Credential.
- Each registered operation as an invocable flow action, sent through Plan 104's callout runtime.
- The flow HTTP Callout action, moved here from Plan 104 (maintainer, 2026-12-25). Flow Builder's "Create HTTP Callout" makes an External Service registration, so it shares this plan's storage. See D104-40 and G104-15 in the [Plan 104 record](../compat/plan-104-named-credentials-callouts.md).

## Out of scope

- Apex use of External Services (roadmap item 6).

## Code areas

Likely to touch:

- `internal/flow`, `internal/metadeploy`
- `compat/fixtures/openapi`
- `docs/compat/plan-105-external-services.md`

## Risks

- A construct that can't be converted without changing behavior must block the registration, never be dropped silently.

## Decisions needed

- How the original 2.0 or 3.0 document is kept alongside the converted one.
- Which callouts of a flow share one budget of count and time (G104-15).

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Convert OpenAPI documents in parallel table tests without a database, with one small document per construct.
- Test registration and invocation once each with the database.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-105-external-services-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-105-external-services.md`
5. OpenSpec change: `openspec/changes/plan-105-external-services/`
6. Branch on your fork: `plan-105-external-services`. The pull request says `Closes #<issue>`.

# Plan 104 — Named and External Credentials and HTTP callouts

Issue: [#200](https://github.com/occupysaas/salescompel/issues/200)

## Track and dependencies

- **Track:** I — Integration surfaces (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** none open
- **Roadmap:** §5 item 9 ([#93](https://github.com/occupysaas/salescompel/issues/93)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Named Credentials are stored and do nothing (`integration-not-run`). Callouts from flows, and External Services after them, need an endpoint and credentials an admin can set safely.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Named Credential and External Credential metadata, deployed and retrieved, with secrets entered in Setup and never retrieved.
- Principal access through permission sets.
- A callout runtime with timeouts and limits, used by the flow HTTP Callout action.
- Remote Site Settings, where they still apply.

## Out of scope

- External Services (Plan 105).
- Apex callouts (roadmap item 6).

## Code areas

Likely to touch:

- `internal/metadeploy`, `internal/flow`, `internal/policy`
- `internal/platform`, `web/src/`, `locales/messages/`
- `docs/compat/plan-104-named-credentials-callouts.md`
- a migration (it takes its number at merge)

## Risks

- Secrets at rest and outbound network access: the design needs a security review section.

## Decisions needed

- How secrets are stored and encrypted.
- Which addresses callouts may reach by default.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Use local HTTP listeners. Inject the timeout and the address resolver, so no test waits for a real timeout or uses the network.
- Address rules, header building and secret redaction need no database.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-104-named-credentials-callouts-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-104-named-credentials-callouts.md`
5. OpenSpec change: `openspec/changes/plan-104-named-credentials-callouts/`
6. Branch on your fork: `plan-104-named-credentials-callouts`. The pull request says `Closes #<issue>`.

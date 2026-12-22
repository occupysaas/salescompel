# Plan 117 — Apex REST and SOAP web services

Issue: [#213](https://github.com/occupysaas/salescompel/issues/213)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 110](plan-110-apex-database.md) ([#206](https://github.com/occupysaas/salescompel/issues/206))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Integrations call custom endpoints that orgs write in Apex at `/services/apexrest/` and as `webservice` methods.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `@RestResource` classes with `@HttpGet`, `@HttpPost` and the other verbs, `RestContext`, `RestRequest` and `RestResponse`.
- `webservice` methods and their generated WSDL at `/services/Soap/class/`.
- Authentication, permissions (Apex class access in profiles and permission sets) and limits.

## Out of scope

- Apex WSDL import (`WSDL2Apex`).

## Code areas

Likely to touch:

- `internal/apex`, `internal/platform`
- `docs/compat/plan-117-apex-web-services.md`

## Decisions needed

- How Apex class access in profiles and permission sets is enforced.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Request and response mapping, routing and WSDL generation run without a database.
- Check authentication and class access on one tenant, with one class for each kind of service.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-117-apex-web-services-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-117-apex-web-services.md`
5. OpenSpec change: `openspec/changes/plan-117-apex-web-services/`
6. Branch on your fork: `plan-117-apex-web-services`. The pull request says `Closes #<issue>`.

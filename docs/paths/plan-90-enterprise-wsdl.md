# Plan 90 — Enterprise WSDL and endpoint

Issue: [#186](https://github.com/occupysaas/salescompel/issues/186)

## Track and dependencies

- **Track:** L — SOAP and Data Loader (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 89](plan-89-soap-writes.md) ([#185](https://github.com/occupysaas/salescompel/issues/185))
- **Roadmap:** §5 item 7 ([#91](https://github.com/occupysaas/salescompel/issues/91)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Integrations generated from an org's enterprise WSDL (Java, .NET, Boomi and similar) call `/services/Soap/c/` with typed objects. They can't use the partner endpoint without being rebuilt.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- The enterprise WSDL for a tenant, generated from its catalog, with custom objects and fields.
- `/services/Soap/c/65.0` serving the Plan 88 and 89 calls with typed sObjects.
- A WSDL that changes when the schema changes, as Salesforce's does.

## Out of scope

- Apex class WSDLs.
- API versions other than 65.0 (G32-28).

## Code areas

Likely to touch:

- `internal/platform`
- `docs/compat/plan-90-enterprise-wsdl.md`

## Risks

- Typed XML for every field type, including compound and polymorphic fields.

## Decisions needed

- How polymorphic lookups and compound fields appear in the typed WSDL.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Generate the WSDL from an in-memory catalog and compare it with a golden file. That covers every field type without a database.
- One tenant and one typed round trip per call are enough for the endpoint.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-90-enterprise-wsdl-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-90-enterprise-wsdl.md`
5. OpenSpec change: `openspec/changes/plan-90-enterprise-wsdl/`
6. Branch on your fork: `plan-90-enterprise-wsdl`. The pull request says `Closes #<issue>`.

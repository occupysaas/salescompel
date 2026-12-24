# Plan 89 — SOAP writes

Issue: [#185](https://github.com/occupysaas/salescompel/issues/185)

## Track and dependencies

- **Track:** L — SOAP and Data Loader
- **Size:** Short
- **Needs:** [Plan 88](plan-88-soap-login-describe-query.md) ([#184](https://github.com/occupysaas/salescompel/issues/184))
- **Roadmap:** §5 item 7 ([#91](https://github.com/occupysaas/salescompel/issues/91)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Data Loader and SOAP integrations write through `create`, `update`, `upsert` and `delete`. Without them a SOAP client can read but not load.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `create`, `update`, `upsert`, `delete`, `merge`, `convertLead`, `search` and `emptyRecycleBin` through the one record service, with its automation.
- Headers: `AllOrNoneHeader`, `AssignmentRuleHeader` (G76-03), `EmailHeader`, `MruHeader`, `DuplicateRuleHeader` and `AllowFieldTruncationHeader`.
- Per-record results and errors in request order, as REST Collections give them.

## Out of scope

- Apex web services.
- The enterprise endpoint (Plan 90).

## Code areas

Likely to touch:

- `internal/platform` (`http_soap_partner.go` and new SOAP files)
- `internal/records`
- `docs/compat/plan-89-soap-writes.md`

## Risks

- Each header changes behavior already decided for REST; reuse those decisions rather than make new ones.

## Decisions needed

- Which headers are honored and which are accepted and ignored, and how the ignored ones are reported.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Test header parsing and result ordering without a database. Use the database only for what each header changes, on one tenant.
- REST already covers the record service. Check that SOAP reaches it and returns its results, and don't repeat its cases.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-89-soap-writes-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-89-soap-writes.md`
5. OpenSpec change: `openspec/changes/plan-89-soap-writes/`
6. Branch on your fork: `plan-89-soap-writes`. The pull request says `Closes #<issue>`.

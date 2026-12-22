# Plan 92 — Data Loader as an acceptance client

Issue: [#188](https://github.com/occupysaas/salescompel/issues/188)

## Track and dependencies

- **Track:** L — SOAP and Data Loader
- **Size:** Short
- **Needs:** [Plan 89](plan-89-soap-writes.md) ([#185](https://github.com/occupysaas/salescompel/issues/185)), [Plan 91](plan-91-bulk-api-1.md) ([#187](https://github.com/occupysaas/salescompel/issues/187))
- **Roadmap:** §5 item 7 ([#91](https://github.com/occupysaas/salescompel/issues/91)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Data Loader is the tool admins reach for first. Running the unmodified tool against SalesCompel proves the SOAP and Bulk work end to end, and closes the CSV observation gap from the dry run (G44-04).

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Data Loader in its command-line (batch) mode, pinned, run in CI acceptance like the other clients in `compat/clients/`.
- Export, insert, update, upsert and delete over SOAP and over Bulk API 1.0, with its success and error files.
- The CSV it writes (headers, quoting, BOM) accepted by the dry run and the load.

## Out of scope

- The desktop GUI.
- Changes to Data Loader: it runs unmodified, as a black box (CLEAN_ROOM.md).

## Code areas

Likely to touch:

- `compat/clients/`, `ci/`
- `internal/dryrun`
- `docs/compat/plan-92-data-loader.md`, `docs/migration/`

## Risks

- Data Loader needs Java in CI; keep its runtime pinned and its download checked.

## Decisions needed

- Which Data Loader release is pinned, and how it is fetched in CI.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Give Data Loader its own acceptance group. It needs Java and starts slowly, and the other client groups shouldn't wait for it.
- Cache its pinned download, and cover each operation once per API. Test CSV details in Go with files it wrote.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-92-data-loader-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-92-data-loader.md`
5. OpenSpec change: `openspec/changes/plan-92-data-loader/`
6. Branch on your fork: `plan-92-data-loader`. The pull request says `Closes #<issue>`.

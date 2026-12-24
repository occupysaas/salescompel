# Plan 91 — Bulk API 1.0

Issue: [#187](https://github.com/occupysaas/salescompel/issues/187)

## Track and dependencies

- **Track:** L — SOAP and Data Loader (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** none open
- **Roadmap:** §5 item 7 ([#91](https://github.com/occupysaas/salescompel/issues/91)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Data Loader's Bulk mode, Informatica, Jitterbit and older scripts use Bulk API 1.0 (`/services/async/`), not 2.0 (G32-16).

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Jobs and batches under `/services/async/65.0/`, in XML and JSON, with CSV, XML and JSON data.
- Insert, update, upsert, delete, hard delete, query and queryAll, run by the Plan 32 bulk worker.
- Serial and parallel concurrency modes, batch states, result and request downloads.
- The SOAP or OAuth session in `X-SFDC-Session`.

## Out of scope

- PK chunking, unless the design finds it small.
- Binary attachments in a ZIP batch, unless small.

## Code areas

Likely to touch:

- `internal/bulk`, `internal/platform` (`http_bulk*.go`)
- `api/candidate-openapi.yaml`
- `docs/compat/plan-91-bulk-api-1.md`

## Risks

- Two APIs over one worker must keep their limits and job lists consistent.

## Decisions needed

- Whether 1.0 jobs appear in 2.0 job lists and count toward the same daily limits.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Test the XML, JSON and CSV forms and the batch states without a database.
- Lower the batch and chunk sizes through a seam to reach their limits with a few records.
- Wait for a batch on its state change, never with a fixed sleep. Plan 32's worker tests already cover the shared worker.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-91-bulk-api-1-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-91-bulk-api-1.md`
5. OpenSpec change: `openspec/changes/plan-91-bulk-api-1/`
6. Branch on your fork: `plan-91-bulk-api-1`. The pull request says `Closes #<issue>`.

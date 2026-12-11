# Plan 56 — Composite Tree

Issue: [#73](https://github.com/occupysaas/salescompel/issues/73)

## Track and dependencies

- **Track:** W — Composite (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 51](plan-51-composite-graph-batch.md) (merged)
- **Gap it closes:** G51-02 in the [Plan 51 record](../compat/plan-51-composite-graph-batch.md)
- **Roadmap:** not in the first-release tiers. It merges whenever it is ready and never holds up the release.

## Why

`sf data import tree` sends its records to `POST /services/data/vNN.N/composite/tree/{sObject}`, and SalesCompel doesn't serve that resource yet. It is one of the most common ways to seed data with the CLI, so a team moving to SalesCompel hits it early.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Serve `POST composite/tree/{sObject}`: nested record trees with `attributes.type` and `attributes.referenceId`, child records under their relationship names, created all or nothing, with the documented response (`hasErrors`, `results` with `referenceId` and `id`, or the errors).
- The documented limits (total records, record types, depth), each checked before any write, with the documented error. Task 1 reads the public documentation and records the exact values.
- Every record goes through the same record path, permissions and sharing as a single REST create, on top of Plan 31 and Plan 51's Composite planner and executor.
- API usage counts the request once, unless the documentation says otherwise.
- The endpoint in `api/candidate-openapi.yaml` with `x-source`.
- Acceptance: `sf data import tree` with a plan file and with `--files`, and JSforce or raw HTTP for a nested tree and a failing tree.

## Out of scope

- `sf data export tree` beyond what already works through SOQL (it only queries).
- The `GET /composite` resource list (also G51-02); note it as a gap if it stays open.
- Batch binary parts (G51-03).

## Code areas

Likely to touch:

- `internal/platform/composite*.go`, `http_composite*.go`
- `api/candidate-openapi.yaml`
- `compat/clients/node/src/` (acceptance steps)
- `docs/compat/plan-56-composite-tree.md`

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation from public documentation (see [CLEAN_ROOM.md](../../CLEAN_ROOM.md); never read the CLI's source).
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-56-composite-tree-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-56-composite-tree.md`
5. OpenSpec change: `openspec/changes/plan-56-composite-tree/`
6. Branch on your fork: `plan-56-composite-tree`. The pull request says `Closes #<issue>`.

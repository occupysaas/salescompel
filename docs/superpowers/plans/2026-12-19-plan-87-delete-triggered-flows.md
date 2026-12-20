# Plan 87 — Delete-triggered flows: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:** An active autolaunched flow with a `RecordBeforeDelete` start activates and runs before a record is deleted, on every delete path that runs Plan 65's `before-delete-flows` stage. `$Record` is the record being deleted, read-only. The flow's record elements write through the save pipeline, and a failure fails the delete and rolls back what the flow wrote.

**Architecture:** `internal/flow` accepts the start (`Trigger.BeforeDelete`) and treats the flow's elements like an after-save flow's (`Trigger.Actions()`). `internal/flow/run` registers the type, lists these flows beside the before-save and after-save ones, and adds a slot in `records.StageBeforeDeleteFlows` that reuses the after-save runner. `internal/records` lets that slot defer its snapshot and marks a record as running its delete automation. A small migration adds the failure source `before-delete`.

**Tech Stack:** Go, PostgreSQL 17, Vue 3 + TypeScript for one list entry. No new dependency.

**Spec:** none. Plan 87 is a Short plan (roadmap §1, "Design depth"). ·
**Record:** [docs/compat/plan-87-delete-triggered-flows.md](../../compat/plan-87-delete-triggered-flows.md) (sources S1–S6, decisions D87-01…11, gaps G87-01…10) ·
**Brief:** [plan-87-delete-triggered-flows.md](../../paths/plan-87-delete-triggered-flows.md) ·
**Issue:** [#159](https://github.com/occupysaas/salescompel/issues/159) · **Builds on:** Plans 65, 68 and 69.

## Task 1: Sources and the record

- [x] Read the public pages on before-delete flows (Metadata API `Flow`, Help "Flow Types", the subflow release note, the merge known issue).
- [x] Write the record. No org with Flow was available, so nothing is observed; the gaps say what an org would settle.

## Task 2: Checker

- [x] `Trigger.BeforeDelete`, `Trigger.Actions()`; the start's rules (D87-02); `$Record` read-only and no `$Record__Prior` (D87-03).
- [x] Tests: `TestBeforeDeleteStartParsed`, `TestBeforeDeleteRefusals` (replacing `TestBeforeDeleteStillRefused`).

## Task 3: Run time

- [x] Register `AutoLaunchedFlow`/`RecordBeforeDelete`; list the flows in `triggered_list.go`.
- [x] The slot in `StageBeforeDeleteFlows` (`beforedelete.go`): entry conditions, the after-save runner, the after-save failure shape, the self-delete guard (`Automation.EnterDelete`).
- [x] Migration `0037_flow_delete_source.sql`; the source in the API description, the Setup list and the five catalogs.
- [x] Tests: the seven `TestBeforeDelete…` platform tests; `TestDryRunDeleteFlows`.

## Task 4: Docs, checks and review

- [x] `docs/compatibility.md`, `docs/paths/README.md`, the OpenSpec change.
- [x] `go vet`, `gofmt`, the touched packages' tests, the web tests and build, the file-size, migration and DCO checks, the offline lab check; an independent review of the diff.

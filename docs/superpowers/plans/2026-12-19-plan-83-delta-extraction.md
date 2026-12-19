# Plan 83 — Delta extraction: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:** `salescompel extract --since <time|bundle>` writes a delta bundle (changed records, deleted records and their files) that names its base and time span; `--resume` continues an interrupted extraction; the dry run reads a delta and, with `--base`, reports it against the bundle it continues. A delta whose deletions the source can no longer list says so, in the command's output, the bundle and the dry run.

**Architecture:** `internal/bundle` learns format 1.1: the manifest's optional `coveredUntil` and `delta` keys, the `deleted/` folder, a manifest-only reader for a base, and a writer that can continue from a saved state. `internal/extract` turns its one long function into a `run` with a saved state (`resume.go`), adds the delta's SOQL condition, deletion requests and gaps (`delta.go`), and journals file downloads. `internal/dryrun` gets `ClassifyDelta`. `cmd/salescompel` gets `--since`, `--resume` and `--base`. `import load` and `import reconcile` refuse a delta. No migration, no new dependency.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17 for the platform test only.

**Spec:** none. Plan 83 is a Short plan (roadmap §1, "Design depth"), planned from Task 1's reading of public documentation. ·
**Record:** [docs/compat/plan-83-delta-extraction.md](../../compat/plan-83-delta-extraction.md) (sources S1–S6, decisions D83-01…14, gaps G83-01…12) ·
**Brief:** [plan-83-delta-extraction.md](../../paths/plan-83-delta-extraction.md) ·
**Issue:** [#145](https://github.com/occupysaas/salescompel/issues/145) · **Builds on:** Plan 47 ([record](../../compat/plan-47-connected-extraction.md)), Plan 30's change resources ([record](../../compat/plan-30-record-lifecycle.md)).

## Task 1: Sources and the record

- [x] Read the public pages on `getDeleted`, `getUpdated` and data replication (REST and SOAP guides).
- [x] Write the record: sources, decisions, gaps. No org was available, so nothing is newly observed.

## Task 2: Bundle format 1.1

- [x] `Manifest.CoveredUntil`, `Manifest.Delta` (`ManifestDelta`, `ManifestBase`, `DeletionGap`), `Manifest.Until()`; `delta.since` must be a time.
- [x] `deleted/` is a bundle folder: listed, hashed and verified like the others; `Input.Deleted`, `Input.ManifestSHA256`.
- [x] `bundle.ReadManifest(path)` reads only `manifest.json` of a folder or ZIP.
- [x] `Writer.Update`, `Writer.State`, `ResumeWriter`, `Writer.Adopt`; `Close` drops unused binaries of a resumed run and an empty `deleted/`.
- [x] Tests: `TestResumeWriter`, `TestDeltaManifest`.

## Task 3: Resume

- [x] `run` struct; `runState` saved after every finished object; the download journal; `InterruptedError`.
- [x] `Options.Resume`: options fingerprint and org must match; finished objects are skipped; journaled bodies are adopted.
- [x] Tests: `TestResumeContinues`, `TestResumeRefusals`, `TestResumeKeepsDownloads`, `TestRunFailsBeforeAnyObject`; `TestRunTokenExpiresMidway` and `TestRunKeepsOldOutOnFailure` now expect the kept folder.

## Task 4: Delta

- [x] `Options.Delta`, `DeltaFrom`; the SOQL condition with the overlap; whole copies for objects with no stamp.
- [x] Deletion requests, halving on `EXCEEDED_ID_LIMIT`, `deleted/<Object>.csv`, gaps, `coveredUntil`.
- [x] ContentDocumentLink for every document in a delta.
- [x] Tests: `TestDeltaRun`, `TestDeltaDeletionLimits`, `TestDeltaChecksWindowAndOrg`, `TestDeltaFrom`.

## Task 5: Commands, dry run and guards

- [x] `extract --since`, `--resume`, the delta summary and warning, the resume hint.
- [x] `ClassifyDelta` and ten `delta-*` codes; `import dry-run --base`.
- [x] `import load` and `import reconcile` refuse a delta.
- [x] Tests: `TestClassifyDelta`, `TestClassifyDeltaAgainstBase`, `TestExtractDeltaAndResume`, `TestDeltaExtractFromSalesCompel`.

## Task 6: Guides

- [x] `docs/migration/extract.md` (Resuming, Deltas), `bundle-format.md` (1.1), `dry-run.md` (`--base`), `dry-run-codes.md` (ten codes), `docs/compatibility.md`, `docs/paths/README.md`.

## Task 7: Checks and review

- [x] `go vet`, `gofmt`, the touched packages' tests, the file-size and DCO checks, the offline lab check; an independent review of the diff.

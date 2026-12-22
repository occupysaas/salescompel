# Change: plan-83-delta-extraction

## Why

`salescompel extract` always copies the whole org and starts from the beginning after a failure (G47-14). A busy org can't stop for the hours that takes: cutover needs a full copy early and then only what changed while the team kept working.

## What Changes

Add `extract --since <time|bundle>`, which writes a delta bundle: the records changed since then (read by `SystemModstamp`), the records deleted since then (from the source's `deleted` resource, in `deleted/<Object>.csv`) and the files of the changed rows, with the time span and the base bundle named in the manifest. Record, per object, every case where the source can't list all deletions, and report it. Add `extract --resume`, which continues an interrupted run from its saved state. Teach the dry run to read a delta and, with `--base`, to report it against the bundle it continues. Refuse a delta in `import load` and `import reconcile`. The [compatibility record](../../../docs/compat/plan-83-delta-extraction.md) holds the sources, decisions D83-01…14 and gaps G83-01…12.

## Capabilities

### New Capabilities

- `delta-extraction` extracts what changed since an earlier extraction, resumes an interrupted extraction, and reports a delta against its base.

## Impact

Changes `internal/bundle` (format 1.1: `coveredUntil`, `delta`, `deleted/`, a resumable writer), `internal/extract` (a saved run state, the delta's conditions, deletion requests and gaps), `internal/dryrun` (`ClassifyDelta`, ten codes), `internal/platform` (`DryRunOptions.Base`), `internal/load` and `internal/reconcile` (the refusal) and `cmd/salescompel` (`--since`, `--resume`, `--base`). A failed extraction now keeps its partial folder for `--resume`. No migration. Loading a delta (Plan 84) and Bulk API extraction stay out of scope.

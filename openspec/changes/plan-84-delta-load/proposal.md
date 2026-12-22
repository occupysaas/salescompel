# Change: plan-84-delta-load

## Why

A team that loaded a full bundle can take in later Salesforce changes only by a new tenant and a full reload: a rerun of `import load` skips every row it loaded before (D45-03) and refuses a delta bundle (D83-13). Cutover weekend needs the delta applied to the tenant that holds the base, without overwriting what someone edited in SalesCompel since.

## What Changes

`import load` accepts a delta bundle (format 1.1) for the tenant that holds its base. In load mode it updates mapped rows, inserts new ones, restores rows in the recycle bin and deletes listed deletions into the recycle bin, then runs references, files, links and derived values. It refuses a delta whose base is not the tenant's last completed run from that source org, and a delta already loaded. A record changed in SalesCompel since the load wrote it (`sc_load.id_map.written_at`) is kept and reported, exit 4, unless `--on-conflict overwrite`. Deletion gaps of the delta are carried into the report. `import reconcile` checks a delta, and with `--base` the combined base-plus-delta view. A REST `GET` of a remapped source ID answers 404 with the new ID (closes G45-05). The [compatibility record](../../../docs/compat/plan-84-delta-load.md) holds the observations, decisions D84-01…12 and gaps G84-01…20.

## Capabilities

### New Capabilities

- `delta-load` applies a delta bundle to the tenant that holds its base, keeps SalesCompel edits unless told otherwise, and checks the result against base plus delta.

## Impact

Changes `internal/load` (delta chain check, row decision table, deletions, conflict stamp), `internal/records` (load-mode update of last-modified fields, load-mode delete and undelete), `internal/reconcile` (delta mode, `--base`), `internal/platform` (old-ID 404) and `cmd/salescompel` (`--on-conflict`, `--base-run`, `--base`). One migration (its number taken at merge time) adds `sc_load.id_map.written_at`, backfilled per tenant from the finish time of the run that completed each row; adds `sc_load.row_outcomes.target_id` and `edited_at` so a rebuilt report keeps each conflict's target and stamp; indexes `sc_load.id_map` on `(tenant_id, source_id)`; and grants `salescompel_records` USAGE on `sc_load` and SELECT on `id_map`'s `tenant_id`, `source_id`, `target_id` and `loaded_at` only, under the tenant policy, for the old-ID 404. The runtime refuses to start if that role holds more in `sc_load`.

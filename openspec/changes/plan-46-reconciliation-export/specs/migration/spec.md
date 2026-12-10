# Migration

## ADDED Requirements

### Requirement: Select a reconciliation mode

`salescompel import reconcile` SHALL use mode `load` for a matching complete load in the tenant, including one selected by `--run`. Otherwise, for input from the tenant's own org it SHALL use mode `export`. It SHALL write nothing to the database.

#### Scenario: Moved input matches by run

- **WHEN** the operator selects a complete run in the tenant and the input hash differs
- **THEN** reconcile compares the rows in load mode and records an `input-hash-differs` note.

### Requirement: Compare records and files

Reconcile SHALL derive expected records from the load rules in load mode and compare source IDs directly in export mode. It SHALL check file hashes, classify each input row as `matched`, `differs`, `absent` or `not-compared`, and check for records missing from the input.

#### Scenario: Missing export row

- **WHEN** a live record of an exported object is absent from the bundle and its `SystemModstamp` precedes the export time
- **THEN** the reverse check reports `record-not-exported` as unexplained.

### Requirement: Report differences without record values

Reconcile SHALL write `reconcile-report.json` (format `salescompel-reconcile-report`, version 1), `reconcile-report.md` and per-object differences CSVs under `--out` (default `./reconcile-report`). Reports and stdout SHALL omit record values. Exit codes SHALL be 0 for no unexplained differences, 4 for unexplained differences, 5 for nothing to compare against, 3 for invalid input and 1 when the command could not run.

#### Scenario: Field mismatch

- **WHEN** a field has an unexplained value mismatch
- **THEN** the report identifies the row, field and code, omits both values and the command exits 4.

### Requirement: In-process tenant export

`salescompel export` SHALL run `extract.Run` through the in-process platform HTTP handler using an active tenant user with `ViewAllData` or `ModifyAllData`. The default SHALL be the first active System Administrator. Export SHALL use extract's exit codes and set manifest `source.kind` to `salescompel`. Its only database write SHALL be its short-lived access token row. It SHALL keep the token in memory, omit it from output and logs, and revoke it with `RevokeToken` on success or error.

#### Scenario: Export fails after token issuance

- **WHEN** the extractor fails after the platform issued the token
- **THEN** export revokes the token before returning the extractor's failure code.

# Migration

## ADDED Requirements

### Requirement: Load command

SalesCompel SHALL provide `salescompel import load --tenant <tenant> [--as <user>] [--source-org <id>] [--skip-metadata] [--accept-blockers] [--out <dir>] [--chunk <rows>] <input>...`, taking the inputs of `import dry-run`. It SHALL run a dry run first, refuse invalid input, and refuse a blocked dry run unless `--accept-blockers` is given. The exit code SHALL be 0 when complete, 4 when complete with failed or skipped rows, 2 for a blocked dry run, 3 for invalid input, 5 when another unfinished run has a different input hash, and 1 when the load could not run or stopped.

#### Scenario: Blocked dry run

- **WHEN** the dry run has a blocker and `--accept-blockers` is absent
- **THEN** nothing is loaded and the exit code is 2.

### Requirement: Source IDs

A source ID SHALL become the record ID when its prefix matches the object and the ID is free. Otherwise the record SHALL get a new ID, the row SHALL report `id-remapped` with reason `prefix-mismatch`, `id-taken` or `id-malformed`, and the ID map SHALL record the source ID under `(tenant, source org, source ID)` in 18-character form.

#### Scenario: ID taken

- **WHEN** a source ID is already used by another record
- **THEN** the row loads with a new ID and `id-remapped` (`id-taken`).

### Requirement: Load mode

Load mode SHALL be settable only by `internal/load` and SHALL NOT be reachable from any HTTP request. In load mode, `Id`, the four audit fields, inactive owners, owners without read access and system-written objects such as `OpportunityHistory` SHALL be accepted, with `SystemModstamp` set to the load time. All other validation SHALL apply.

#### Scenario: REST cannot set it

- **WHEN** a REST body names `CreatedDate`
- **THEN** the request fails with `INVALID_FIELD_FOR_INSERT_UPDATE`.

### Requirement: Idempotent rerun

A rerun SHALL skip rows already in the ID map as `already-loaded` and SHALL NOT update them. A row of an object without a source `Id` column SHALL be refused with `id-column-missing`.

#### Scenario: Rerun

- **WHEN** the same input is loaded twice
- **THEN** the second run loads no rows and reports every row `already-loaded`.

### Requirement: Files and notes

The files phase SHALL load Attachment, ContentVersion (oldest version first, the first creating the document with the source document ID) and ContentDocumentLink after all records. A missing binary SHALL fail the row with `file-missing`, and a hash mismatch with `file-corrupt`.

#### Scenario: Corrupt file

- **WHEN** a binary does not match its listed SHA-256
- **THEN** the row fails with `file-corrupt` and the run continues.

### Requirement: Reports without values

`load-report.json` (format `salescompel-load-report`, version 1), `load-report.md`, `errors/*.csv` and stdout SHALL hold row numbers, source IDs, codes, field names and counts, and SHALL NOT hold record values.

#### Scenario: Failed row

- **WHEN** a row fails validation
- **THEN** the report names the row number, source ID, code and field, and no cell value.

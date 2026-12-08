# Migration

## ADDED Requirements

### Requirement: Dry-run command

SalesCompel SHALL provide `salescompel import dry-run --tenant <tenant> [--metadata <zip>] [--out <dir>] [--force] [--namespace <ns>] [--max-entry-size <bytes>] <input>...`, taking a SalesCompel bundle (folder or ZIP with `manifest.json`), one or more Salesforce Data Export ZIPs, or a folder of `<Object>.csv` files. The input kind SHALL be detected. A bundle SHALL NOT be mixed with other inputs or with `--metadata`. The command SHALL refuse to overwrite a folder that already holds `report.json` unless `--force` is given.

#### Scenario: Mixed inputs

- **WHEN** a bundle and a CSV folder are passed together
- **THEN** the command exits 1 and names the conflict.

### Requirement: Verdict and exit code

The verdict SHALL be invalid if any item is invalid, otherwise blocked if any blocker, otherwise ready with warnings if any warning, otherwise ready. The exit code SHALL be 0 for ready or ready with warnings, 2 for blocked, 3 for invalid, and 1 when the command could not run.

#### Scenario: Blocked

- **WHEN** the metadata holds an Apex class
- **THEN** the report has a blocker `apex-not-run` and the exit code is 2.

### Requirement: Input validation

Every ZIP and folder entry SHALL be checked for unsafe paths, case-colliding names, size and compression-ratio limits and CRC errors. CSV and XML SHALL be UTF-8 without NUL bytes. CSV SHALL follow RFC 4180 with equal column counts, no duplicate header and a non-empty header, except that a zero-byte or single-LF file SHALL be an object with no header and no rows. Datetimes SHALL be accepted as `Z` or `+0000`, line endings as LF or CRLF, and values quoted or not. A failure SHALL make that item and the verdict invalid with a stable reason code.

#### Scenario: Unbalanced quote

- **WHEN** a CSV has an unterminated quoted field
- **THEN** the item is invalid with `csv-malformed`.

### Requirement: Bundle format version 1

A bundle SHALL hold `manifest.json`, `metadata/`, `data/<Object>.csv` and `files/<sha256>`. Every file under those folders SHALL be listed with its SHA-256 and size. A missing, unlisted or mismatching file, or a `version` above 1, SHALL be invalid. Entries in `inaccessible` SHALL become inaccessible warnings.

#### Scenario: Hash mismatch

- **WHEN** a listed file's bytes do not match its SHA-256
- **THEN** the item is invalid with `hash-mismatch`.

### Requirement: Classification

Every item SHALL have one classification (supported, stored not enforced, absent, inaccessible, unsupported or invalid) and one severity (blocker, warning, info), with a stable reason code. Stored metadata types with no rule SHALL be blockers `type-not-reviewed`. Without metadata the report SHALL carry the warning `metadata-missing`. One cause SHALL give one blocker.

#### Scenario: Formula field

- **WHEN** the metadata has a formula field and the CSV has its column
- **THEN** the metadata item is a blocker `formula-not-live` and the data column is info `computed-value-dropped`.

### Requirement: Reports

The command SHALL write `report.json` (versioned) and `report.md` to `--out`, containing no record values or file contents, sorted so two runs differ only in `generatedAt`, with a `shareable` block of counts per reason code and no names.

#### Scenario: No values

- **WHEN** a dry run completes
- **THEN** neither report contains any cell value from the input.

### Requirement: Read-only

The whole run, including the metadata check, SHALL use one `READ ONLY` transaction rolled back at the end. It SHALL create no job rows, remainders or locks.

#### Scenario: Tenant unchanged

- **WHEN** a dry run runs on a populated tenant
- **THEN** a checksum of every tenant table is the same before and after.

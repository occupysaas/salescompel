# Spec: delta-load

## ADDED Requirements

### Requirement: Apply a delta in order

`import load` SHALL accept a delta bundle for the tenant that holds its base and apply its changed, new and deleted records in dependency order, then references, files, links and derived values. It SHALL refuse a delta whose base manifest hash is not the one recorded on the tenant's last completed run for the source org (exit 3), unless `--base-run` names that run, and SHALL refuse a delta already loaded without changing anything (exit 0).

#### Scenario: a delta on its base

- **WHEN** a base is loaded and then a delta with one changed, one new and one deleted record
- **THEN** the changed record is updated, the new one inserted, the deleted one is in the recycle bin, and a second run of the same delta changes nothing.

#### Scenario: out of order

- **WHEN** delta 2 is loaded before delta 1
- **THEN** the load stops with exit 3 naming both bundles.

### Requirement: Keep SalesCompel edits unless told to overwrite

A mapped record whose `SystemModstamp` is later than the time the load last wrote it SHALL be kept and reported as `delta-conflict-kept`, listed in `conflicts/<Object>.csv` with the differing column names, and the run SHALL exit 4. With `--on-conflict overwrite` the delta SHALL be applied and reported as `delta-conflict-overwritten`. A row equal to the tenant SHALL be `unchanged` and never a conflict.

#### Scenario: edited after the base load

- **WHEN** a record is edited in SalesCompel after the base load and the delta changes it
- **THEN** the SalesCompel version stays, the report names the record, and the run exits 4; rerun with `--on-conflict overwrite` it is updated.

#### Scenario: the overlap repeats a row

- **WHEN** a delta repeats a row the base already holds and the tenant matches it
- **THEN** the row is `unchanged` and no conflict is reported.

### Requirement: Deletions go to the recycle bin

Each listed deletion that is mapped SHALL be deleted into the recycle bin in load mode, after the updates and inserts, children before parents. A deletion not mapped SHALL be `delete-not-loaded`; one already deleted (for example by a cascade) SHALL be `delete-already-deleted`. No automation SHALL run.

#### Scenario: a cascaded child

- **WHEN** a delta lists a deleted Account and its Contact
- **THEN** the Account is deleted, and the Contact is reported `delete-already-deleted`.

### Requirement: Report what the delta could not cover

Each deletion gap of the delta SHALL be reported as `delta-deletions-incomplete`, and each mapped record missing from a fully copied object as `delta-maybe-deleted`, which SHALL NOT be deleted. Either makes the run exit 4.

#### Scenario: a deletion gap

- **WHEN** a delta records a `retention` gap for Contact
- **THEN** the report holds `delta-deletions-incomplete` for Contact with the reason and no Contact is deleted for it.

### Requirement: Reconcile a delta

`import reconcile` with a delta SHALL compare each row with the tenant and check each listed deletion, without the reverse check. With `--base <bundle>` it SHALL compare the combined view of the base, the deltas over it by ID and their deletions removed, reverse check included, and SHALL check the chain by manifest hashes.

#### Scenario: base plus delta

- **WHEN** the tenant holds a base and its delta and `reconcile --base` runs
- **THEN** it exits 0.

### Requirement: Old-ID lookup

A `GET` of a record by a source ID that was remapped SHALL answer 404 `NOT_FOUND` with the message `The requested resource does not exist. This record was migrated as <new id>`, and SHALL NOT redirect.

#### Scenario: a remapped ID

- **WHEN** an integration requests a source ID that the load remapped
- **THEN** the answer is 404 and names the new ID.

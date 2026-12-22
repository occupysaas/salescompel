# Spec: delta-extraction

## ADDED Requirements

### Requirement: Extract only what changed

`salescompel extract --since <value>` SHALL write a delta bundle. A value that is a time SHALL start the delta there; a value that is the path of an earlier bundle SHALL start it at the time that bundle covers the source up to and SHALL record that bundle as the base. For every extracted object the bundle SHALL hold the records whose modification stamp is at or after the start, less an overlap, as whole rows. An object with no modification stamp SHALL be copied whole and listed in the manifest. Changed file rows SHALL bring their bodies. The manifest SHALL record the start, the base and the time the bundle covers the source up to.

#### Scenario: a delta of an earlier bundle

- **WHEN** a record is changed, one is created and one is deleted after a full bundle was extracted, and `extract --since <that bundle>` runs
- **THEN** the delta's data file holds the changed and the new record and not the deleted one, and its manifest names the full bundle's `manifest.json` hash as its base.

#### Scenario: another org's bundle

- **WHEN** `--since` names a bundle extracted from another org
- **THEN** the run stops before reading data and writes no bundle.

### Requirement: List deletions and say when they are incomplete

A delta SHALL list, per object, the records the source reports as deleted in its span, in `deleted/<Object>.csv`. When the source can't list every deletion of an object for the span (the span is older than the source keeps deletions, the source's list begins later, the source refuses, or the object never lists deletions), the run SHALL still succeed, SHALL record the object and the reason in the manifest, and the command SHALL print a warning. It SHALL never write a delta that looks complete when it is not.

#### Scenario: a span older than the source keeps deletions

- **WHEN** a delta is taken with a start 20 days back from a source that lists deletions for 15 days
- **THEN** deletions are asked for from where the list begins, the manifest records the object with the reason `retention` and that time, and the command prints the warning.

### Requirement: Resume an interrupted extraction

A run that fails after finishing at least one object SHALL keep its partial folder and say so. `extract --resume` with the same options against the same org SHALL continue it: finished objects SHALL NOT be read again, file bodies already stored SHALL NOT be downloaded again, and the finished bundle SHALL equal the one an uninterrupted run writes. Other options or another org SHALL be refused. A run without `--resume` SHALL start from the beginning.

#### Scenario: the token expires midway

- **WHEN** a run fails with an expired session after two objects, and is run again with `--resume` and a valid token
- **THEN** the two objects are not described or queried again, and the bundle's manifest equals that of a run that never failed.

### Requirement: Report a delta against its base

The dry run SHALL read a delta bundle, report its span, the changed and deleted records per object, and every object whose deletions are incomplete. With `--base <bundle>` it SHALL refuse a base that is not the bundle the delta recorded, and otherwise SHALL report per object how many records changed, how many are new, how many were deleted, and which fields were added or removed since the base. `import load` and `import reconcile` SHALL refuse a delta bundle.

#### Scenario: the wrong base

- **WHEN** the dry run is given a delta and, as `--base`, a bundle other than the one the delta continues
- **THEN** the report holds the blocker `delta-base-mismatch` and its verdict is invalid.

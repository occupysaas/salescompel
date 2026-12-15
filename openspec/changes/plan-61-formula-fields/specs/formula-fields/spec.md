# Formula fields

## ADDED Requirements

### Requirement: Calculated on read

A formula field that the formula engine accepts SHALL be calculated whenever it is read, from the record's current values, the values of the parent records it names, the query's instant and the running user's time zone. Nothing SHALL be stored for it.

#### Scenario: Record and query

- **WHEN** a caller reads a record, or selects, filters or sorts on a formula field in SOQL, directly or through a parent path
- **THEN** the value is the formula's result for that row, the same in every API that runs the query (REST, Composite, Bulk query, search results, list views).

#### Scenario: Runtime error

- **WHEN** a formula fails for a row, for example by dividing by zero
- **THEN** the field reads as null, or false for a Checkbox formula, and the rest of the row is returned.

#### Scenario: Formula reading a formula

- **WHEN** a formula field names another formula field, on its own object or a parent
- **THEN** the result uses the other field's calculated value, and a definition that would form a cycle is refused.

### Requirement: Described as calculated and read-only

Describe SHALL report a calculated formula field with `calculated` true, `calculatedFormula` its formula, the type of its return type, and `createable` and `updateable` false.

#### Scenario: Write

- **WHEN** a create or update names a formula field
- **THEN** it fails with `INVALID_FIELD_FOR_INSERT_UPDATE` and nothing is written.

### Requirement: Own field permission

A formula field SHALL be readable by a user who has field permission on it, whatever their permission on the fields it reads, and unreadable without it.

#### Scenario: Source field hidden

- **WHEN** a user can read a formula field but not a field its formula uses
- **THEN** the user reads the formula field's value and still can't read the other field.

### Requirement: Rejected formulas stay stored with a reason

A formula field the engine does not accept SHALL stay a stored definition, absent from describe and queries, with the reason available to an administrator. It SHALL become calculated without further action once the engine accepts it.

#### Scenario: Later feature

- **WHEN** a deploy or the Setup page saves a formula that only needs a feature a later release adds
- **THEN** the definition is stored, the result says why it is not calculated, and the dry run reports `formula-not-live` with that reason.

#### Scenario: Formula error

- **WHEN** a deploy or the Setup page saves a formula with a syntax or type error
- **THEN** nothing is saved and the engine's message is returned.

### Requirement: Dry run

The dry run SHALL report a formula field the engine accepts as supported and SHALL NOT report `formula-not-live` for it.

#### Scenario: Accepted formula

- **WHEN** a dry run reads metadata with a formula field the engine accepts
- **THEN** the verdict is not blocked by that field, and its data column is `computed-value-dropped`.

### Requirement: Referenced fields can't be deleted

Deleting a field SHALL be refused while a calculated formula field reads it.

#### Scenario: Delete

- **WHEN** a deploy or the Setup page deletes a field that a formula field reads
- **THEN** the delete fails and names the formula field.

### Requirement: Setup page

An administrator with Modify All Data SHALL be able to list, create, change and delete an object's formula fields in the app, with the formula checked while typing.

#### Scenario: Create

- **WHEN** an administrator saves a new formula field with a valid formula
- **THEN** it is calculated at once and appears in the object's describe.

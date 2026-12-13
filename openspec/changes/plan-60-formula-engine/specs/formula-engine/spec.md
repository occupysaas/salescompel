# Spec: formula-engine

## ADDED Requirements

### Requirement: Compile a formula against object metadata

The compiler SHALL bind field names case-insensitively, check operand and return types, expand referenced formulas and report cycles, syntax errors and resource limits with a code, message and source position.

#### Scenario: a formula field refers to itself

- **WHEN** expansion reaches a field already on the current dependency path
- **THEN** compilation reports a cycle and identifies the path through the fields.

### Requirement: Evaluate typed values and errors

The engine SHALL evaluate the supported functions and operators with the specified blank mode, evaluation time and user time zone. It SHALL expose the value and runtime error flag separately.

#### Scenario: blank divisor and division by zero

- **WHEN** a numeric field is blank and its formula divides one by that field
- **THEN** blank-as-blank returns a blank value and blank-as-zero returns a runtime error.

### Requirement: Resolve stored and transient records consistently

The engine SHALL evaluate both stored and transient roots in their tenant context and resolve related rows in the caller's transaction.

#### Scenario: a lookup has no target

- **WHEN** a formula reads a parent text field through an empty lookup
- **THEN** batch evaluation and a compiled table query both return a blank value with a clear error flag.

### Requirement: Verify compatibility using the recorded corpus

Every recorded case SHALL exercise its specified options and expected diagnostic or result. Runtime cases SHALL exercise both evaluation paths. Known differences SHALL identify their compatibility gap and the suite SHALL detect obsolete skips.

#### Scenario: a known difference disappears

- **WHEN** a skipped case matches the recorded result
- **THEN** the corpus test fails and identifies the stale skip.

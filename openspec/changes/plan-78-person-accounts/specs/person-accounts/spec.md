# Person accounts

## ADDED Requirements

### Requirement: Tenant enablement

Person fields SHALL remain hidden until permanent, idempotent enablement.

#### Scenario: Enable twice

- **GIVEN** Contact sharing is Controlled by Parent or both objects are Private
- **WHEN** the operator enables person accounts twice
- **THEN** the tenant has one seeded person type and exposes person fields

### Requirement: Linked records

Account writes SHALL maintain a single linked Contact atomically. Direct
person Contact writes SHALL fail. The app SHALL open the Account for edits.

#### Scenario: Restore a person

- **WHEN** a person account is deleted and undeleted
- **THEN** both records return with their original IDs and links

### Requirement: Conversion and migration

Conversion and load SHALL preserve the Contact identity for references.

#### Scenario: Convert a lead without Company

- **GIVEN** enablement and no explicit target
- **WHEN** a lead with blank Company converts
- **THEN** conversion returns a person account and its PersonContactId

#### Scenario: Import a pair

- **WHEN** a bundle includes a person Account and its Contact
- **THEN** dry run blocks disabled targets
- **AND** enabled loads map the source Contact to the generated Contact
- **AND** Account values win and the loader reports discarded differences

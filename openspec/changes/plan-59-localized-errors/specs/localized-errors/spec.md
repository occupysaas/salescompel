# Localized error messages

## ADDED Requirements

### Requirement: A sentence for every known code

Every error code the app can receive SHALL have a sentence in each message catalog. A form banner or inline field error for a known code SHALL show that sentence in the user's language and SHALL NOT show the code.

#### Scenario: Failed save

- **WHEN** a save fails with `DUPLICATE_VALUE` and the user's language is German
- **THEN** the form banner shows the German sentence for a duplicate value and no code.

#### Scenario: Field error

- **WHEN** a save fails with `INVALID_FIELD` on the Name field
- **THEN** the sentence for that code appears under Name and is announced with the field.

### Requirement: Unknown codes

A code without a catalog sentence SHALL show one generic localized sentence followed by the code. A banner SHALL never be blank.

#### Scenario: New server code

- **WHEN** a request fails with a code the app does not know
- **THEN** the banner shows the generic sentence and then the code, isolated as left-to-right text.

### Requirement: Server sentences stay

Where the app keeps the server's message because it adds detail, that message SHALL still be shown.

#### Scenario: Duplicate campaign member

- **WHEN** adding a campaign member fails because the person is already a member
- **THEN** the dialog shows the server's sentence, not the generic duplicate sentence.

### Requirement: Catalogs stay complete

The translated catalogs SHALL contain every error key the English catalog has, and no error key the app can't show.

#### Scenario: Missing translation

- **WHEN** a code is added to the list without a sentence in one catalog
- **THEN** the web unit tests fail and name the catalog and the key.

# Default-value formulas, globals and remaining functions

## ADDED Requirements

### Requirement: Default values on create

A field's default-value formula SHALL be evaluated for the running user when a record is created on any API path or in the app and the request does not name the field. An update SHALL never apply it, and setup objects, system writes and the data load SHALL get none.

#### Scenario: Omitted, null and update

- **WHEN** a create omits a field that has a default formula
- **THEN** the field holds the formula's result; a create that sends the field as null keeps null, and an update leaves the field as it is.

#### Scenario: Hidden field

- **WHEN** the caller can't read or edit the field
- **THEN** the default is still stored, and the caller's response does not show it.

#### Scenario: Picklist and errors

- **WHEN** a picklist default's result is not an active value, or any default fails at run time or gives a value the field refuses
- **THEN** a picklist uses the value list's default, else blank, and other fields stay blank; the create succeeds.

### Requirement: Globals for the running user

`$User`, `$Profile`, `$UserRole` and `$Organization` SHALL read the running user's own rows and the tenant's organization row, and never another tenant's rows.

#### Scenario: Two readers

- **WHEN** two users read a formula field that uses `$User.Username`
- **THEN** each sees their own username.

#### Scenario: Tenant isolation

- **WHEN** a formula using `$Organization.Name` is evaluated in tenant B, including with a user id of tenant A bound
- **THEN** it reads B's name, or blank for the foreign user, and never A's data.

### Requirement: Functions in their contexts

`INCLUDES`, `REGEX`, `HYPERLINK`, `IMAGE`, `VLOOKUP` and `CURRENCYRATE` SHALL compile only in the contexts the record lists, and elsewhere fail with a message that names the context.

#### Scenario: REGEX bounds

- **WHEN** a REGEX pattern uses a refused construct, or passes the length, nesting or repetition bounds
- **THEN** the formula fails at save with a message, and is never evaluated.

### Requirement: Safe links and images

The app SHALL render a HYPERLINK or IMAGE value as a link or image only for http, https (and mailto for a link) and relative URLs, and as text otherwise, without inserting HTML.

#### Scenario: Script URL

- **WHEN** a value's URL decodes to a `javascript:` scheme, in any case or with control characters
- **THEN** the app shows it as text, and the server returns a runtime error for HYPERLINK.

### Requirement: Pre-filled form

The new-record form SHALL show the caller's defaults before saving, and a value the user clears SHALL be saved as null.

#### Scenario: Cleared default

- **WHEN** the user clears a pre-filled default and saves
- **THEN** the request sends null and the server does not apply the default.

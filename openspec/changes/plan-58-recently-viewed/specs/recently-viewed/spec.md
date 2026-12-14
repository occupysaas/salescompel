# Recently viewed

## ADDED Requirements

### Requirement: A write is a view

Creating or updating a record through the API SHALL record a view of it for the running user. A data load SHALL record none.

#### Scenario: Created record is recent

- **WHEN** a user creates two accounts and then updates the first
- **THEN** `GET recent` lists the first, then the second, for that user and nothing for other users.

### Requirement: View date fields

Every searchable record object SHALL have `LastViewedDate` and `LastReferencedDate`: datetime, nillable, filterable, sortable, neither createable nor updateable, without field-level security. Their value SHALL be the time the running user last viewed the record, or null.

#### Scenario: Per user

- **WHEN** one user views an account and another user queries its `LastViewedDate`
- **THEN** the first user reads a time and the second reads null.

#### Scenario: Filter and sort

- **WHEN** a user queries accounts with `LastViewedDate != null ORDER BY LastViewedDate DESC`
- **THEN** only the accounts they viewed are returned, newest first.

#### Scenario: Related rows

- **WHEN** a query reads `Account.LastViewedDate` through a contact, or `LastViewedDate` in a `Contacts` subquery
- **THEN** each value is that row's own view time for the running user.

#### Scenario: Not writable

- **WHEN** a user sends `LastViewedDate` in an update
- **THEN** the update is refused.

### Requirement: RecentlyViewed object

`RecentlyViewed` SHALL be queryable and describable by every API user and never writable. Its rows SHALL be the records the running user viewed and can still read, with `Id`, `Name`, `Type`, the two dates and the person fields the record's object has.

#### Scenario: Across objects

- **WHEN** a user views an account and then a contact and queries `RecentlyViewed ORDER BY LastViewedDate DESC`
- **THEN** the contact comes first with `Type` Contact and its first name, last name and email, then the account with `Type` Account and no person values.

#### Scenario: Access is rechecked

- **WHEN** a viewed record is deleted, or the user loses access to it or to its object
- **THEN** it no longer appears.

### Requirement: Recently used list views

`GET sobjects/{object}/listviews/recent` SHALL return the object's list views the caller opened through `describe`, `results` or the candidate `soql` resource, newest first, in the list view collection shape. At most 200 SHALL be kept per user and object.

#### Scenario: Order follows use

- **WHEN** a user opens All Accounts, then My Accounts, then All Accounts again
- **THEN** the response lists All Accounts, then My Accounts.

#### Scenario: Reading is not opening

- **WHEN** a user reads the list view collection or one entry
- **THEN** the recent list does not change.

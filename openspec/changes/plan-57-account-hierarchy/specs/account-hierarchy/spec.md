# Account hierarchy

## ADDED Requirements

### Requirement: Parent account field

`Account` SHALL have `ParentId`, a nillable, createable and updateable lookup to Account with relationship name `Parent` and child relationship name `ChildAccounts`, in every tenant's catalog and in describe.

#### Scenario: Describe

- **WHEN** a caller describes Account
- **THEN** `ParentId` is a reference to Account with relationship name `Parent`, and the child relationships include `ChildAccounts` on Account.`ParentId`.

#### Scenario: Existing tenant

- **WHEN** a tenant created before this change is migrated
- **THEN** its catalog matches a freshly seeded tenant's, and an unedited Account layout shows the field and the Child Accounts related list.

### Requirement: Acyclic hierarchy

A write SHALL be refused when it would make an account its own parent or the child of one of its descendants. The hierarchy SHALL have no depth limit.

#### Scenario: Cycle

- **WHEN** a caller sets an account's `ParentId` to itself, its child or its grandchild
- **THEN** the write fails with `CIRCULAR_DEPENDENCY` on `ParentId` and nothing changes.

#### Scenario: Deep hierarchy

- **WHEN** a caller creates nine levels of accounts
- **THEN** every create succeeds.

#### Scenario: Concurrent reparents

- **WHEN** two transactions reparent accounts of one tenant at the same time
- **THEN** they run one after the other, so no cycle can be stored.

### Requirement: Delete and undelete

Deleting an account SHALL clear `ParentId` on its child accounts. Undeleting it SHALL set `ParentId` back unless that would close a cycle.

#### Scenario: Restore

- **WHEN** a parent account is deleted and then undeleted
- **THEN** its child's `ParentId` is empty in between and the parent's ID afterwards.

### Requirement: Queries

SOQL SHALL support parent paths through `Parent`, filters on `ParentId` and the `ChildAccounts` child subquery.

#### Scenario: Both directions

- **WHEN** a caller selects `Parent.Parent.Name` from a grandchild and `(SELECT Name FROM ChildAccounts)` from its parent
- **THEN** the first returns the top account's name and the second the child accounts.

### Requirement: Data load

A data load SHALL set `ParentId` after all accounts are loaded, in any row order. The dry run SHALL NOT report `Account.ParentId` as absent.

#### Scenario: Child before parent

- **WHEN** `Account.csv` lists a child before its parent
- **THEN** both load and the child points at the parent.

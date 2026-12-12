# Account hierarchy

## Why

`Account` has no `ParentId`, so an org that uses parent and subsidiary accounts gets a `field-absent` blocker in the dry run and cannot load that column (G45-18).

## What Changes

Add `Account.ParentId`, a lookup to Account, for every tenant. Refuse a write that would make an account its own ancestor. Serve parent paths, `ParentId` filters and the `ChildAccounts` subquery in SOQL. Load the field as a deferred self-reference. Show a Parent Account field and a Child Accounts related list on the default Account layout.

## Impact

One migration adds a column, a catalog field, field permissions for the seeded profiles and the new default layout. Campaign's hierarchy check moves into shared code with no change in behavior. The public reference review, decisions and gaps are in the [compatibility record](../../../docs/compat/plan-57-account-hierarchy.md).

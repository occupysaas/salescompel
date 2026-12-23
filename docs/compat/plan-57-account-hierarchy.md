# Plan 57 — Account hierarchy compatibility record

Closes G45-18 in the [Plan 45 record](plan-45-data-load.md).

## Reference review

Read on 2026-12-11 in a browser session, because developer.salesforce.com
refuses automated readers. Paraphrased; nothing is reproduced. Sources are in
[sources.yaml](sources.yaml) as `h1` to `h3`.

| # | Statement | Source |
|---|---|---|
| H1 | `Account.ParentId` is a reference to Account, described as the ID of the parent object, if any. Its properties are Create, Filter, Group, Nillable, Sort and Update. Its relationship name is `Parent`. | h1 |
| H2 | An account's child accounts are read through `ChildAccounts`, and its parent through `Parent`; records can be filtered on a null or non-null parent ID. | h2 |
| H3 | `CIRCULAR_DEPENDENCY` is a documented status code for a circular dependency between records in an org; the page's example is two public groups that include each other. | h3 |

Not found on the pages read: the status code and message for an account that
names itself or a descendant as its parent, the field's label, and any limit
on the depth of an account hierarchy.

## Decisions

| ID | Decision |
|---|---|
| D57-01 | `Account.ParentId` is a nillable lookup to Account with relationship name `Parent` and child relationship `ChildAccounts` (H1, H2). Its label is `Parent Account ID`, following the `Parent Campaign ID` label Plan 41 observed; assumed. |
| D57-02 | No depth limit. Campaign's five levels are a Campaign rule (Plan 41); nothing read sets one for accounts. |
| D57-03 | An account that names itself, or an account below it, as its parent is refused with `CIRCULAR_DEPENDENCY` on `ParentId` (H3). The code for this case is assumed: a third-party support page reports it for accounts, and no Salesforce page read confirms it. The message is our own wording. |
| D57-04 | Deleting a parent account clears `ParentId` on its children (`SetNull`), as for campaigns. Undelete sets it back, unless that would now close a cycle; then it stays empty. |
| D57-05 | Writes are safe under concurrency. Every hierarchy write takes one advisory lock per tenant before any row lock: a reparent or restore exclusively (and then locks the ancestor rows), an account delete shared, so deletes don't wait on each other. A new child account locks no ancestor row: it can't close a cycle and there is no depth to keep stable, so a delete above it never waits on it (review of #81). Campaign keeps its rules: its child inserts share the lock and lock their ancestors, for the five-level limit. Both hierarchies use one implementation ([hierarchy.go](../../internal/records/hierarchy.go)). |
| D57-06 | A data load keeps the check (`LoadKeep`). `ParentId` loads in the references phase as a deferred self-reference, like Campaign's. |
| D57-07 | Existing tenants get the field after `OwnerId`, read access for the seeded Standard User and Read Only profiles (edit for Standard User), and the new default Account layout only if they never edited the old one. |
| D57-08 | The app needs no new page code: the Account layout gains a Parent Account field and a Child Accounts related list, which the existing record page renders. |

## Gaps

| # | Gap | What would settle it |
|---|---|---|
| G57-01 | The error code and message for an account cycle are assumed (D57-03) | Observe on an authorized org |
| G57-02 | The account hierarchy viewer page, hierarchy-based sharing and roll-ups are out of scope | A later plan |
| G57-03 | `Contact.ReportsToId` and other missing hierarchy fields are not added | A later plan; the shared check makes each a small change |
| G57-04 | A tenant that edited its Account layout doesn't get the field or the related list on the page (D57-07) | The tenant adds them in its layout |
| G57-05 | The field's label is assumed (D57-01) | Observe describe on an authorized org |

## Operator guide

Nothing to configure. After migration 29 (`0029_account_hierarchy.sql`) every tenant's Account has
`ParentId`. The dry run no longer reports the column as absent, and
`salescompel load` sets it once all accounts are in.

## Evidence

- [account_hierarchy_test.go](../../internal/platform/account_hierarchy_test.go) — `TestAccountHierarchyRules`, `TestAccountHierarchyDeleteAndUndelete`, `TestAccountHierarchyQueries`.
- [references_test.go](../../internal/load/references_test.go) — `TestAccountHierarchyLoads`.
- [field_types_test.go](../../internal/migration/field_types_test.go) — `TestCatalogSeedParity` covers migration 29 against a fresh seed.
- Acceptance step `accounts/jsforce-hierarchy` ([candidate-account-hierarchy.ts](../../compat/clients/node/src/candidate-account-hierarchy.ts)), CI only.

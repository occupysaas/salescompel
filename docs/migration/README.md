# Migration guides

To move an org, start with [Migrating from Salesforce](../migrating-from-salesforce.md),
which puts these steps in order.

| Step | Guide |
| --- | --- |
| Get an org out with `salescompel extract`, in full or only what changed | [Extract from an org](extract.md) |
| Build a bundle yourself | [Bundle format](bundle-format.md) |
| See what won't carry over, without changing anything | [Import dry run](dry-run.md) and its [reason codes](dry-run-codes.md) |
| Load the data and files, resume a load, apply a delta | [Loading data](load.md) |
| Compare what was loaded with its source | [Checking a load or export](reconcile.md) |
| Rehearse the whole cutover in a staging tenant, and plan the weekend | [Rehearsing a cutover](cutover.md) |
| Move a tenant to another SalesCompel server | [Exporting a tenant](export.md) |

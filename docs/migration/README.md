# Migration handoff from Plan 1

To move an org, start with [Migrating from Salesforce](../migrating-from-salesforce.md), which puts these steps in order.

The portable bundle and migration procedure remain specified in the roadmap. Plan 1 produces contracts for Account/Contact relationships, external IDs, metadata and independent user locale settings that a later importer must preserve. It does not implement or certify export/import.

The first migration rehearsal must export fixture data plus field metadata and user-setting mappings, import into an isolated SalesCompel tenant, then rerun this laboratory against the candidate. Compare persisted values, relationship identity, permissions, language/locale and metadata; record exact schema/API versions. Keep audit provenance, custom translations and credentials separate. A CSV-only success is not an organization migration.

## Import dry run

Plan 44 adds `salescompel import dry-run`, which reports what an import would and would not bring across without changing anything. See the [dry-run guide](dry-run.md), the [reason codes](dry-run-codes.md) and the [bundle format](bundle-format.md).

## Connected extraction

Plan 47 adds `salescompel extract`, the third way in: it signs in to an org you authorize and writes a SalesCompel bundle with its data, metadata and files, ready for the dry run. See the [extract guide](extract.md).

## Checking and moving a tenant

[Reconcile the load or source export](reconcile.md) to review field, relationship
and file differences. To move a SalesCompel tenant, [export and reload its bundle](export.md).

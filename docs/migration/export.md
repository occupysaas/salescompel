# Exporting a SalesCompel tenant

## Gaps to review first

- The bundle includes live rows. Recycle-bin records, historical load runs
  and their source ID mappings stay behind. Keep original migration inputs
  and reports if you need that provenance.
- OpportunityHistory is exported and loads as data. Other history, feed
  and share objects are skipped, and the manifest lists each skipped object
  that the API offers as `inaccessible`. The API offers a share object only
  while its record object's org-wide default is Private or Public Read Only.
  Manual shares never travel, and the export check does not report share
  objects. Passwords, login methods, OAuth tokens and secrets are excluded.
  Arrange access separately on the destination.
- Export reads through the API over time. Pause edits if possible. An omitted
  record edited later can appear as an explained change during reconciliation.
  Servers with the same tenant name can generate the same org ID, so check
  the source identity before combining migrations.

See the [object and metadata inventory](../compat/plan-46-reconciliation-export.md#what-a-salescompel-export-contains)
for the fixture counts and omissions.

## Running the export

```sh
salescompel export --tenant "$SOURCE_TENANT" --out ./bundle
salescompel import reconcile --tenant "$SOURCE_TENANT" --out ./source-check ./bundle
```

Set the records and identity runtime connections (`DATABASE_URL` and
`AUTH_DATABASE_URL`). Metadata retrieval also uses the operator connection
`MIGRATION_DATABASE_URL`. For data and files only, use `--no-metadata`.
Export runs through the platform HTTP handler in process. The acting user
defaults to the first active System Administrator. Use `--as <username>`
to select an active user with View All Data or Modify All Data. The CLI
keeps the export token in memory and revokes it when the command ends.
The token lasts 24 hours, because the export cannot refresh it. An export
that runs longer fails with "the source session expired or the access token
is invalid; sign in again and rerun" and keeps no partial output.

An export with metadata runs the tenant's metadata jobs in process, its own
retrieve job and any job already queued for the tenant. It never touches
another tenant's jobs. When the extraction ends, the export lets a running
job finish before it exits.

API version defaults to 65.0. Select another with `--api-version`.
Use `--objects A,B` to select data objects, `--no-data` or `--no-files` to
omit those parts, and `--force` to replace existing output. A partial
selection limits what you can restore.

## What travels

The version 1 manifest identifies the source kind as `salescompel`, lists
file sizes and SHA-256 digests, and records inaccessible items. Read it
alongside the export summary. Object CSVs live in `data/`, retrievable
Metadata API components in `metadata/`, and file bodies in `files/<sha256>`.
Attachment bodies and ContentVersion revisions can share identical bytes.
See the [bundle format](bundle-format.md).

## Reloading into another SalesCompel

Provision a fresh destination tenant. Set the operator connection for the
destination before running these commands. Pass the same bundle path each time.

```sh
salescompel import dry-run --tenant "$DEST_TENANT" --out ./preview ./bundle
salescompel import load --tenant "$DEST_TENANT" --out ./loaded ./bundle
salescompel import reconcile --tenant "$DEST_TENANT" --out ./restored-check ./bundle
```

Resolve invalid inputs and review blockers before loading. If you accept a
documented blocker, pass `--accept-blockers` to the load. Check load failures,
skips and the reconciliation verdict, then read representative records by ID
and download a file from the destination. See [loading data](load.md) and
[reading the reconciliation report](reconcile.md#reading-the-verdict).

# Stability

SalesCompel is in `0.x`: an early preview. This page says what may change
between releases, so you know what an upgrade can break.

## Versions

A version is `0.MINOR.PATCH`.

- A **patch release** (`0.1.1`) carries only fixes. Upgrading to it never
  needs changes on your side.
- A **minor release** (`0.2.0`) may change anything below. Each change
  comes with an entry in the [changelog](../CHANGELOG.md) and an upgrade
  path in its "Upgrading" section.

Every release's changelog has an "Upgrading" section, even when it says
there's nothing to do.

## What the promise covers

These change only in a new minor version, with a changelog entry and an
upgrade path:

- **The Salesforce-compatible APIs:** REST, SOAP, Bulk API 2.0, Composite,
  the Metadata API and the OAuth endpoints, at the API versions a release
  serves.
- **The command-line tool:** `salescompel` commands, flags and exit codes.
- **Environment variables and configuration.**
- **The database upgrade path:** each release's migrations upgrade a
  database from the previous release. Migrations are forward-only; the way
  back is the backup you take before upgrading (see
  [Deployment](deployment.md#backups-upgrade-and-rollback)).

For example, renaming a CLI flag needs a minor version, and the changelog
says which flag replaces it.

## What it doesn't cover

- **The web app.** Screens, labels and navigation can change in any
  release.
- **Go packages under `internal/`.** They aren't a library.
- **The `candidate/*` endpoints** under `/services/data/v65.0/candidate/`.
  They're the web app's own API and change with it.

## After 0.x

A `1.0` release will come with its own, stronger promise. Until then, pin
the version you run, read the "Upgrading" section before each upgrade, and
take a backup first.

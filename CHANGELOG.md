# Changelog

## [Unreleased]

- **Client access.** Sign in with OAuth, query records with SOQL, and use the
  recycle bin, Bulk API 2.0 and Composite requests. See the supported
  [login flows](docs/compat/plan-26-oauth-login.md),
  [query features](docs/compat/plan-29-soql-engine.md) and
  [Composite trees](docs/compat/plan-56-composite-tree.md).
- **Custom data and access.** Define objects and fields, grant permissions
  through profiles and permission sets, and share individual records.
  See [field types](docs/compat/plan-28-field-types.md) and
  [sharing](docs/compat/plan-34-sharing.md).
- **Sales workspace.** Work with leads, opportunities and campaigns in the
  browser. Search records, build reports, prepare quotes and work in multiple
  currencies. See [reports](docs/compat/plan-43-reports-dashboards.md),
  [quotes](docs/compat/plan-53-quotes.md),
  [currency support](docs/compat/plan-54-multi-currency.md) and
  [translations](docs/compat/plan-55-translations.md).
- **Migration.** Check a bundle before import, load its records and files,
  and reconcile the result. See the [dry-run guide](docs/compat/plan-44-dry-run-report.md)
  and [export and reconciliation guide](docs/compat/plan-46-reconciliation-export.md).
- **Distribution.** The release pipeline builds archives with checksums and
  a Linux container image. The first release waits for the security review
  and first-run docs. See the [pipeline record](docs/compat/plan-49-release-pipeline.md).
- **First run.** Try SalesCompel with one `docker compose up` from the
  [quickstart](docs/quickstart.md), and run it for real with the
  [deployment guide](docs/deployment.md). The
  [compatibility page](docs/compatibility.md) lists the gaps first, and
  [Migrating from Salesforce](docs/migrating-from-salesforce.md) walks an org
  across. `salescompel user create` takes `SALESCOMPEL_IF_EXISTS=keep` to
  leave an existing user unchanged. See the [stability promise](docs/stability.md)
  for what may change between `0.x` releases.

### Upgrading

What an upgrade may change is in the [stability promise](docs/stability.md).
Take a database backup before applying migrations. To roll back, restore that
backup and run the previous binary. See [Upgrade and rollback](RELEASING.md#upgrade-and-rollback).

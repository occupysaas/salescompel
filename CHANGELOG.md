# Changelog

## [Unreleased]

- **Named and External Credentials.** Create them in Setup, or deploy and
  retrieve them with the Metadata API. Secrets are encrypted with keys the
  operator sets, and are never retrieved or shown again. Nothing sends a
  callout through them yet. See the
  [gaps](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-104-named-credentials-callouts.md)
  and the [keys](https://github.com/occupysaas/salescompel/blob/main/docs/deployment.md).
- **User Interface API.** Read object info, picklist values, layouts and
  records under `/services/data/v65.0/ui-api/`, and create, update and
  delete records there, with the same access rules as REST. See the
  [gaps](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-99-ui-api-records.md).
- **User Interface API lists.** Read the records of list views, the list
  views of an object, the Recent lists, a record's related lists and lookup
  suggestions under `/services/data/v65.0/ui-api/`, with the same access
  rules as REST. See the
  [gaps](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-100-ui-api-lists.md).
- **Bulk API 1.0.** Older clients can load and query records in batches under
  `/services/async/65.0/`, as CSV, XML or JSON. See the
  [gaps](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-91-bulk-api-1.md).
- **GraphQL.** Read records, counts and object info with one query at
  `/services/data/v65.0/graphql`, with the same access rules as REST. It is
  read-only for now. See the
  [gaps](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-101-graphql-api.md).
- **Databases that sort by byte value.** SalesCompel can now be installed on a
  database with the `C`, `POSIX` or `C.UTF-8` collation, which it used to
  refuse. A linguistic collation is still recommended
  ([Deployment](https://github.com/occupysaas/salescompel/blob/main/docs/deployment.md#database)).
  A database that doesn't store UTF-8 is refused with a clear message.
  Reported by thebardan; TheShinySylveon worked out the fix.
- **Home pages with charts.** Home now sums up open and closing deals, won
  amounts by month, new leads and the tasks that are due, for you or for
  everyone. Sales, Service, Marketing and Settings each have a home page, first
  in their menus. The list of every object moved from Home to Settings home.
- **Drop-downs and text boxes.** Drop-downs are as tall as the buttons beside
  them, on lists, reports, dashboards, approvals and in Setup. Text boxes
  follow the dark theme everywhere.
- **Reports and Dashboards.** Each has its own sidebar entry instead of sharing
  Analytics, and "New report" and "New dashboard" are buttons.
- **Menu button.** It is black in the light theme too, like the other buttons in
  the top bar.

## [0.1.1]

- **Names in lists.** Lists showed the ID of a related record, such as an
  opportunity's account or owner. They now show its name, link to it and sort
  by it. If you can't read that kind of record, you still see the ID.
- **Quickstart.** The first `docker compose up -d` could fail at `migrate` with
  "connection refused", because the database was reported ready too early.

**Upgrading:** there are no database changes. With Docker Compose, set
`SALESCOMPEL_VERSION=0.1.1` in `.env` and run `docker compose up -d`. The
quickstart fix is in `compose.yaml` and matters only for a new database.

## [0.1.0]

The first release: an early preview for new teams and simple Salesforce orgs.
`1.0` will be the finished product. Until then a minor version may change
things, with upgrade steps
([what may change](https://github.com/occupysaas/salescompel/blob/main/docs/stability.md)).

- **Sales, in the browser.** Leads, accounts, contacts, opportunities, quotes,
  campaigns, activities, email, forecasts, reports and dashboards, in five
  languages and light and dark themes.
- **Salesforce-compatible APIs.** OAuth, REST, SOQL, Composite, Bulk API 2.0,
  parts of SOAP and the Metadata API, all at version 65.0, so standard clients
  can connect.
- **Your own setup.** Custom objects and fields, formulas, validation rules,
  roll-ups, permissions and sharing, flows, workflow rules and approvals, where
  SalesCompel supports what they use.
- **Sign-in** with passwords or an OpenID Connect provider such as
  [zeroauthy](https://github.com/occupysaas/salescompel/blob/main/docs/sign-in-providers.md).
- **Migration.** Check an org before you move it, load it, apply later changes
  and rehearse the cutover
  ([guide](https://github.com/occupysaas/salescompel/blob/main/docs/migrating-from-salesforce.md)).

**Not included:** Apex, Lightning components, Aura and Visualforce, the GraphQL
API, Bulk API 1.0 and Service Cloud, among others. Read
[Compatibility](https://github.com/occupysaas/salescompel/blob/main/docs/compatibility.md) first: it starts with
what doesn't work yet. To try SalesCompel, follow the
[quickstart](https://github.com/occupysaas/salescompel/blob/main/docs/quickstart.md).

New since `0.1.0-rc.1.3`:

- **Header.** It is slimmer. A globe holds the language, and a user menu holds
  the theme and Sign out, which moved there from the sidebar. There is a link to
  the documentation, and the area selected in the sidebar shows beside the
  logo.
- **Sidebar.** The button that hides the sidebar is now a small tile beside
  Home, and the placeholder "Workspace / 01" is gone. Recycle Bin is under
  Settings.
- **Reports name the release.** Dry-run, load, reconcile and cutover reports
  from a released build said version `dev`.
- **Server log.** When a request fails unexpectedly, the log now names the kind
  of failure. The client still sees only "Request failed".

**Upgrading:** from `0.1.0-rc.1.3` there are no database changes. With Docker
Compose, set `SALESCOMPEL_VERSION=0.1.0` in `.env` and run
`docker compose up -d`. From an earlier candidate, back up the database and run
`salescompel migrate up` with the new version before you start it.

## [0.1.0-rc.1.3]

- **New sidebar.** Home, Sales, Service, Marketing and Settings are tiles,
  and the menu of the chosen one shows below them. Forecasts is now under
  Sales, and Products, Price Books, automation and Setup are under Settings.
- **Search by type.** Choose the type of record next to the search box.
- **Person accounts.** `PersonHasOptedOutOfEmail` is never blank; it is false
  by default. Whoever can edit an Account can now edit it.
- **Loading metadata.** `import load` and `cutover rehearse` failed with a
  row-level security error for the documented operator login. They no longer do.
- **Metadata the deploy refuses** no longer stops an import. The dry run
  reports it as a blocker (`metadata-refused`), and with `--accept-blockers`
  the load leaves it out and lists it. Only damaged files stay invalid input.
- **Permission set assignments and public group members load.** They used to
  fail on every row. Permission sets, object permissions and field permissions
  come from the metadata, so their rows no longer count as failures.
- **Users whose profile has no match** get Minimum Access when imported. They
  got the profile of the person running the import, usually an administrator.
  If you imported with an earlier version, check the profiles of the users you
  haven't activated yet.
- **Reconcile** explains rows of objects SalesCompel doesn't have instead of
  reporting each as an unexplained loss.
- **Extracting with `--sf-org`** works with Salesforce CLI versions that hide
  the access token in `sf org display`.

**Upgrading:** back up the database, then run `salescompel migrate up` with
the new version before you start it. It applies migration 0054. With Docker
Compose, set `SALESCOMPEL_VERSION=0.1.0-rc.1.3` in `.env` and run
`docker compose up -d`.

`0.1.0-rc.1.2` was not published. Its changes are in this version.

## [0.1.0-rc.1.1]

- **Sign in with zeroauthy** or another OpenID Connect provider, next to
  passwords
  ([guide](https://github.com/occupysaas/salescompel/blob/main/docs/sign-in-providers.md)).
  Users have a Federation ID.
- **Sidebar.** It shows only pages that exist. Home, List emails, Flows,
  Workflow rules and Assignment rules are now linked, and the "Planned"
  entries are gone. Objects you can't query are left out.

**Upgrading:** back up the database, then run `salescompel migrate up` with
the new version before you start it. It applies migrations 0052 and 0053.
With Docker Compose, set `SALESCOMPEL_VERSION=0.1.0-rc.1.1` in `.env` and run
`docker compose up -d`.

## [0.1.0-rc.1]

The first release candidate, for trying SalesCompel and testing its
installation. Don't put data you can't lose in it.

- **Client access.** Sign in with OAuth, query records with SOQL, and use the
  recycle bin, Bulk API 2.0 and Composite requests. See the supported
  [login flows](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-26-oauth-login.md),
  [query features](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-29-soql-engine.md) and
  [Composite trees](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-56-composite-tree.md).
- **Custom data and access.** Define objects and fields, including formula and
  roll-up summary fields, enforce validation rules, grant permissions
  through profiles and permission sets, and share individual records.
  See [field types](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-28-field-types.md) and
  [sharing](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-34-sharing.md).
- **Sales workspace.** Work with leads, opportunities and campaigns in the
  browser. Search records, build reports, prepare quotes and work in multiple
  currencies. See [reports](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-43-reports-dashboards.md),
  [quotes](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-53-quotes.md),
  [currency support](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-54-multi-currency.md) and
  [translations](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-55-translations.md).
- **Automation.** Run flows (record-triggered, scheduled and screen flows),
  workflow rules, processes, approval processes, lead assignment rules and
  duplicate rules, where SalesCompel supports what they use. What doesn't run
  is in [Compatibility](https://github.com/occupysaas/salescompel/blob/main/docs/compatibility.md).
- **People, email and planning.** Turn on person accounts, send email with
  templates and attachments, send one template to a list, track bounces, forecast, and assign
  accounts to territories. See [email](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-80-email-deliverability.md),
  [person accounts](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-78-person-accounts.md),
  [forecasts](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-81-forecasting.md) and
  [territories](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-82-territories.md).
- **Limits.** Sign-in and API requests are throttled, and each organization has
  daily API, Bulk and email allowances. See the
  [security review](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-48-security-review.md).
- **Migration.** Extract an org, check the bundle before import, load its
  records and files, apply later changes as deltas, and reconcile the result. Rehearse the whole cutover in a staging tenant with
  [`salescompel cutover rehearse`](https://github.com/occupysaas/salescompel/blob/main/docs/migration/cutover.md).
  See the [dry-run guide](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-44-dry-run-report.md)
  and [export and reconciliation guide](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-46-reconciliation-export.md).
- **Distribution.** The release pipeline builds archives with checksums and
  a Linux container image. See the [pipeline record](https://github.com/occupysaas/salescompel/blob/main/docs/compat/plan-49-release-pipeline.md).
- **First run.** Try SalesCompel with one `docker compose up` from the
  [quickstart](https://github.com/occupysaas/salescompel/blob/main/docs/quickstart.md), and run it for real with the
  [deployment guide](https://github.com/occupysaas/salescompel/blob/main/docs/deployment.md). The
  [compatibility page](https://github.com/occupysaas/salescompel/blob/main/docs/compatibility.md) lists the gaps first, and
  [Migrating from Salesforce](https://github.com/occupysaas/salescompel/blob/main/docs/migrating-from-salesforce.md) walks an org
  across. `salescompel user create` takes `SALESCOMPEL_IF_EXISTS=keep` to
  leave an existing user unchanged. See the [stability promise](https://github.com/occupysaas/salescompel/blob/main/docs/stability.md)
  for what may change between `0.x` releases.

### Upgrading

What an upgrade may change is in the [stability promise](https://github.com/occupysaas/salescompel/blob/main/docs/stability.md).
Take a database backup before applying migrations. To roll back, restore that
backup and run the previous binary. See [Upgrade and rollback](https://github.com/occupysaas/salescompel/blob/main/RELEASING.md#upgrade-and-rollback).

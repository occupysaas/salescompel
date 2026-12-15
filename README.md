# SalesCompel

SalesCompel is an open-source sales CRM that speaks the Salesforce APIs, so
standard Salesforce clients and tools work with it. It runs on Go and
PostgreSQL, keeps each tenant's data isolated, and can import an org with a
dry-run report that names what won't carry over.

SalesCompel is an early `0.x` preview for new teams and simple orgs. See
[what may change between releases](docs/stability.md).

## Get started

- [Quickstart](docs/quickstart.md): try it on your machine with Docker
  Compose.
- [Deployment](docs/deployment.md): run it for your team.
- [Compatibility](docs/compatibility.md): what doesn't work yet, then what
  does.
- [Migrating from Salesforce](docs/migrating-from-salesforce.md): move an
  org.
- [Stability](docs/stability.md): what the `0.x` releases promise.

See the [first release roadmap](docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md) for the current order of work, the [compatibility roadmap](docs/plans/2026-10-14-salesforce-compatibility-roadmap.md) for the proposed architecture, migration strategy, and certification milestones, and the [parity roadmap and estimates](docs/plans/2026-12-12-parity-roadmap-and-estimates.md) for where we stand, measured pace and calendar estimates to parity.

## UI prototype

![SalesCompel exploratory UI showing the Contacts list and grouped navigation](docs/pics/ui-prototype.png)

The early Vue prototype lets people explore Account/Contact lists, details and
create/edit flows using synthetic data. It includes light/dark themes, Pinia,
Vue Router, localization and RTL support. Unimplemented destinations are disabled
and marked **Planned**. Preview edits stay in memory and do not call the backend.
See the [prototype walkthrough](docs/compat/ui/preview-walkthrough.md) to run it
locally and understand its scope.

## Roadmap and progress

The next goal is a `0.x` early preview for new teams and simple Salesforce orgs:
a working sales CRM with a Salesforce-compatible API that standard clients can
use, and an import with a dry-run report naming what will not carry over.

Apex, Flow and custom UI (LWC, Aura, Visualforce) are excluded from that first
release and come later. Orgs that rely on them will not be able to move yet. The
preview is not certified and does not claim 1:1 Salesforce compatibility. See the
[first release roadmap](docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md).

The table below tracks the longer-term certification milestones. Completed work
packages include the compatibility laboratory, the Go/PostgreSQL candidate
walking slice, an accepted eleven-scenario reference baseline, bounded
metadata/catalog improvements, external-ID body validation, atomic Composite
writes and the early UI prototype. These are subsystem deliveries; no full program
milestone has a recorded exit-gate pass yet.

| Milestone | Current status | Remaining focus |
| --- | --- | --- |
| M0 — Target inventory | Partial | Required features, integrations, packages and operating targets |
| M1 — Behavior laboratory | Partial; pilot baseline accepted | Broader client coverage, CLI/plugin runners and repeatable evidence |
| M1R — Release-history review | Partial | Complete source inventory and reconcile relevant changes |
| M2 — Platform walking slice | Walking slice accepted; milestone open | Remaining milestone dependencies and exclusions |
| M3 — Protocol and query fidelity | Early implementation | REST/query semantics, external IDs, SOAP, Bulk and identity |
| M4 — Metadata and security | Bounded slices implemented | Dynamic schema, deployment, permissions and sharing |
| M5 — Migration | Planning and contracts | Import/export, resumability, deltas and reconciliation |
| M6 — Sales workflows and UI | Early prototype implemented | Broader sales workflows, reporting and localized acceptance |
| M7 — Automation and customization | Feasibility work remains | Formulas, Flow, Apex and imported component runtimes |
| M8 — Integrations and events | Contract outlines | Integration APIs, event delivery and reconnect/retry behavior |
| M9 — Production certification | Not reached | Migration rehearsals, security, performance, recovery and cutover |
| M10 — Wider Salesforce coverage | Scope-dependent | Separate inventories and certification for additional clouds/profiles |

About 30 feature-sized plans have merged toward the first release, Plan 40
most recently; the release plans 48–50 remain. The
[parity roadmap and estimates](docs/plans/2026-12-12-parity-roadmap-and-estimates.md)
(2026-12-12) has the current status of each milestone and budgets the rest at
about **150–305 plans** to M9. Built almost entirely with AI at the measured
pace, that is about 1–3 weeks to the first release, 1.5–5 months to Sales Cloud
parity without Apex and custom UI, and 6–20 months (most likely about a year) to
certified core-platform parity. These are judgments, not forecasts. M10 needs
separately bounded inventories.

OAuth login and identity now support authorization code with PKCE, refresh, JWT
bearer and client credentials. See the [Plan 26 operator guide and gaps](docs/compat/plan-26-oauth-login.md).
Plan 27 provides explicit migrations, tenant row-level security and dynamic
objects and fields. See the [operator guide and verification](docs/compat/plan-27-dynamic-schema.md).
Plan 28 adds typed fields (numbers, currency, percent, dates, checkboxes,
picklists, email, phone, URL, lookup, master-detail, auto-number), compound
Name and Address and common standard Account/Contact fields. See the
[field types guide and verification](docs/compat/plan-28-field-types.md).
Plan 29 replaces the bounded query grammar with one SOQL engine. It ships
typed string, number, date and boolean filters; parent paths up to five levels;
one-level child subqueries; `COUNT()`, `COUNT(field)`, `SUM`, `AVG`, `MIN` and
`MAX`, `GROUP BY` and `HAVING`; date literals and date functions; multi-key
`ORDER BY` with null placement; `LIMIT`/`OFFSET`; `WITH SECURITY_ENFORCED` and
`WITH USER_MODE`; column metadata for plain, parent, child and aggregate
columns; and server-side paging with `nextRecordsUrl` and query locators.
Unmodified `sf data query`, JSforce `autoFetch` over 4,500 rows and
simple-salesforce `query_all` pass full candidate acceptance.

Plan 29 does not yet support `TYPEOF`, `USING SCOPE`, `FOR VIEW`/`FOR
REFERENCE`/`FOR UPDATE`, `GROUP BY ROLLUP`/`CUBE`/`GROUPING()`, `FORMAT()` or
`convertCurrency()`, configured fiscal periods, user time zones and locales,
independent paging of child subquery results (a parent with more than 2,000
matching child rows fails closed with `QUERY_TOO_COMPLICATED` unless the
subquery carries a `LIMIT` of 2,000 or less; child results never carry their
own `nextRecordsUrl`), or results above 50,000 IDs in one locator. SOSL is
Plan 42; Bulk query is Plan 32; Composite query
subrequests are Plan 31. See the
[SOQL engine record, operator limits and verification](docs/compat/plan-29-soql-engine.md).
Plan 30 adds audit fields and `IsDeleted` on every record object, a 15-day
Recycle Bin (delete, `undelete` and `emptyRecycleBin` through a partner SOAP
endpoint and a web page, `salescompel recyclebin purge` to clear expired rows),
`queryAll`, `updated` and `deleted`, 15- and 18-character IDs, `/limits` and
`Sforce-Limit-Info`, and conditional headers with `ETag`. It passed CI acceptance
and is merged. Plan 48 adds the refusal of requests over `DailyApiRequests`.
Not yet supported: parent paths and subqueries in `queryAll` over deleted rows, a
storage-based bin capacity, setting audit fields on create, `If-Modified-Since`
on describe, conditional headers in Composite and Collections, and `hardDelete`.
See the [record lifecycle record, operator guide and gaps](docs/compat/plan-30-record-lifecycle.md).
Plan 32 adds Bulk API 2.0 (ingest and query jobs, CSV results, abort, delete, job lists, `DailyBulkApiBatches` in `/limits`) and generic upsert by External ID or Unique fields on every record object. It passed CI acceptance and is merged. Jobs run on workers: `serve --bulk-workers=N` (default 2, `0` off) or `salescompel bulk worker [--workers N]`. Not yet supported: S3 storage, relationship columns by external ID, `resultPages` ([G32-11](docs/compat/plan-32-bulk-api.md#gaps)). Plan 48 refuses new jobs over the daily Bulk allowances. See the [Bulk API record, operator guide and gaps](docs/compat/plan-32-bulk-api.md).
[Plan 25 foundation decisions](docs/compat/plan-25-foundation-decisions.md)
now define the bounded REST, query and external-ID defaults and remaining gaps. See the
[progress roadmap and estimate assumptions](docs/plans/2026-10-20-progress-and-remaining-roadmap.md)
and the [full architecture and milestone gates](docs/plans/2026-10-14-salesforce-compatibility-roadmap.md).

Plan 37 adds Leads with a status path and permission-aware conversion to new
or existing Accounts and Contacts, with an optional Opportunity and primary
contact role. Conversion applies the caller’s record and field access in one
transaction. The Convert page and converted Leads link to the resulting records.
Full CI acceptance is pending. See the
[implementation record, evidence and gaps](docs/compat/plan-37-leads-conversion.md).

Plan 43 adds Tabular and Summary reports and dashboards with metrics, tables
and bar charts. Users can save definitions in Private or Public folders.
Public writes require Manage Reports in Public Folders or Manage Dashboards
in Public Folders, respectively.
Each run uses the viewer’s record and field access, including for totals.
See the [implementation record, performance measurement and gaps](docs/compat/plan-43-reports-dashboards.md).

## License

SalesCompel is licensed under the [Apache License, Version 2.0](LICENSE) (SPDX: Apache-2.0).

Contributions follow the [clean-room policy](CLEAN_ROOM.md).

## Compatibility laboratory

[Plan 1](docs/plans/2026-10-15-plan-1-compatibility-laboratory.md) is implemented as an offline specification and test laboratory. See [setup, live-test prerequisites, and recovery](docs/compat/README.md).

```sh
npm ci --prefix compat/clients/node --ignore-scripts
npm --prefix compat/clients/node run check
```

The candidate supports [Composite and sObject Collections](docs/compat/plan-31-composite-collections.md) (Plans 24 and 31): Composite runs subrequests in order in one transaction, with optional `allOrNone` (default false, a savepoint per subrequest), record create, read, update, delete, Account `Compat_Key__c` upsert, query and nested Collections subrequests, and `@{ref.path}` references. sObject Collections serves create, update, upsert, delete and retrieve. [Composite Graph and Composite Batch](docs/compat/plan-51-composite-graph-batch.md) (Plan 51) are served: Graph runs each graph all-or-nothing with documented limits, and Batch runs up to 25 independent subrequests with optional `haltOnError` (a storage failure rolls back the whole Batch, see the record's gaps). QueryAll subrequests and subrequest headers remain deferred.

The [candidate OpenAPI contract](api/candidate-openapi.yaml) describes the implemented routes and is served through authenticated GET `/services/data/v65.0/openapi.yaml`. The [broader proposed REST contract](api/openapi.yaml) retains future surfaces; see the [Plan 2 implementation guide](docs/compat/plan-2-implementation.md) for the candidate boundary. Official Salesforce schema fixtures retain their own licenses; see [provenance](compat/fixtures/openapi/salesforce/provenance.json). The [Plan 4 pilot baseline](docs/compat/plan-4-reference-baseline.md) records two repeatable live reference captures; no candidate Salesforce compatibility certification has been performed.

## Platform walking slice

[Plan 2](docs/superpowers/plans/2026-10-15-plan-2-platform-walking-slice.md) implements persistent Account/Contact CRUD, describe, limited queries, external-ID upsert, provisioned bearer authentication and a localized Vue editor. See the [setup and verification guide](docs/compat/plan-2-implementation.md). The roadmap also tracks [M1R release-history review](docs/plans/2026-10-14-salesforce-compatibility-roadmap.md#m1r--salesforce-release-notes-and-changelog-review).

The [Plan 16 local candidate acceptance](docs/compat/plan-16-cli-query-column-metadata.md) records two complete sequential passing runs across database, real clients, restart and browser gates.

The candidate is not production-ready or certified Salesforce-compatible. The eleven-scenario reference baseline is recorded; broader M1 obligations and the wider protocol/security/migration surfaces remain pending.

## Catalog upgrades

Plan 27 uses explicit, forward-only migrations rather than startup catalog
mutation. Stop old instances and back up first, then run `salescompel migrate up`
with `MIGRATION_DATABASE_URL`. Serve uses separate record (`DATABASE_URL`) and
identity (`AUTH_DATABASE_URL`) credentials and refuses owner privileges. Exact
legacy catalog v1/v2/v3 layouts are adopted without rewriting business or OAuth
state. Rollback restores the backup. See the [operator guide](docs/compat/plan-27-dynamic-schema.md#operator-setup-and-upgrade).

## Metadata API worker

The server accepts Metadata API deploy and retrieve requests (SOAP
`/services/Soap/m/65.0` and REST `/services/data/v65.0/metadata/deployRequest`)
and queues them, but it never applies a deployment: it has no owner
credentials. Run `salescompel metadata worker` beside `salescompel serve`, with
`MIGRATION_DATABASE_URL` set to the owner database URL. The worker listens on
the `sc_metadata_jobs` channel, polls every second as a fallback, applies jobs
per tenant in arrival order, and marks a job it finds left in progress as
Failed ("The deployment was interrupted"). Without a worker, jobs stay Pending.
The Validation Rules Setup page saves through the same queue and waits for the
worker; without one, a save answers 503 when the request runs out of time, and
the change applies once a worker starts.
The acceptance harness starts the worker beside the candidate server.

## Behind a reverse proxy

`salescompel serve` throttles sign-in and token requests by client address
(`--auth-rate`, `--auth-burst`). Behind a reverse proxy or load balancer it
sees only the proxy's address, so all clients share one bucket, and a few junk
requests per second can keep every tenant from signing in. Name the proxy's
range with `--trusted-proxy` (repeatable), for example
`--trusted-proxy 10.0.0.5/32`: the server then takes the client from the
proxy's `X-Forwarded-For`. The range must hold only your proxies, never
clients, because whoever is in it chooses the address it is counted as. See
the [operator guide](docs/compat/plan-48-security-review.md#operator-guide).

## Bulk API worker

`salescompel serve` runs Bulk API 2.0 workers itself: `--bulk-workers=N` sets
how many (default 2, `0` turns them off). They use their own database pool of
2N+2 connections. To run them in a separate process, start
`salescompel bulk worker [--workers N]` with the same `DATABASE_URL`. Leases
last 2 minutes on the app clock, so keep host clocks in sync. See the
[operator guide](docs/compat/plan-32-bulk-api.md#operator-guide).

# SalesCompel — Design: first release roadmap (Plans 25 onward)

- **Status:** Accepted by the maintainer on 2026-11-04: exclude Apex, Flow and custom UI from the first release and add them later, with new teams and simple orgs as the audience. The first release is a `0.x` early preview. Plan numbers and order may change by maintainer decision without breaking the "Needs" column.
- **Date:** 2026-11-04
- **Scope:** the shortest path from the current candidate to an early preview people can use, and the order of work after it.
- **Inputs:** the [compatibility roadmap](../../plans/2026-10-14-salesforce-compatibility-roadmap.md), the [progress roadmap](../../plans/2026-10-20-progress-and-remaining-roadmap.md), and zeroauthy's [roadmap](https://github.com/occupysaas/zeroauthy/blob/main/docs/superpowers/specs/2026-10-19-zeroauthy-management-roadmap-design.md) and [v1.0 scope](https://github.com/occupysaas/zeroauthy/blob/main/docs/superpowers/specs/2026-11-02-zeroauthy-v1-release-scope.md) as the pattern.

This roadmap sets the order of work and what the first release must do. It does not replace the architecture, clean-room, licensing, localization or OpenAPI policies in the compatibility roadmap. M0–M10 gates stay as the definition of certification. The first release does not pass them and does not claim to.

## 0. Where we are (2026-11-04)

Plans 1–24 are recorded in the [progress roadmap](../../plans/2026-10-20-progress-and-remaining-roadmap.md) and `docs/compat/`, except that Plan 20 has a design and plan but no execution.

| Area | Works today |
| --- | --- |
| API | 20 candidate operations for Account and Contact: describe, CRUD, limited query, external-ID upsert, atomic Composite writes, served OpenAPI |
| Auth | Provisioned bearer tokens and `/services/oauth2/userinfo`; no OAuth login flows |
| Data | PostgreSQL with a fixed catalog of two objects and synthetic custom fields; tenant isolation in application code only |
| UI | A connected Account/Contact editor and a separate exploratory preview with synthetic data |
| Tests | One acceptance script (`scripts/check-candidate-acceptance.sh`) covering real clients, restart, browser and cleanup |
| Migration | Contracts and planning only |

**Why this roadmap exists.** After 24 plans the candidate has about 3,000 lines of production Go. The existing budget of 185–350 further plans before any release assumes that every gate closes first. Several plans are blocked on live evidence (5, 10, 14), and the M0 inventory waits on a customer inventory that does not exist.

zeroauthy shipped sooner by making plans feature-sized, naming the client that proves each one, logging gaps rather than waiting on them, and cutting a release from what already worked.

## 1. Goal and ground rules

**Goal.** A `0.x` early preview that a new team or a simple Salesforce org can run for real sales work, through its own UI and through unmodified standard clients. It tells anyone migrating exactly what will not carry over before they commit.

**Audience.**

| Fit | Who | First release behavior |
| --- | --- | --- |
| Good | New teams; small orgs using standard objects and custom fields with little automation | Works |
| Partial | Orgs with formulas, validation rules or Flows | Data and records move; automation is stored inactive and listed as a blocker |
| Not yet | Orgs relying on Apex, packages or custom screens | The dry-run report says so before any import |

**Non-goals for the first release:** certification, a 1:1 claim, hosted or multi-user preview operations, other clouds.

**Anti-goals, which make the release a failure even if it technically works:**

- Imported automation or security configuration silently dropped, or reported as working when it is not.
- Any wording that suggests universal Salesforce compatibility.
- A dry-run report that passes an org that then behaves differently because of a feature the report knew about.
- Salesforce kept as a hidden dependency.
- Paid tiers or billing, which the project's no-fee policy already rules out.

### Rules that change

| Today | From Plan 25 |
| --- | --- |
| Live evidence must be accepted before behavior is implemented | **Follow the documentation and log the gap.** Observe on the trial org when a session is available. Otherwise the contract stays at `documented`, the implementation proceeds, and the gap is listed on the compatibility page. |
| Complete M0 inventory before estimating and building | **Order by what a typical Sales Cloud org uses.** A full inventory waits until there is a real target org. |
| M1R archive review before the M3 contract freeze | **Review only relevant changelogs in each plan's first task.** The full archive review moves to certification. |
| Plans often answer one compatibility question | **One plan ships one feature**, including its storage, API, runtime, UI and tests. |
| Unsupported configuration has no defined state | **Stored, not enforced**, as defined below. |
| Nothing is explicitly out of scope | **§5 lists what comes later and why.** Anything can move by maintainer decision. |

**Stored, not enforced.** Metadata the candidate cannot yet run is accepted, retained and round-tripped so tools and later releases can use it. Every such item is marked in the API documentation and UI, and named in the dry-run report.

Limits on this state:

- It is never used for a plan's own feature at that plan's end.
- Security settings that are not enforced fail closed. A permission the candidate cannot evaluate denies access rather than granting it.
- Imported active automation becomes inactive, and that is reported as a blocker.
- A formula field's definition is retained, but copied values are not served as if they were live results.

**Parity rule.** Endpoints alone do not count. A permission that never affects a query, or a field that never reaches the UI, is not done.

### Every plan keeps the same shape

1. Review relevant Salesforce changelogs since the last plan.
2. **Task 1: observation.** Use the trial org where available, under `CLEAN_ROOM.md`. Where it is not available, follow the documentation and log the gap. This task never blocks the plan.
3. Storage changes through a forward-only migration, with an upgrade test.
4. Endpoints added to `api/candidate-openapi.yaml` with `x-source` provenance and traffic validation.
5. Runtime behavior, with tenant isolation and permissions applied.
6. UI where the feature is user-facing, localized through the catalogs.
7. Black-box tests with unmodified clients added to the acceptance script, so the script grows with the roadmap.
8. Documentation, compatibility page, decisions and follow-ups.

**Design depth.** **Short** plans can be planned directly from their section here after Task 1. **Full** plans need their own design first because they carry product decisions.

## 2. Order

Order follows dependencies first, then how much a simple org relies on the feature. The maintainer may reorder anything that does not break the "Needs" column.

Who is working on what, and what is free to claim: [docs/paths](../../paths/README.md).

| Plan | Stage | Feature | Depth | Needs |
| --- | --- | --- | --- | --- |
| 25 | A | Foundation decisions: settle open REST and external-ID behavior | Short | — |
| 26 | A | OAuth login and identity | Full | 25 |
| 27 | B | Forward migrations, row-level security, dynamic objects and fields | Full | 25 |
| 28 | B | Field types I | Short | 27 |
| 29 | A | SOQL engine | Full | 27, 28 |
| 30 | A | Record lifecycle: recycle bin, audit fields, limits and headers | Short | 27, 29 |
| 31 | A | Composite II and sObject Collections | Short | 29 |
| 32 | A | Bulk API 2.0 | Full | 29, 30 |
| 33 | B | Users, profiles and permission sets | Full | 26, 27, 29 |
| 34 | B | Sharing: org-wide defaults, role hierarchy, manual shares | Full | 33 |
| 35 | B | Metadata deploy and retrieve subset | Full | 28, 33 |
| 36 | C | Live application shell | Full | 26, 28, 33 |
| 37 | C | Leads and conversion | Short | 34, 36 |
| 38 | C | Opportunities and stages | Short | 34, 36 |
| 39 | C | Products and price books | Short | 38 |
| 40 | C | Activities and notes | Short | 36 |
| 41 | C | Campaigns | Short | 37, 38 |
| 42 | C | List views and search | Full | 29, 36 |
| 43 | C | Basic reports and dashboards | Full | 29, 34, 42 |
| 44 | D | Bundle validation and dry-run report | Full | 35 |
| 45 | D | Data load: IDs, owners, relationships, audit values, files | Full | 32, 44 |
| 46 | D | Reconciliation and export | Short | 45 |
| 47 | D | Connected extraction | Short | 44 |
| 48 | E | Security review and hardening | Short | All above |
| 49 | E | Release pipeline | Short | 48 |
| 50 | E | First-run docs, compatibility page, stability promise | Short | 49 |

**Budget.** These are bottom-up judgments, not measurements. They count feature-sized plans, so they are not directly comparable with the 185–350 plan budget, which assumed many narrower plans and full M0–M9 scope.

| Stage | Plans | Budget |
| --- | --- | --- |
| A. Client-ready core | 25, 26, 29–32 | 5–7 |
| B. Customizable data | 27, 28, 33–35 | 5–8 |
| C. Sales CRM | 36–43 | 6–8 |
| D. Migration | 44–47 | 3–5 |
| E. Release | 48–50 | 2–3 |
| **Total** | **26 listed** | **21–31**, or about 26–42 with the existing 25–35% reserve |

Re-estimate after Plans 29 and 36, which will show how large a feature-sized plan really is here.

## 3. Plans

### Stage A and B: a platform clients can use

**Plan 25 — Foundation decisions.** Close Plans 5, 10, 12 and 14 by choosing documented defaults. Complete the pending Plan 5 semantics. Choose external-ID lookup, stored spelling, uniqueness and collision handling, and resolve the missing-key race. Plan 12's two whitespace disagreements stay listed as gaps rather than blocking. The maintainer's waiver for long expiry windows stands. *E2E:* existing acceptance clients.

Implementation record, 2026-11-04: Plan 25 implemented and independently reviewed. Catalog v3, ID/name normalization, bounded query semantics and a required real-client foundation gate pass full candidate acceptance. [Decisions, gaps and verification](../../compat/plan-25-foundation-decisions.md). The whitespace lookup choice follows observed behavior; creation and uniqueness gaps remain recorded. Plan 29 owns pagination.

**Plan 26 — OAuth login and identity.** Web-server flow with PKCE, refresh, JWT bearer, client credentials, revoke, introspect, discovery, a minimal Connected App record, and correct `instance_url`. Provisioned tokens remain for tests. *E2E:* unmodified `sf org login` (web and JWT) using `--instance-url`, JSforce, and simple-salesforce CRUD using an OAuth token via `instance_url`/`session_id`. simple-salesforce's own login remains deferred with the routing proxy (§5 item 12). *Full design decides:* the login UI, how secrets are stored, and which flows the first release needs. SAML, device flow and My Domain hosts are later.

Implementation record, 2026-11-04: Plan 26 provides OAuth login, scoped expiring/revocable access, server-rendered localized consent, identity and CLI administration. Full candidate acceptance passes CLI web/JWT/refresh, JSforce, Python token-session CRUD, policy/isolation and refresh after restart. [Decisions, operator guide, gaps and verification](../../compat/plan-26-oauth-login.md). simple-salesforce's own login remains outside this delivery; no live reference parity is claimed.

**Plan 27 — Migrations, row-level security, dynamic schema.** Forward-only versioned migrations replace the startup catalog check. PostgreSQL row-level security for tenants. Tenant-scoped object and field definitions replace the fixed catalog, with Account and Contact becoming seeded standard objects. Split `internal/platform` along the planned boundaries here. *Full design decides:* physical storage, benchmarked as the compatibility roadmap requires. It must keep the seams automation will need later (§6). *E2E:* create a custom object and field, then use them through JSforce, across a restart.

Implementation record, 2026-11-05: Plan 27 implements explicit forward migrations and legacy adoption, forced tenant RLS, separate record/identity credentials, persistent tenant metadata, additive Text schema commands and a metadata-driven connected editor. Full acceptance passes unmodified client CRUD/query/Composite, schema persistence across restart, isolation and browser gates. [Operator guide, decisions and evidence](../../compat/plan-27-dynamic-schema.md).

**Plan 28 — Field types I.** Text, numeric, currency (single currency), percent, date and datetime, checkbox, picklist and multi-select, email, phone and URL, lookup and master-detail, auto-number, and compound Name and Address. Decimal arithmetic throughout. Formula, rollup, encrypted and geolocation fields are stored, not enforced. *E2E:* describe and CRUD for each type through two clients.

Implementation record, 2026-11-11: Plan 28 implements typed tenant fields with exact decimals, compound Name/Address, standard Account/Contact fields, auto-numbers, lookup and master-detail delete behavior, and stored-not-enforced formula/roll-up/encrypted/geolocation/rich text definitions that are never described. Full acceptance passes JSforce, simple-salesforce, restart and browser coverage for every active type. [Guide, decisions, gaps and evidence](../../compat/plan-28-field-types.md). Typed SOQL literals remain a gap for Plan 29, which is next.

**Plan 29 — SOQL engine.** Parser and AST validated against the catalog. Field and object security applied. Relationship traversal, polymorphic fields where seeded, filters, ordering with Salesforce null behavior, date literals, aggregates and grouping, pagination. Replaces the fixed `ParseQuery`. SOSL is in Plan 42. *E2E:* `sf data query`, JSforce and simple-salesforce with relationship queries and paging.

Implementation record, 2026-11-13: Plan 29 ships one SOQL engine for REST, the connected editor and internal record reads. The engine adds typed string, number, date and boolean filters; parent paths up to five levels; one-level child subqueries; `COUNT()`, `COUNT(field)`, `SUM`, `AVG`, `MIN`, `MAX`, `GROUP BY` and `HAVING`; date literals and date functions; multi-key `ORDER BY` with null placement; `LIMIT`/`OFFSET`; `WITH SECURITY_ENFORCED` and `WITH USER_MODE`; column metadata for plain, parent, child and aggregate columns; and server-side paging with `nextRecordsUrl` and query locators. Unmodified `sf data query`, JSforce `autoFetch` over 4,500 rows and simple-salesforce `query_all` pass full candidate acceptance with no required skips. Still unsupported and recorded: `TYPEOF`, `USING SCOPE`, `FOR VIEW`/`FOR REFERENCE`/`FOR UPDATE`, `GROUP BY ROLLUP`/`CUBE`/`GROUPING()`, `FORMAT()`/`convertCurrency()`, configured fiscal periods, user time zones and locales, independent paging of child subquery results (a parent with more than 2,000 matching child rows fails closed with `QUERY_TOO_COMPLICATED` unless the subquery carries a `LIMIT` of 2,000 or less; child results never carry their own `nextRecordsUrl`) and results above 50,000 IDs in one locator. SOSL is Plan 42; Bulk query is Plan 32; Composite query subrequests are Plan 31. [Guide, decisions, gaps and evidence](../../compat/plan-29-soql-engine.md). Plan 30 is next.

**Plan 30 — Record lifecycle.** System and audit fields, `OwnerId`, recycle bin, undelete, `queryAll`, `getUpdated`/`getDeleted`, 15/18-character IDs, `/limits`, `Sforce-Limit-Info`, conditional headers. *E2E:* delete, restore and query-all flows through clients.

Implementation record, 2026-12-08: Plan 30 adds `IsDeleted`, `CreatedDate`, `CreatedById`, `LastModifiedDate`, `LastModifiedById` and `SystemModstamp` to every record object (set by the server, refused when a client sends them), a twin table per record table in `sc_bin` kept in step with the live table by one schema helper, and a 15-day Recycle Bin. Deleting an Account cascades its Contacts, Opportunities and activities into the bin, with the observed `DELETE_FAILED` refusals for closed-won Opportunities and Cases. Restore and purge ship as SOAP `undelete` and `emptyRecycleBin` on a new partner endpoint (`/services/Soap/u/65.0`, with `getDeleted` and `getUpdated`), a Recycle Bin page, and `salescompel recyclebin purge`. `queryAll`, `updated` and `deleted`, 15- and 18-character IDs, `/limits` with `SALESCOMPEL_DAILY_API_REQUESTS` through `salescompel org set`, `Sforce-Limit-Info` and conditional headers with `ETag` are served. Migration 0020 carries the schema. The observation of the trial org could not capture SOAP (the CLI masks the session id), so undelete behaviour is assumed. Known gaps: `queryAll` reads live rows through parent paths, limits are counted and never enforced, the bin has no storage-based capacity, audit fields cannot be set on create, `If-Modified-Since` on describe is ignored, Composite PATCH ignores conditional headers, and `hardDelete` is not reproduced (G30-01 to G30-43). Acceptance steps `records/lifecycle-jsforce`, `records/lifecycle-simple-salesforce`, `records/lifecycle-sf-cli`, `records/limits-and-conditional` and the browser `recycle-bin journey <locale>` run in CI. CI run: https://github.com/occupysaas/salescompel/actions/runs/48238801341 (all acceptance groups passed); merged in #67 on 2026-12-09. [Decisions, gaps and evidence](../../compat/plan-30-record-lifecycle.md).

**Plan 31 — Composite II and Collections.** Extends Plan 24 with `allOrNone: false`, reads and query subrequests, upsert, and sObject Collections. Composite Graph and Batch are if ready. *E2E:* JSforce collection calls and raw HTTP.

Implementation record, 2026-11-15: Plan 31 adds Composite partial success (optional `allOrNone`, default false, with a savepoint per subrequest), record reads with `fields`, query and query-more, Account `Compat_Key__c` upsert and nested sObject Collections subrequests, and `@{ref.path}` references with field and index steps. The sObject Collections resource serves create, update, upsert, delete and GET/POST retrieve. Unmodified JSforce collection calls and raw HTTP Composite pass candidate acceptance. Composite Graph and Batch, QueryAll subrequests, subrequest headers, general external-ID upsert and the `Location` result header are recorded gaps. [Guide, decisions, gaps and evidence](../../compat/plan-31-composite-collections.md).

**Plan 32 — Bulk API 2.0.** Durable job table, worker process, ingest and query job lifecycles, abort, retries, result downloads, malformed CSV handling. *E2E:* `sf data import bulk`, `sf data export bulk`, JSforce and simple-salesforce bulk. *Full design decides:* where files live, since this is the first use of S3-compatible storage, and how the worker runs.

Implementation record, 2026-12-09: Plan 32 adds Bulk API 2.0 ingest jobs (insert, update, upsert, delete, hardDelete) and query jobs (query, queryAll) with the observed job states, info shapes, job lists, CSV dialects, result files, abort and delete, plus multipart job creation and chunked uploads. Jobs are rows in a new `sc_bulk` schema (migration 0021) with files in Postgres (chunked) behind `bulkstore.Files`, a transactional event outbox in `sc_bulk.job_events`, and workers that claim jobs with a 2-minute lease and a per-claim token. Workers run in `serve --bulk-workers=N` (default 2, `0` off, own pool of 2N+2 connections) or `salescompel bulk worker [--workers N]`. Housekeeping aborts `Open` jobs after 24 hours and deletes finished jobs after 7 days. Generic upsert by `Id`, External ID or Unique fields now works on every record object through REST, Composite, Collections and Bulk; custom fields can be marked External ID or Unique by deploy or `salescompel schema field --external-id/--unique`. `DailyBulkApiBatches` is counted in `/limits`. Known gaps: indexed standard fields such as `Contact.Email` are not upsert keys, relationship columns by external ID, `resultPages`, S3 storage, the setup page, assignment rules, limit enforcement (Plan 48) and the events publisher (G32-01 to G32-30). Acceptance steps `bulk/ingest-sf-cli`, `bulk/export-sf-cli`, `bulk/jsforce`, `bulk/simple-salesforce`, `bulk/failures-and-abort` and `bulk/standalone-worker` passed in CI ([run](https://github.com/occupysaas/salescompel/actions/runs/48377639148)). Merged in [#68](https://github.com/occupysaas/salescompel/pull/68). [Decisions, gaps and evidence](../../compat/plan-32-bulk-api.md).

**Plan 33 — Users, profiles, permission sets.** User records, object and field permissions enforced in REST, Composite, Bulk and SOQL, and user language, locale and timezone settings. *E2E:* the access matrix, with a restricted user denied through real clients and no unexpected grants.

Implementation record, 2026-11-15: Plan 33 replaces the two hard-coded roles with Salesforce's user, profile and permission-set model. Seven setup objects (Organization, User, Profile, PermissionSet, ObjectPermissions, FieldPermissions, PermissionSetAssignment) live in `sc_setup` and are reached through SOQL, describe, REST and Composite. Effective permissions are the union of the profile-owned set and assigned sets, cached by a tenant revision that every setup write bumps, and enforced on every read and write path. Four profiles are seeded; existing `admin` and `restricted` users become System Administrator and Standard User. Date literals follow the user's time zone, and `salescompel org set` changes the org defaults. The access matrix test finds no unexpected grants, and full candidate acceptance passes `sf org assign permset`, JSforce permission sets, a simple-salesforce Read Only refusal and a time-zone `TODAY` check. [Decisions, gaps and evidence](../../compat/plan-33-users-profiles-permissions.md). Plan 34 and Plan 35 are now unblocked; Plan 36 is next for the maintainer.

**Plan 34 — Sharing.** Org-wide defaults, ownership, role hierarchy, manual shares, and recalculation. Teams, territories, restriction rules and sharing rules beyond owner-based ones come later and fail closed. *E2E:* multi-role access matrix through clients and browser.

Implementation record, 2026-11-17: Plan 34 adds record ownership (`OwnerId`, taken from Plan 30 because it hadn't started) and enforces record-level sharing on every read and write path. Access is evaluated at query time against a per-user principal closure (the user, their groups, users in roles below theirs and those users' groups) that is rebuilt in the same transaction as any role, group or user change, so nothing is recalculated later. Org-wide defaults (Private, Public Read Only, Public Read/Write, Controlled by Parent) are set with `salescompel sharing set-default`; owner-based sharing rules with `salescompel sharing rule`. UserRole, Group, GroupMember, AccountShare and ContactShare are reached through SOQL, describe, REST and Composite. Hidden records behave as missing (404 `NOT_FOUND`); readable records without access give 403 `INSUFFICIENT_ACCESS_OR_READONLY`. Delete now needs owner-level access, and Contacts with no Account become private to their owner. The sharing matrix finds no unexpected grant or denial, a 1,000-user, 100,000-Account tenant answers within budget, and full candidate acceptance passes JSforce manual-share and transfer steps and a simple-salesforce role-hierarchy step. Custom `__Share` objects, Rule rows in share queries and the browser leg are deferred. [Decisions, gaps and evidence](../../compat/plan-34-sharing.md).

**Plan 35 — Metadata subset.** Deploy, retrieve, validate and status for CustomObject, CustomField, Profile, PermissionSet, Layout, RecordType and Translations, plus the minimum Tooling calls the CLI needs. Everything else in a package is stored, not enforced and reported in the deploy result. *E2E:* `sf project deploy start`, `retrieve start` and a failed deployment leaving correct state. *Full design decides:* the type list, how unknown types are retained, and the deploy result wording for stored types. Source tracking, scratch orgs, sandboxes and packages are later.

Implementation record, 2026-12-07: Plan 35 adds the Metadata API subset. Deploy, dry-run, retrieve, describeMetadata and listMetadata work over SOAP at `/services/Soap/m/65.0`, and deploy also works over `POST /metadata/deployRequest`. They apply CustomObject, CustomField, RecordType, Layout, Profile and PermissionSet, store everything else and report stored items as `Info`. Destructive changes, one job per package processed by `salescompel metadata worker`, and all-or-nothing failures are included. Record types appear in SOQL, describe `recordTypeInfos` and `RecordTypeId`, and the app asks which record type to use in a modal. Full acceptance passed in CI ([run 47838795308](https://github.com/occupysaas/salescompel/actions/runs/47838795308)): unmodified `sf` deploy, retrieve, failed deploy, dry run and REST deploy, JSforce, simple-salesforce and the record type journeys. [Observation, decisions, gaps and evidence](../../compat/plan-35-metadata-subset.md).

### Stage C: a CRM people can use

**Plan 36 — Live application shell.** Turns the exploratory preview's navigation and visual direction into a connected, metadata-driven app: sign-in, lists, record detail and edit, related lists, layouts, RTL, keyboard access, and the Plan 13 visual acceptance left open. The preview's "Planned" destinations remain disabled until their plan ships. *E2E:* Playwright, with each language in the catalog.

Implementation record, 2026-12-01: Plan 36's live application shell has landed: OAuth/PKCE browser sessions, metadata-driven navigation, paged lists, record pages, related lists and create/edit forms use public REST/SOQL under the user's token. Version-1 layouts live in shared setup storage, resolve by profile/default/generated fallback, and are managed by CLI and served through caller-filtered `describe/layouts`. Plan 35 will reuse this storage for Layout metadata. Task 12a adds JSforce `conn.request()` acceptance for seeded and profile-assigned layouts; Task 12b adds five-language Playwright journeys and browser sharing/FLS checks, closing G34-17. Both test tasks land in parallel; their integrated results are not asserted here. Interactive visual acceptance is pending maintainer review, so Plan 13's open item stays open. External OpenID Connect SSO is a separate follow-up plan. The paths table confirms Plans 37, 38, 40 and 42 become unblocked by Plan 36 once [#26](https://github.com/occupysaas/salescompel/issues/26) closes, subject to claims and track rules. [Decisions, layout/session contracts, gaps and acceptance status](../../compat/plan-36-application-shell.md).

**Plan 37 — Leads and conversion.** Lead object, statuses, and conversion into Account, Contact and Opportunity. *E2E:* browser and API by role.

**Plan 38 — Opportunities.** Opportunity, stages, sales path, contact roles and stage history. *E2E:* browser journey, and report totals once Plan 43 lands.

**Plan 39 — Products and price books.** Products, price books, entries and opportunity line items, in a single currency. *E2E:* browser and API.

**Plan 40 — Activities and notes.** Tasks, events, notes and polymorphic `WhoId`/`WhatId`. Email sending is if ready. *E2E:* browser and API.

**Plan 41 — Campaigns.** Campaigns, members and attribution to opportunities. *E2E:* browser and API.

Implementation record, 2026-12-06: Plan 41 adds Campaign, CampaignMember and CampaignMemberStatus, campaign sharing and layouts, and Primary Campaign Source on Opportunity. The web app opens campaigns from Sales and Marketing and adds members from lead and contact pages. The acceptance journeys cover member status, eight campaign totals and attribution to the most recently added readable member campaign on conversion. Full CI acceptance passed on 2026-12-06 (run 47645515955). [Guide, decisions, gaps and evidence](../../compat/plan-41-campaigns.md).

**Plan 42 — List views and search.** Saved list views with filters and sorting, global search, and a SOSL subset. PostgreSQL full-text search first; a dedicated search backend only if tests show the need. *Full design decides:* how closely relevance follows Salesforce.

Implementation record, 2026-12-03: Plan 42 adds a transactionally maintained, tenant-scoped PostgreSQL full-text index, a SOSL subset and GET parameterizedSearch, saved list views with typed filters, columns and sorting, Salesforce-shaped list-view reads and candidate definition APIs, FOR VIEW and recent records, and the web view picker/editor and global search/results. Object, field and sharing checks apply before visible result limits. Ranking is SalesCompel's own order, not Salesforce parity. Local 50,000-record search p95 measured 257 ms unordered and 209 ms ordered with LIMIT 25 per object; full candidate acceptance, browser journeys and CI performance verification remain pending. Parent lookup-name indexing, accent folding, single-character wildcards, create-time recents and additional list-view features remain recorded gaps. Plan 30 must retain search maintenance on delete and reindex restored records and descendants on undelete. Plan 43 becomes unblocked once Plan 42 merges and #32 closes, subject to claims and track rules. [Guide, decisions, gaps and evidence](../../compat/plan-42-list-views-search.md).

**Plan 43 — Basic reports and dashboards.** Tabular and summary reports, simple dashboards, and running-user security. The Reports API is later. *E2E:* report totals under each role match the records that role can see. *Full design decides:* the report builder scope, which is the main size risk in this stage.

### Stage D: a way in and a way out

**Plan 44 — Dry-run report.** The product's most important honesty feature, and the source of demand data for §5. Accepts a backup ZIP or CSV set plus optional metadata. Validates hashes, paths, encodings and schemas, and classifies each item as supported, stored not enforced, absent, inaccessible or unsupported. Produces a human-readable and machine-readable report with no changes to target data. *E2E:* fixtures with Apex, Flow, formulas and malformed files each produce the correct blocker, never false success.

Implementation record, 2026-12-07: Plan 44 adds `salescompel import dry-run`. It reads a Data Export ZIP, a CSV folder or a SalesCompel bundle, plus optional metadata, and writes `report.json` and `report.md` with a verdict, a classification and reason code for every item, and a counts-only block to share. The whole run is one read-only transaction, and a checksum test shows the tenant unchanged. Exit codes are 0 ready, 2 blocked, 3 invalid and 1 could not run. Fixtures cover Apex, flows, formulas, validation rules, packages, sign-in limits, bad values and damaged files. Known gaps: SalesCompel has no Attachment or ContentVersion object until Plan 45, Plan 35's deploy parser rejects Apex, LWC and static resources (the dry run works around it), orphan references are left to Plan 45, and the report is English only. Full acceptance passed in CI ([run 48519533729](https://github.com/occupysaas/salescompel/actions/runs/48519533729)). [Guide, decisions, gaps and evidence](../../compat/plan-44-dry-run-report.md).

**Plan 45 — Data load.** Loads in dependency order, resolves cycles and polymorphic references, preserves source IDs at the boundary, maps owners and inactive users, loads files and notes, and keeps source audit values as provenance. Resumable and idempotent. The load path suppresses side effects. *E2E:* crash, restart and reimport produce no duplicates.

Implementation record, 2026-12-10: Plan 45 adds `salescompel import load`, which takes the dry run's inputs and loads them in dependency order inside a load mode that only `internal/load` can reach. Source IDs, owners and audit fields are kept where the prefix and ID allow it; otherwise rows are remapped and reported. Users are matched, created inactive or mapped by a file. Pass 2 sets deferred lookups, a files phase loads Attachment, ContentDocument, ContentVersion and ContentDocumentLink (new objects with blob storage, base64 REST create, blob download and a read-only Notes & Attachments list), and a derived phase recomputes totals once per parent. Runs resume after a crash with no duplicates; `--status` and `--abandon` manage them; exit codes are 0, 4, 2, 3, 5 and 1. The report holds no record values. Known gaps: no Account hierarchy (Account has no `ParentId`), LeadStatus prefix `01g`, no old-ID lookup for remapped rows, no polymorphic SOQL paths, `Attachment.IsPrivate` stored not enforced, a user-supplied ContentType served same-origin (G45-01 to G45-27). Full acceptance passed in CI ([run 48519533729](https://github.com/occupysaas/salescompel/actions/runs/48519533729)). [Guide](../../migration/load.md); [observation, decisions, gaps and evidence](../../compat/plan-45-data-load.md).

**Plan 46 — Reconciliation and export.** Counts, field hashes, relationships, ownership and file hashes, plus a portable SalesCompel export so the project creates no new lock-in. *E2E:* zero unexplained differences on the fixture org; export then reimport to a clean tenant.

**Implementation record.** The operator can reconcile a completed load or check a bundle against its source tenant, export a version 1 bundle, and reload it into a fresh tenant. The [Plan 46 compatibility record](../../compat/plan-46-reconciliation-export.md) lists fixture counts, omissions and acceptance coverage. Full acceptance passed in CI ([run 48691946764](https://github.com/occupysaas/salescompel/actions/runs/48691946764)).

**Plan 47 — Connected extraction.** The third entry path: extract data, metadata and files from an org the user authorizes, into the same bundle. Deltas and final-window cutover remain later. *E2E:* against the trial org where available, otherwise against SalesCompel itself as the source, with the limit logged.

Implementation record, 2026-12-08: Plan 47 adds `salescompel extract`. It signs in with an access token from `SALESCOMPEL_SOURCE_TOKEN` and `--instance-url`, or reuses a Salesforce CLI login with `--sf-org`, and writes a bundle v1 folder: every queryable object the user can see as CSV through paged REST queries, every metadata type `describeMetadata` lists through a SOAP retrieve (split per type when over the limit), Attachment and latest ContentVersion bodies by content hash, and ContentDocumentLink queried by document id. Everything it can't read is listed in the manifest's `inaccessible` entries, which now carry an area, a type, a name and a count. The command only reads, needs no database, and keeps the token off disk and out of output. CI tests it with SalesCompel as the source (`import/extract-salescompel`, `import/extract-read-only`); the files path waits for Plan 45. The hand run against the trial org stopped at sign-in because the CLI masks the token, so no real-org counts are recorded yet. Known gaps: REST only (Bulk after Plan 32), no resume (added by Plan 83, with deltas), hidden fields and rows can't be listed, and a split retrieve gives thinner profiles. Merged 2026-12-08 after green CI (https://github.com/occupysaas/salescompel/actions/runs/48046943038). [Guide](../../migration/extract.md); [observation, decisions, gaps and evidence](../../compat/plan-47-connected-extraction.md).

### Stage E: release

**Plan 48 — Security review and hardening.** Whole-repository review with findings fixed, general rate limiting, `SECURITY.md`, and an oldest-schema upgrade test.

Implementation record, 2026-12-13: Plan 48 reviews the whole repository against a written threat model and keeps a findings register: the high and medium findings are fixed (among them a SOQL parser stack exhaustion, Bulk CSV limits, multipart job creation and the access and locks of activities, notes and attachments), or left to the maintainer as gaps (G48-07, G48-16); the low ones are listed. `serve` throttles sign-in and token requests per client address and API requests per user (429 with `Retry-After`; five flags, `--trusted-proxy` for a reverse proxy), and enforces the tenant's daily API allowance and the Bulk batch and query job allowances (`403 REQUEST_LIMIT_EXCEEDED`, changeable with `salescompel org set`). The server is built with Go 1.26.12. Two oldest-schema tests show that an upgraded database and tenant equal fresh ones. `SECURITY.md` names what stays out of scope. Implemented on branch `plan-48-security-review`, pending CI and maintainer merge. [Findings, decisions, gaps and operator guide](../../compat/plan-48-security-review.md).

**Plan 49 — Release pipeline.** Semantic versioning starting at `0.1.0`, reproducible builds with checksums, a container image, upgrade and rollback notes, a changelog, and a `RELEASING.md`. Builds publish only from a release branch, never from `main`, with maintainer approval. Direct work on `main` continues until this plan adds the release branch; §10 records the replacement rule.

**Plan 50 — First-run documentation.** A quickstart, a deployment guide, a compatibility page that lists gaps first, "migrating from Salesforce", and a stability promise. Under `0.x`, the API, configuration and upgrade path change only in a new minor version, with a changelog entry and an upgrade path. The UI and internal packages are not covered.

Implementation record, 2026-12-15: Plan 50 adds a Compose quickstart (`compose.yaml`, with `compose.build.yaml` to build from source) checked in CI, and the [quickstart](../../quickstart.md), [deployment](../../deployment.md), [compatibility](../../compatibility.md), [migrating](../../migrating-from-salesforce.md) and [stability](../../stability.md) pages. `salescompel user create` takes `SALESCOMPEL_IF_EXISTS=keep`. The clean-machine test by a second person is still open (G50-01). Awaiting review; decisions and gaps are in the [record](../../compat/plan-50-first-run-docs.md).

## 4. Release tiers and exit criteria

**Must ship:** Plans 25–50.

Implementation record, 2026-12-12: Plan 40 adds Tasks, Events and classic Notes, parent-based sharing, one-hop polymorphic SOQL, activity cascades and lead conversion. Record pages support logging calls, scheduling events and viewing activity history. Implemented on `plan-40-activities-notes`, pending CI. [Decisions, gaps and evidence](../../compat/plan-40-activities-notes.md).

**If ready, never waited for:** Composite Graph and Batch; outbound email from activities; quotes; multi-currency; more complete translations in existing catalogs.

Implementation record, 2026-12-11: Plan 51 adds Composite Graph (`composite/graph`: up to 75 graphs and 500 nodes, each graph all or nothing in its own savepoint, later graphs halted after the 15th failure) and Composite Batch (`composite/batch`: up to 25 independent subrequests with `haltOnError`, one savepoint each), on Plan 31's planner and executor. Every node and subrequest takes the single-call record path, permissions and sharing; a Graph counts as one API request and a Batch as one per subrequest. Contributed by @dneidig (#72). Full acceptance passed in CI ([run 48708411401](https://github.com/occupysaas/salescompel/actions/runs/48708411401)). [Decisions, gaps and sources](../../compat/plan-51-composite-graph-batch.md).

Implementation record, 2026-12-06: Plan 53 adds quotes, discounted quote lines, totals and bidirectional opportunity product sync. The app’s New Quote action copies opportunity products. API quote creation starts with an empty line list. Full acceptance passed in CI ([run 47746471668](https://github.com/occupysaas/salescompel/actions/runs/47746471668)). [Guide, decisions, gaps and evidence](../../compat/plan-53-quotes.md).

Implementation record, 2026-12-11: Plan 54 adds multi-currency, enabled per tenant with `salescompel currency enable` (irreversible). It adds CurrencyType, record and user currencies, parent-currency rules for products and quotes, conversion on currency change, `convertCurrency()` in SOQL and SOSL, ISO-prefixed literals, corporate-currency aggregates, and report totals in the viewer's currency. The setup page, a layout currency picker and client acceptance steps are open gaps. Contributed by @product-manager2 (#70); merged before its last database CI run finished, and the next CI run on main confirms it. [Guide, decisions, gaps and evidence](../../compat/plan-54-multi-currency.md).

Implementation record, 2026-12-10: Plan 55 fills the German, French, Brazilian Portuguese and Hebrew catalogs so each has every en_US key, makes object terms consistent within each language, and marks the four languages complete so the existing validator and a new web test fail on a missing key. No fluent speaker has reviewed the strings yet. [Observation, decisions and gaps](../../compat/plan-55-translations.md).

Implementation record, 2026-12-11: Plan 56 adds Composite Tree (`POST /composite/tree/{sObject}`). One API call creates up to 200 records across five object types and five levels using ordinary create permissions. Results list parents before children in breadth-first order, and a failed create rolls back every root and child. Acceptance covers nested writes, rollback and both file and plan imports with `sf data import tree`. Merged in #77; [CI run](https://github.com/occupysaas/salescompel/actions/runs/48730053843). [Decisions, gaps and evidence](../../compat/plan-56-composite-tree.md).

Implementation record, 2026-12-11: Plan 58 completes recently viewed. Creating or updating a record now counts as viewing it. Searchable objects have per-user `LastViewedDate` and `LastReferencedDate`, the `RecentlyViewed` object lists a user's recent records through SOQL, and `GET listviews/recent` lists the list views they opened. This closes G42-24 to G42-27. Awaiting review; decisions and gaps are in the [compatibility record](../../compat/plan-58-recently-viewed.md).

Implementation record, 2026-12-11: Plan 57 adds the account hierarchy. `Account.ParentId` is a lookup to Account in every tenant, with `Parent` paths and the `ChildAccounts` subquery in SOQL. A write that would make an account its own ancestor is refused, at any depth. The data load sets the field after all accounts are in, which closes G45-18. Awaiting review; decisions and gaps are in the [compatibility record](../../compat/plan-57-account-hierarchy.md).

Implementation record, 2026-12-11: Plan 59 localizes the app's error messages. A failed request now shows a sentence in the user's language for each of 52 error codes, in all five catalogs, in every form banner and inline field error. An unknown code shows one generic sentence with the code. This closes G36-05. Awaiting review; the codes, places and gaps are in the [record](../../compat/plan-59-localized-errors.md).

**Exit criteria:**

- All must-ship plans are merged.
- The full Go race suite, the web tests, the offline lab check and the whole acceptance script pass on the release commit, with actual results, skips and gaps recorded.
- The security review has no open critical or high findings.
- A clean-machine quickstart passes, run by someone other than the docs' author.
- The fixture migration reconciles with zero unexplained differences, and every blocker fixture is reported correctly.
- The compatibility page and every stored-not-enforced item are accurate on the release commit.

**Languages.** The first release advertises only languages that have catalogs, currently English, French, German, Brazilian Portuguese and Hebrew. Partial catalogs stay visibly partial.

## 5. After the first release

This is the starting order, adjusted using blocker counts that people share from their dry-run reports and votes on each item's `roadmap-vote` issue ([how demand sets the order](../../plans/2026-12-12-parity-roadmap-and-estimates.md#how-demand-sets-the-order)). The first release adds no telemetry. Numbers are assigned when each is scheduled. Budgets and calendar estimates for these items are in the [parity roadmap and estimates](../../plans/2026-12-12-parity-roadmap-and-estimates.md).

| Order | Work | Why here |
| --- | --- | --- |
| 1 | Formulas, validation rules, rollups | Likely to unlock the most existing orgs for the least work. Also a dependency for Flow and Apex. |
| 2 | Common Flow: order of execution, record-triggered automation | Flow is available below Enterprise, so it affects small orgs. Resume Plan 20 first. |
| 3 | Remaining Flow, approvals, legacy Workflow Rules and Process Builder, assignment rules | The rest of declarative automation. Escalation rules moved to item 14 on 2026-12-12, because they need Case. |
| 4 | Multi-currency, Person Accounts, email sending and deliverability, forecasting, territories | Sales features that some orgs need, if not already shipped |
| 5 | Deltas and cutover rehearsal | Needed for live migrations of busy orgs |
| 6 | Apex | Largest technical uncertainty. Plan 19 is the starting point. |
| 7 | SOAP and the Data Loader tool | Remaining legacy clients |
| 8 | Jobs, Pub/Sub, CDC, Streaming, outbound messages | Integration events |
| 9 | UI API, GraphQL, Reports API, Connect, External Services | Remaining integration surfaces |
| 10 | Development lifecycle: source tracking, scratch orgs, sandboxes, packages | CLI and team workflows |
| 11 | LWC, Aura, Visualforce, managed packages | Plans 21–22 are the starting point. Real-package execution remains unproven. |
| 12 | CLI matrix: installer and Docker channels, plugin runner, routing proxy | Build the proxy sooner if a pinned client hardcodes a host |
| 12a | Third-party clients as black-box acceptance clients, starting with Jetstream | Real admin tools exercise describe, queries, loads and metadata the way people do. Its OAuth and Metadata API prerequisites (Plans 26, 35) have merged, so it can start right after the first release. [Details](../../plans/2026-12-12-parity-roadmap-and-estimates.md#third-party-clients-new-roadmap-item) |
| 13 | Full M1R archive, full M0 profile, M9 certification | Certification against a named profile, with all original gates |
| 14 | M10 tracks: Service Cloud and others | Each with its own inventory. Includes Case escalation and assignment rules (moved from item 3), and the Cases, Quick Text, Messaging Sessions and Knowledge pages. |
| 15 | Calendar page | Events already work on records. A page by day, week and month is missing. |
| 16 | Marketing tools: segments, actionable lists, content, briefs and consent | List email and campaigns exist. Consent comes first, because mail to segments depends on it. |
| 17 | Invoices | The step after quotes. |
| 18 | Video calls | Depends on outside meeting services, so last. |
| 19 | Home pages with charts | Built for `0.2.0` ([#257](https://github.com/occupysaas/salescompel/issues/257)), ahead of its place in this list. Home sums up Sales, Marketing and Service with charts. Sales, Marketing and Service get a home page each: open opportunities, deals closing this month, tasks and forecast; active campaigns, new leads and list emails; and, once Cases exist, cases. Today's Home, a list of every object, becomes the Settings home page. |

**Added on 2026-12-23** by maintainer decision: items 15–18. The sidebar had shown them as planned although no item covered them. It now shows only pages that exist.

**Added on 2026-12-24** by maintainer decision: item 19.

**Scheduled early (2026-12-12):** items 1–3 are Plans 60–77 in [the parallel paths](../../paths/README.md), by maintainer decision ahead of the first release, which they never hold up. Plan 20's design is the starting point for Plan 67. Items 4 and 5 followed on 2026-12-15 as Plans 78–85 ([design](2026-12-15-sales-cutover-paths-design.md)). Items 7–9 followed on 2026-12-21 as Plans 88–105 ([design](2026-12-21-integration-paths-design.md)); item 6 (Apex) followed the same day as Plans 106–123 ([design](2026-12-21-apex-paths-design.md)). An item's `roadmap-vote` issue closes once it is scheduled.

**Not planned:** a SalesCompel-specific CLI plugin as a substitute for compatibility; proxying to real Salesforce; paid tiers.

## 6. Keeping later work possible

Automation is deferred, not ignored. Plans 27 and 29–33 must keep these seams, without building the features behind them:

- **One write path.** Every REST, Composite, Bulk, UI and import write goes through one record service, so transaction-ordered hooks can be added at one point.
- **Explicit execution context.** User, tenant, API version, privilege mode and sharing mode are passed through the record and query services.
- **Transaction scope.** A single request's writes can share one database transaction across multiple objects.
- **Metadata retention.** Unknown or inactive metadata is retained exactly enough to activate later.
- **Transactional job outbox.** Plan 32's job table is designed so events can later be added without changing the write path.

## 7. How the old plan maps to this one

| Milestone | In the first release | Later |
| --- | --- | --- |
| M0 | Typical-org assumptions and the dry-run classifier | Full named profile |
| M1 | Existing laboratory; pinned npm CLI, JSforce and Python clients | Plugin runner, Docker and proxy |
| M1R | Per-plan changelog reviews | Full archive review |
| M2 | Remaining acceptance closed by Plans 27 and 36 | — |
| M3 | Plans 25, 26 and 29–32 | SOAP, SAML, device flow, remaining surfaces |
| M4 | Plans 27, 28 and 33–35 | Remaining field types, development lifecycle, org security settings |
| M5 | Plans 44–47 | Deltas, cutover, history and audit-trail mappings |
| M6 | Plans 36–43 | Forecasting, territories, multi-currency, Person Accounts, email |
| M7 | Seams only (§6); feasibility results retained | §5 items 1–3, 6 and 11 |
| M8 | None | §5 items 8–9 |
| M9 | Plans 48–50 as a release, not certification | Item 13 |
| M10 | None | Item 14 |

## 8. Evidence and calls made in this draft

**Edition availability, checked 2026-11-04.** The official Salesforce pages found were older versioned documents, and no current edition matrix was retrieved. Confirm each before publishing audience claims.

| Feature | Finding | Confidence |
| --- | --- | --- |
| Apex | Salesforce's Apex guide lists Enterprise, Performance, Unlimited, Developer and Database.com ([v244 guide](https://developer.salesforce.com/docs/atlas.en-us.244.0.apexcode.meta/pages/apex_intro_what_is_apex.htm)). | Official, older |
| Flow | Salesforce's documentation lists Essentials, Professional and above ([Visual Workflow guide, v220](https://resources.docs.salesforce.com/220/latest/en-us/sfdc/pdf/salesforce_vpm_implementation_guide.pdf)). Pro Suite includes flow automation per the [navigation inventory](../../compat/ui/navigation-inventory.md), from a third-party source. A reported limit on flows in lower editions is unconfirmed. | Official, older |
| LWC and Visualforce | **Unconfirmed.** Sources found conflict or are out of date. | Low |
| Formulas and validation rules | **Unconfirmed** by this search. Their position in §5 rests on judgment that they are common in small orgs. | Low |

**Calls made in this draft, for the maintainer to check:**

1. Plan list, numbering, order and budgets.
2. Using zeroauthy's label "early preview" for the release.
3. Formula fields retain their definition but do not serve copied values as live results.
4. Row-level security and migrations move to the start of stage B.
5. Reports and dashboards are required, in basic form, because a simple sales team expects them. This is the easiest item to cut if the budget slips.
6. Sharing is required rather than deferred, because otherwise the first release would expose records too widely for real team use.
7. No telemetry; demand data comes from reports people choose to share.
8. Plan 20 is parked rather than finished, although it is the last unrun feasibility probe.

**Left to each plan's builder:** details not named here, including the exact client commands, within the rule that a real unmodified client proves each feature.

## 9. Risks

- **Size.** Plans 27, 29, 35, 43 and 45 are large. Their designs should split them rather than let them grow. Salesforce is a much larger target than Auth0, so zeroauthy's pace is not a forecast here.
- **Documentation-only behavior.** Some contracts will ship unobserved and may be wrong. The compatibility page says which, and correcting one to match Salesforce counts as a fix rather than a break.
- **Later rework.** Plans 19, 21 and 22 passed only on synthetic subsets. They do not prove Apex, custom UI or real packages will fit. §6 reduces this risk but does not remove it.
- **Report accuracy.** A dry-run report that misses a blocker does more damage than a missing feature. Plan 44's fixtures must grow whenever a new metadata type is classified.
- **Moving target.** Salesforce ships three releases a year. Per-plan changelog reviews keep this visible.
- **Expectations.** A public preview may be read as a promise of parity. The first thing on the compatibility page must be what does not work.

## 10. Maintainer decisions (2026-11-04)

1. **Version label:** the first release is a `0.x` early preview, not `1.0`. Far more of the product is still missing than at zeroauthy's 1.0.
2. **Branch policy.** Plan 49 merged in [#104](https://github.com/occupysaas/salescompel/pull/104). Code reaches `main` only through a PR that passes `gate`. The maintainer may push docs-only changes directly. Publish from `release` or a `release/**` patch branch with maintainer approval. Plans 48 and 50 have merged; the clean-machine test ([G50-01](../../compat/plan-50-first-run-docs.md)) is done.
3. **Older roadmaps:** both older roadmaps and the README point to this document for the current order of work.
4. **Optional items and later work (2026-12-05):** the "if ready, never waited for" items in §4 are open to contributors now, as Plans 51–55 in [docs/paths](../../paths/README.md). Formulas, Flow and the rest of §5 were to stay after the first `0.x` release; the maintainer later scheduled items 1–9 early (see [docs/paths](../../paths/README.md)), and items 1–3 have merged.

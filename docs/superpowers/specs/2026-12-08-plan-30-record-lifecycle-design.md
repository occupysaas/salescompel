# Plan 30 — Record lifecycle: design

Issue: [#20](https://github.com/occupysaas/salescompel/issues/20).
Brief: [docs/paths/plan-30-record-lifecycle.md](../../paths/plan-30-record-lifecycle.md).
Roadmap: §3, Plan 30.

## Intent

Salesforce clients assume every record carries its history (who created and
last changed it, and when), that a delete can be undone for a while, and that
an integration can ask "what changed or was deleted since yesterday". Sync
tools, backup tools and data loaders depend on these. SalesCompel today
deletes for good, has audit fields on only a few objects, and has none of the
change-tracking calls. Plan 30 adds them, and with them the API-usage
reporting (`/limits`, `Sforce-Limit-Info`) and conditional request headers that
the same clients read.

Plan 30 also unblocks track R: Plan 32 (Bulk API 2.0) needs it, and Plans 45
and 46 wait on Plan 32.

Success: unmodified JSforce, simple-salesforce and `sf` calls create, delete,
find the record with `queryAll`, see it in `getDeleted`, restore it, and see it
again in a normal query with its children and search entry back, while
`getUpdated`, `/limits` and conditional headers answer as Salesforce documents.

## Goals

- Audit fields on every record object: `CreatedDate`, `CreatedById`,
  `LastModifiedDate`, `LastModifiedById`, `SystemModstamp`, set only by the
  server.
- `IsDeleted` on every record object.
- Recycle bin: delete moves a record and the children its delete cascades to
  into the bin; undelete restores them; records leave the bin after 15 days or
  when emptied.
- `GET /queryAll` and its `nextRecordsUrl`, returning live and deleted rows.
- `GET /sobjects/{Object}/updated/?start=&end=` and
  `GET /sobjects/{Object}/deleted/?start=&end=`.
- Restore and empty through the calls clients use (see "Restore over the
  wire").
- 15- and 18-character IDs accepted everywhere an ID is accepted.
- `GET /limits` and the `Sforce-Limit-Info` header on REST responses.
- Conditional headers on sObject rows: `If-Modified-Since`,
  `If-Unmodified-Since`, `If-Match` and `If-None-Match` with an `ETag`.
- A Recycle Bin page in the web app: list, restore, empty.

## Non-goals

- Setting audit fields on create ("Set Audit Fields upon Record Creation").
  Plan 45 needs it for provenance and adds it there.
- Enforcing API limits (`REQUEST_LIMIT_EXCEEDED`). Plan 30 counts and
  reports; general rate limiting is Plan 48.
- Field history tracking, `merge`, and hard delete (Bulk `hardDelete` is Plan
  32).
- Recycle bin capacity by storage (Salesforce's 25× storage rule). Only the
  15-day rule applies.
- Setup objects (User, Profile, PermissionSet, sharing setup, metadata): they
  are not recyclable in Salesforce either.

## Anti-goals

- A deleted record visible anywhere it was not before: SOQL without
  `queryAll`, search, list views, reports, dashboards, lookups, recent items,
  related lists, Composite, Collections. Option 2 below exists to make this
  structurally impossible rather than a filter someone can forget.
- A restore that breaks an invariant the live path keeps: campaign totals,
  quote sync, line-item totals, search index, sharing closure, uniqueness.
- A schema change that reaches the live table and not its bin table.
- Record values in logs, errors or evidence.

## Constraints

- CLEAN_ROOM.md: behavior from Salesforce documentation and trial-org wire
  observation only.
- No org identifiers in committed files. Every commit signed off. No source
  file over 500 lines. Forward-only migration, numbered at merge time.
- Acceptance and the full Go suite run only in CI. No timing assertions.
- Brief sections "Campaign totals (Plan 41)" and "Quote sync (Plan 53)" and the
  Plan 42 record ("retain search maintenance on delete and reindex restored
  records and descendants on undelete") are binding.

## Approaches

Where deleted records live (decided by the maintainer: option 2):

1. Mark rows deleted in place (`is_deleted` column). `queryAll` is trivial,
   but every existing read path needs a new filter and the database's own
   cascades must be rewritten. One missed filter leaks deleted records.
2. **Chosen: a twin bin table per object.** Each record table
   `sc_records.o_x` gets `sc_bin.o_x` with the same columns plus bin columns.
   Delete moves rows there; undelete moves them back. Existing reads are
   untouched; `queryAll` reads both. Cost: every column change must reach both
   tables.
3. One JSON recycle-bin table. Simplest storage, but `queryAll` could not
   filter or join on deleted rows.

## Design

### Audit fields

Every table in `sc_records` gains `created_date timestamptz`,
`created_by_id varchar(18)`, `last_modified_date timestamptz`,
`last_modified_by_id varchar(18)` and `system_modstamp timestamptz`, all
NOT NULL after backfill. Objects that already have some of these columns
(OpportunityHistory, CampaignMember and others found by the migration) keep
their column and gain the missing ones. The catalog gets the five fields plus
`IsDeleted` (a computed boolean: false on live rows, true on bin rows) for
every record object, with Salesforce's describe flags: not createable, not
updateable, filterable, sortable, `CreatedById`/`LastModifiedById` lookups to
User with relationship names `CreatedBy`/`LastModifiedBy`.

The one write path (`internal/records`) sets them: create sets all five to the
transaction's timestamp and the running user; update sets the last-modified
pair and `SystemModstamp`; a client value for any of them is refused as
Salesforce refuses it (exact error from Task 1). Writes the server makes on
the user's behalf (rollups, campaign totals, quote sync) bump
`SystemModstamp` and the last-modified pair of the rows they change, as
Salesforce does for system changes (Task 1 checks whether `LastModified*`
moves too; if only `SystemModstamp` moves, follow that).

Backfill of existing rows: all three timestamps to the migration time; both
user columns to the record's owner, or for unowned objects the tenant's first
System Administrator. Recorded as a decision: pre-Plan-30 rows have no real
history.

New custom objects get the columns in `CREATE TABLE`; `admin_tx.go` owns
that.

### The bin tables

Schema `sc_bin`, one table per record table, same name. Columns: every column
of the live table (same types, no constraints except NOT NULL on `tenant_id`
and `id`, no foreign keys, no unique indexes) plus:

| Column | Meaning |
| --- | --- |
| `deleted_date timestamptz` | when it entered the bin |
| `deleted_by_id varchar(18)` | who deleted it |
| `delete_root varchar(18)` | the id the user deleted; equal to `id` for that record, the parent's id for cascaded children |
| `restore_links jsonb` | lookups cleared by `SetNull` when this record was deleted, as `[{object, id, field}]`, kept on the root only |

Primary key `(tenant_id, id)`, indexes on `(tenant_id, deleted_date)` and
`(tenant_id, delete_root)`. RLS policies and grants match the live table.

One schema helper owns every DDL change to a record table and applies it to
both tables in the same transaction: create table, add column, drop column,
change column type, drop table. Every existing caller
(`internal/metadata/admin_tx.go`, `fieldspec.go`, `record_type_field.go`,
metadeploy, the schema fixture's cleanup if it touches record tables) goes
through it. A test enumerates every record object in a seeded tenant after a
deploy that adds, changes and drops fields and asserts each bin table has the
live columns plus the bin columns, in matching types.

### Delete

The existing delete keeps its checks and hooks, then, instead of `DELETE`:

1. Compute the cascade set: children reachable through `Cascade` lookups,
   recursively, collected per object with set-based queries (no per-row
   round trips).
2. Record `restore_links`: rows whose lookup to any deleted id is `SetNull`.
3. Copy the root and the cascade set into their bin tables
   (`INSERT … SELECT`), deepest first, with `deleted_date` = transaction time
   and `delete_root` = root id.
4. `DELETE` the root; the database's own cascades and `SetNull` remove and
   clear the live rows as today.
5. Search, shares, campaign recount and quote sync run exactly as today
   (`removeSearch`, `dropShares`, the delete hooks).

Account delete follows Salesforce (decided by the maintainer): `Contact.AccountId`
and `Opportunity.AccountId` change from `Restrict` to `Cascade`, in the catalog
and in the foreign keys, so deleting an Account takes its Contacts and
Opportunities (and, through the existing cascades, their contact roles, line
items, histories and campaign members) into the bin with it, and undeleting
the Account restores them all. Each cascaded object's delete hooks run for its
rows (campaign recount, quote sync, line-item totals, search removal), as if
deleted one by one but set-based. Salesforce's own refusals for deleting an
Account (for example, rules about closed opportunities or related records
that block the delete) follow Task 1 and the documentation; anything not
reproduced is a recorded gap. A Contact or Opportunity deleted alone is
unchanged.

Composite, Collections and the web app reach delete through the same path, so
they all use the bin.

### Undelete

`Undelete(ids)` on `records.Tx`, per id, all-or-none per id as Salesforce
reports per-id results:

- The id must be a bin root the user may restore: the user would have
  owner-level access to it if it were live (sharing closure evaluated on the
  bin row's `owner_id`), and delete permission on the object; or Modify All.
  A cascaded child id alone is refused with Salesforce's error (Task 1).
- Every non-cascade lookup on the restored rows must point at a live record
  (or be null); a parent that is itself in the bin or gone gives Salesforce's
  error (Task 1) and nothing is restored.
- Rows move back top-down (`INSERT INTO live SELECT live columns FROM bin`,
  then delete from bin). A unique-index conflict (external ID, unique field)
  fails the id with `DUPLICATE_VALUE`.
- `restore_links` lookups are set back when the field is still null and the
  row is live.
- After the move: reindex search for the restored records and descendants
  (Plan 42), put back the record's manual shares if Task 1 shows Salesforce
  restores them (delete then copies `sc_sharing.shares` rows into
  `sc_bin.shares` before `dropShares`; otherwise they are dropped as today), run `recountCampaigns` for affected
  campaigns, `recomputeQuote` for restored quote lines, and the line-item
  total hooks. `SystemModstamp` and last-modified move to now; `CreatedDate`
  stays.

Undelete hooks are registered next to the existing delete hooks in
`internal/records/hooks.go`, so an object with a delete hook must declare its
undelete behavior; a test lists hooked objects and fails when one has a
delete hook and no undelete hook.

### Leaving the bin

- `EmptyRecycleBin(ids)` removes bin roots (and their cascaded rows) the user
  may restore.
- Rows older than 15 days are purged by `salescompel recyclebin purge`, which
  operators run on a schedule, and also, cheaply, inside each delete
  transaction for the same tenant (bounded batch) so a tenant that never runs
  the command still converges.
- `getDeleted` and `queryAll` ignore bin rows older than 15 days even before
  they are purged.

### queryAll

`GET /queryAll?q=` and `GET /queryAll/{locator}`. The SOQL engine gets an
`IncludeDeleted` option. With it, the base object's `FROM` becomes
`(SELECT live columns, false AS is_deleted FROM live UNION ALL SELECT live
columns, true FROM bin WHERE deleted_date > now() - 15 days)`; parent paths
and child subqueries keep reading live tables only (a deleted child whose
parent is also in the bin shows null parent fields: recorded gap).
Locators remember the option so `nextRecordsUrl` continues under
`/queryAll/`. Sharing and field permissions apply as for live rows.
`IsDeleted` filters work in both `query` and `queryAll`; in `query` it is
always false.

Composite query subrequests to `queryAll` stay a gap (Plan 31 records it).

### getUpdated and getDeleted

REST:

- `GET /sobjects/{Object}/updated/?start=&end=`: `{"ids": [...],
  "latestDateCovered": …}` from live rows whose `SystemModstamp` is in range.
- `GET /sobjects/{Object}/deleted/?start=&end=`: `{"deletedRecords": [{"id",
  "deletedDate"}], "earliestDateAvailable", "latestDateCovered"}` from bin
  roots and cascaded rows in range.

Range rules (window size, how far back `start` may go, rounding of
`latestDateCovered` to the minute, error codes for a bad range) follow the
documentation and Task 1. Only records the user can see are listed. The object
must be replicable; describe reports `replicateable` true for record objects.

### Restore over the wire

Salesforce's REST API has no undelete resource; clients restore through the
SOAP API's `undelete` and empty with `emptyRecycleBin` (to be confirmed in
Task 1, together with which client libraries expose them). Plan 30 adds a
partner SOAP endpoint at `/services/Soap/u/65.0` serving only `undelete`,
`emptyRecycleBin`, `getDeleted` and `getUpdated`; every other operation
returns a SOAP fault naming it unsupported. It reuses the session handling of
the Metadata SOAP endpoint (`http_soap_session.go`). Acceptance calls it with
raw SOAP from the Node harness and through any client that exposes the call.

### IDs

`recordid.Normalize` already accepts 15 and 18 characters. Plan 30 audits every
place an id enters (URL path segments, JSON bodies including lookups and
Composite references, SOQL literals and `IN` lists, SOSL, list-view filters,
`undelete`/`emptyRecycleBin`, `getDeleted` results, Collections `ids=`) and
adds a table-driven test that sends the 15-character and the
case-insensitive-suffix 18-character form through each. Responses always use
18 characters.

### /limits and Sforce-Limit-Info

- A per-tenant counter of API requests per UTC day
  (`sc_setup.api_usage(tenant_id, day, requests)`), incremented once per
  authenticated REST and SOAP request with an upsert in its own small
  transaction after the response is decided. Requests by the web app count,
  as Salesforce counts them.
- The allowance is the documented Professional/Enterprise formula; Plan 30
  uses a tenant setting `DailyApiRequests` with the documented default for the
  edition the tenant reports, changeable with `salescompel org set`. Recorded
  as a decision: no per-license arithmetic.
- `GET /limits` returns the documented shape for `DailyApiRequests` (`Max`,
  `Remaining`) and the other keys Task 1 sees on the trial org, with values
  from the documentation and SalesCompel's real numbers where it has them
  (storage from `pg_total_relation_size` of the tenant's rows is out of
  scope; documented defaults, logged as a gap).
- Every REST response carries `Sforce-Limit-Info: api-usage=N/M`.

### Conditional headers

On `GET`, `PATCH` and `DELETE /sobjects/{Object}/{id}` (and by external ID):

- `ETag`: a strong tag derived from the record id and `SystemModstamp`.
- `If-None-Match` matching on `GET` → 304. `If-Match` not matching on
  `PATCH`/`DELETE` → 412.
- `If-Modified-Since` on `GET` → 304 when `SystemModstamp` is not later.
  `If-Unmodified-Since` on `PATCH`/`DELETE` → 412 when it is later.
- Error bodies and the exact header formats (quoting, weak tags, date format)
  follow Task 1. Describe's `If-Modified-Since` is included if Task 1 shows it
  in use by the clients we test.

### Web app

- Record delete already exists; its confirmation says the record goes to the
  Recycle Bin and can be restored for 15 days.
- A Recycle Bin page under the user menu: the user's own deleted roots (and,
  for users with Modify All Data, all), with object, name, deleted date;
  Restore and Empty actions with the existing modal rules (docs/ui-ux.md),
  messages for each per-id failure, localized in every catalog.
- The page uses the public calls (SOQL `queryAll` on each object would be
  heavy, so a candidate read endpoint `GET /candidate/recyclebin` lists roots
  across objects; restore and empty go through the SOAP calls or a candidate
  POST, builder's choice, recorded).

### OpenAPI

New REST resources (`/queryAll`, `/updated`, `/deleted`, `/limits`, the
candidate recycle-bin endpoints) and the new headers go into
`api/candidate-openapi.yaml` with `x-source` provenance.

### Code layout

- `internal/records`: `bin.go` (cascade set, move, restore links),
  `undelete.go`, `audit.go`, hooks registration.
- `internal/metadata`: the twin-table DDL helper and the audit/IsDeleted
  catalog fields.
- `internal/soql`: the `IncludeDeleted` option.
- `internal/platform`: `http_lifecycle.go` (updated, deleted, queryAll
  routes), `http_limits.go`, `http_soap_partner.go`, conditional headers in
  the sObject read/write handlers.
- Migration: audit columns and backfill, `sc_bin` tables for every existing
  record table, `api_usage`, catalog rows.
- `cmd/salescompel`: `recyclebin purge`.
- `web/src`: the Recycle Bin page.

### Tests and acceptance

- Go: an Account with Contacts, Opportunities, line items, contact roles and
  campaign members deleted and restored, with every total, sync and search
  entry equal before and after; delete/undelete per seeded object with each hook (campaign totals,
  quote sync, line items, search); cascade and restore-links round trips;
  refusals (child id, deleted parent, duplicate value, no access); purge age;
  queryAll paging across live and bin; getUpdated/getDeleted ranges; the
  twin-table drift test; the ID matrix; conditional-header matrix; limits
  counter; the "no deleted row in any read path" test that deletes one record
  of each object and runs SOQL, search, list views, reports and recent items.
- Upgrade test: a pre-Plan-30 database migrates with audit backfill and bin
  tables.
- Acceptance (CI): JSforce delete → `queryAll` → `sobject().deleted()` →
  raw SOAP undelete → query; simple-salesforce `query_all` with
  `include_deleted`, `updated()` and `deleted()`; `sf data query --all-rows`;
  `/limits` and the header through JSforce `conn.limitInfo` /
  `conn.request('/limits')`; conditional GET/PATCH through raw HTTP; the
  Recycle Bin page in Playwright for each catalog language.

### Task 1: observation (trial org)

Under CLEAN_ROOM.md, read-only where possible and using records created for
the purpose: audit field describe flags and the error for setting them;
delete and undelete of an Account with Contacts and Opportunities (what
cascades, what restores, lookup restore, what blocks an Account delete); the
errors for undeleting a child or
a record whose parent is deleted; `queryAll` and `IsDeleted`; `updated` and
`deleted` shapes, range limits and errors; the SOAP `undelete`,
`emptyRecycleBin`, `getDeleted` envelopes; `/limits` keys and
`Sforce-Limit-Info`; ETag and conditional header behavior; whether system
changes move `LastModifiedDate`. Where the trial org can't show something,
follow the documentation and log the gap. Task 1 never blocks the plan.

## Decisions for the maintainer

- Account delete cascades Contacts and Opportunities into the bin, as
  Salesforce does (decided 2026-12-08).

## Left to the builder

- How the cascade set is collected (recursive CTE or per-level loop), as long
  as it is set-based.
- Whether restore and empty in the web app use SOAP or a candidate POST.
- File names inside the packages listed above, within the 500-line limit.
- Which extra `/limits` keys to include beyond `DailyApiRequests`, from Task 1.

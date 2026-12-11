# Plan 46 — Reconciliation and export

## Summary

Plan 46 lets an operator check a completed load against its source or check an export against the tenant that produced it. The compatibility decisions below come from the [reviewed design](../superpowers/specs/2026-12-10-plan-46-reconciliation-export-design.md).

## Decisions

| # | Decision |
| --- | --- |
| D46-01 | Reconcile re-derives each expected record from the load's rules; it does not trust the load's counts. |
| D46-02 | Two modes: load check (needs a complete load run of the same input) and export check (input's source org is the tenant's own org ID). Anything else exits 5. |
| D46-03 | Changes made after the load or export are explained, listed separately, and don't fail the reconcile; a purged record does. |
| D46-04 | Derived values are compared with the source; a missing child explains a difference, nothing else does. |
| D46-05 | Users are checked by mapping in a load check, by value in an export check. |
| D46-06 | Export needs an active user with `ViewAllData` or `ModifyAllData`; the default is the first active System Administrator. |
| D46-07 | Export leaves out recycle-bin rows and load provenance (gaps), and never includes credentials. |
| D46-08 | Exit codes 0, 4, 5, 3, 1; reports never contain values. |
| D46-09 | No migration and no new endpoints. |
| D46-10 | Reconcile takes `--metadata` and `--run`, since the load's input hash depends on paths; a load check always wins over an export check. |
| D46-11 | A record in the recycle bin is explained (`deleted-after-load` / `deleted-after-export`); a purged one is not. |
| D46-12 | The export check uses `SystemModstamp` to tell records added after the export; its false-pass case is a gap. |
| D46-13 | The reverse pass ignores users, natural-key objects and aliases. |
| D46-14 | In-process export, maintainer's choice. Run `extract.Run` through the platform HTTP handler so export uses the served permission checks. Export issues a 24-hour CLI access token, because the extractor cannot refresh it and a large export can run for hours, and revokes it after the in-process worker stops. The token never leaves the process. If the API rejects it anyway, export prints the same session-expired hint as `extract`. The in-process worker runs only the exported tenant's metadata jobs. It stops between jobs once the extraction ends and lets a running job finish, so it never claims or interrupts another tenant's job. The served API creates its normal metadata retrieve job and notification. Token issuance performs its usual housekeeping. Only the metadata worker uses the operator connection from `MIGRATION_DATABASE_URL`. Requests use `DATABASE_URL` and `AUTH_DATABASE_URL`. Without the operator URL, supply `--no-metadata` to export data and files. |

## Gaps

| # | Gap | Operator consequence or follow-up |
| --- | --- | --- |
| G46-01 | On 2026-12-10 the available Winter ’27 index text was reviewed. The revision log returned a CSS error and could not be read. Changes to Data Export or audit fields since Plan 45 remain unverified. | Review the [Salesforce release-note changes](https://help.salesforce.com/s/articleView?id=release-notes.rn_change_log.htm&language=en_US&release=264&type=5) for both topics. |
| G46-02 | Export omits recycle-bin rows. | Only live rows can be restored from the bundle. |
| G46-03 | Export omits load provenance. | Earlier load runs and their source ID mappings do not travel with the bundle. |
| G46-04 | Reconcile does not compare permissions, sharing or reports. | Its verdict covers record and file reconciliation. |
| G46-05 | Reconcile offers no repair. | The operator investigates unexplained differences using the report. |
| G46-06 | A record missed during export and edited afterwards can pass the export check because its `SystemModstamp` qualifies it as `changed-after-export`. | Export from a quiet tenant. |
| G46-07 | Equal tenant names produce equal org IDs across servers. | Source-org keys in the ID map can collide. A matching complete load takes precedence over an export check. |
| G46-08 | A SalesCompel export skips share objects and other history and feed objects. | OpportunityHistory is exported (the load loads it as data), so the fixture’s 20 rows have a data CSV. A share object (AccountShare, ContactShare, OpportunityShare) is offered by the API only while its record object’s org-wide default is Private or Public Read Only (D34-08). Then every API user can read it, and the extractor skips it and declares it in the manifest as `inaccessible`. Under Public Read/Write, as in the fixture, the API offers no share object, so the manifest does not list it. Either way the bundle carries no share rows, so manual shares do not travel, and the export check does not report share objects. Any other skipped object that the API lists is declared in the manifest as `inaccessible` with the reason "not extracted: share, history or feed object". |
| G46-09 | Closed. The in-process metadata worker used to claim any tenant’s pending job and could cancel it mid-run. It now runs only the exported tenant’s jobs and lets a running job finish (D46-14). | None. Queued metadata work of the exported tenant runs during the export. |

## What a SalesCompel export contains

On December 10, 2026, a disposable tenant loaded from the clean Plan 45 fixture produced the following counts at API version 65.0. The tenant column counts IDs returned by a separate query. The bundle column counts CSV rows after the header. All stored blob digests matched their exported bytes, including earlier ContentVersion revisions.

| Object | Tenant rows | Bundle rows |
| --- | ---: | ---: |
| Account | 40 | 40 |
| AccountShare | unknown | omitted |
| Attachment | 2 | 2 |
| Campaign | 3 | 3 |
| CampaignMember | 20 | 20 |
| CampaignMemberStatus | 2 | 2 |
| Contact | 1000 | 1000 |
| ContactShare | unknown | omitted |
| ContentDocument | 2 | 2 |
| ContentDocumentLink | 3 | 3 |
| ContentVersion | 3 | 3 |
| FieldPermissions | 353 | 353 |
| Group | 1 | 1 |
| GroupMember | 0 | 0 |
| Lead | 0 | 0 |
| LeadStatus | 5 | 5 |
| ObjectPermissions | 28 | 28 |
| Opportunity | 30 | 30 |
| OpportunityShare | unknown | omitted |
| OpportunityContactRole | 0 | 0 |
| OpportunityHistory | 20 | 20 |
| OpportunityLineItem | 20 | 20 |
| OpportunityStage | 14 | 14 |
| Organization | 1 | 1 |
| PermissionSet | 4 | 4 |
| PermissionSetAssignment | 4 | 4 |
| Pricebook2 | 1 | 1 |
| PricebookEntry | 2 | 2 |
| Product2 | 2 | 2 |
| Profile | 4 | 4 |
| Quote | 0 | 0 |
| QuoteLineItem | 0 | 0 |
| RecordType | 0 | 0 |
| User | 4 | 4 |
| UserRole | 0 | 0 |
| Widget__c | 5 | 5 |

The metadata inventory used the fixture’s operator connection to run the engine in process. The tenant column counts members returned by the metadata listing. The bundle column counts corresponding files or named fields inside object definitions. The API handler used the runtime connections for listing and retrieval.

| Metadata type | Tenant members | Bundle members |
| --- | ---: | ---: |
| BusinessProcess | 0 | 0 |
| CompactLayout | 0 | 0 |
| CustomField | 3 | 3 |
| CustomObject | 36 | 36 |
| CustomObjectTranslation | 0 | 0 |
| FieldSet | 0 | 0 |
| Layout | 8 | 8 |
| ListView | 0 | 0 |
| PermissionSet | 0 | 0 |
| Profile | 4 | 4 |
| RecordType | 0 | 0 |
| SharingReason | 0 | 0 |
| Translations | 0 | 0 |
| ValidationRule | 0 | 0 |
| WebLink | 0 | 0 |

## Evidence

Local fixture evidence comes from `TestExportBundle`. Candidate steps cover reconcile-clean, export-roundtrip and export-refusals.

CI run for `plan-46-reconciliation-export`: https://github.com/occupysaas/salescompel/actions/runs/48691946764 on commit 4052980. Every
acceptance group passed (api, browser, clients, database, lab, web), as did the
compatibility laboratory and the file-size check. Earlier runs on the branch
failed in the reconcile acceptance flow: its psql helper passed the database
URL in `PGDATABASE`, which libpq does not expand, and the refusals step
expected zero export tokens on a tenant that holds the sf CLI steps' own
tokens. Both are fixed, and the flow now names its failing stage.

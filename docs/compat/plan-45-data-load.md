# Plan 45 — Data load: observation and decisions

Status: 2026-12-09. Task 1 (observation record) of Plan 45; design in the
[spec](../superpowers/specs/2026-12-09-plan-45-data-load-design.md). Roadmap
issue [#35](https://github.com/occupysaas/salescompel/issues/35).

## Summary

Raw REST requests were sent to a disposable Base Edition trial org (API 68.0,
no Apex) with the Salesforce CLI used only as an HTTP client (`sf api request
rest`); no CLI, plugin, Data Loader or source-deploy-retrieve source was read
([CLEAN_ROOM.md](../../CLEAN_ROOM.md)). The org had no Account, Opportunity,
Campaign, Attachment or ContentDocument records before the run, and holds none
after it: every record created for these probes (attachment, content
documents with their versions and links, opportunity, campaign, accounts) was
deleted at the end and the counts were checked to be zero. Deleted records may
still sit in the org's recycle bin.

The running user is a System Administrator. Two of the settings under test were
not available:

- "Set Audit Fields upon Record Creation" is not enabled. The "without the
  permission" case is observed; the "with" case is `documented` (G45-02).
- The org has no inactive user and no spare user license to create one, and
  deactivating a user is a change to the org that this step does not make. The
  inactive-owner case is `documented` for both settings (G45-03).

Public release notes could not be read from this session; the release-note
review is therefore not done (G45-01).

No org id, instance host, username, user id, record id or token appears here.
IDs are written `<id>`; raw outputs stay outside the repository.

Every row is one of:

- `observed`: seen in a response from the reference org.
- `documented`: a public page or recollection of one states it.
- `assumed`: inferred. A gap says what would settle it.

## Observation (2026-12-09)

### Audit fields on insert (without "Set Audit Fields")

| Request | Response | Status |
| --- | --- | --- |
| `POST sobjects/Account` with `CreatedDate` | HTTP 400, errorCode `INVALID_FIELD_FOR_INSERT_UPDATE`, `fields: ["CreatedDate"]`, message "Unable to create/update fields: CreatedDate. Please check the security settings of this field and verify that it is read/write for your profile or permission set." | observed |
| Same with `CreatedById` | Same code and message shape, naming `CreatedById` | observed |
| Same with `LastModifiedDate` | `INVALID_FIELD_FOR_INSERT_UPDATE` | observed |
| `POST sobjects/ContentVersion` with `CreatedDate` | `INVALID_FIELD_FOR_INSERT_UPDATE` | observed |
| `PATCH sobjects/Opportunity/<id>` with `SystemModstamp` | Same code, naming `SystemModstamp` (also refused on update) | observed |
| `POST sobjects/Account` with `Id` | HTTP 400, `INVALID_FIELD`, message "The Id field should not be specified in the sobject data." | observed |
| Plain insert: `CreatedDate`, `LastModifiedDate`, `SystemModstamp` | All three equal, in the form `2026-12-09T22:11:17.000+0000` | observed |
| With the permission: which of `CreatedDate`, `CreatedById`, `LastModifiedDate`, `LastModifiedById` are accepted, what `SystemModstamp` becomes | Documented: all four are accepted on insert only, not on update; `SystemModstamp` is the real insert time; a `CreatedDate` in the future is refused | documented (G45-02) |

The SalesCompel normal-path refusal (D30-06) already uses the same code. Load
mode should match that code and message shape when it refuses and, when it
accepts, keep `SystemModstamp` as the load time.

### Inactive owners

| Case | Result | Status |
| --- | --- | --- |
| Insert with `OwnerId` of an active standard user | 201 | observed |
| `OwnerId` naming an inactive user, without "Update Records with Inactive Owners" | Documented: `INVALID_CROSS_REFERENCE_KEY` ("owner cannot be blank or inactive" style message) | documented (G45-03) |
| Same with the permission | Documented: accepted | documented (G45-03) |

### ContentVersion, ContentDocument and ContentDocumentLink

Request bodies were JSON with a base64 `VersionData` (the 11-byte text `hello
world`). Multipart create was not tried (G45-04).

| Fact | Observed |
| --- | --- |
| Insert `ContentVersion` with `Title`, `PathOnClient`, `VersionData` and no `ContentDocumentId` | 201 `{"id":"068…","success":true,"errors":[]}`. A `ContentDocument` (prefix `069`) is created automatically |
| Version fields | `FileType` `TEXT`, `FileExtension` `txt` (both derived from `PathOnClient`), `ContentSize` 11, `VersionNumber` `"1"` (string), `IsLatest` true, `IsMajorVersion` true, `ContentUrl` null, `ReasonForChange` null |
| `Checksum` | `5eb63bbbe01eeed093cb22bb8f5acdc3`: the lowercase hex MD5 of the bytes (`md5sum` of the same input gives the same value) |
| Document fields | `Title` from the version, `FileType`, `FileExtension`, `ContentSize` copied, `LatestPublishedVersionId` the new version, `ParentId` null, `OwnerId` the inserting user |
| Links created with no `FirstPublishLocationId` | One `ContentDocumentLink` to the owner: `ShareType` `I`, `Visibility` `AllUsers`. `FirstPublishLocationId` reads back as the owner's user ID |
| Links created with `FirstPublishLocationId` = an account | Two links: the owner (`I`, `AllUsers`) and the account (`I`, `InternalUsers`). So `I` is the stored `ShareType` even for a record, not `V` |
| Second `ContentVersion` with `ContentDocumentId` and the same `PathOnClient` | 201; `VersionNumber` `"2"`, `IsLatest` true; the first becomes `IsLatest` false; the document's `LatestPublishedVersionId` and `Title` move to the new version |
| Enhanced note: version with `PathOnClient` `x.snote` and HTML `VersionData` | `FileType` `SNOTE`, `FileExtension` `snote`, `ContentSize` the byte length, `Checksum` MD5. The same document ID is readable as `ContentNote` with `Title`, `TextPreview` (tags stripped) and `FileType` `SNOTE` |
| `GET sobjects/ContentVersion/<id>/VersionData` | 200, body the raw bytes, `content-type: application/octetstream` (sic, not `application/octet-stream`), `x-content-type-options: nosniff`, no `Content-Disposition` header |
| Insert `Attachment` with `Name`, `ParentId` (account), `ContentType`, base64 `Body` | 201 `{"id":"00P…"}`. Read back: `BodyLength` 11, `ContentType` as sent, `IsPrivate` false, `Description` null, `OwnerId` the user |
| `GET sobjects/Attachment/<id>/Body` | 200, the raw bytes, `content-type` equal to the stored `ContentType` (`text/plain`), `nosniff` |
| `Attachment` describe | Prefix `00P`; fields `Id`, `IsDeleted`, `ParentId`, `Name`, `IsPrivate`, `ContentType`, `BodyLength`, `Body`, `OwnerId`, the four audit fields, `SystemModstamp`, `Description` |
| Deleting a `ContentDocument` | 204; its versions and links go with it |

### Opportunity history and campaign member statuses

| Fact | Observed |
| --- | --- |
| Insert opportunity (stage `Prospecting`, amount 1000) | One `OpportunityHistory` row at once: `StageName` `Prospecting`, `Amount` 1000, `CloseDate` as sent, `Probability` 0, `ForecastCategory` `Closed` (this org's stage values; a trial with default stages would be expected to differ, so only the one-row-on-create fact is relied on) |
| `PATCH` stage to `Closed Won` and amount to 2000 | A second history row: `Closed Won`, 2000, `Probability` 100, `ForecastCategory` `Closed`. `CloseDate` became the current date (Salesforce moves the close date of a newly closed opportunity to today, even though the request did not name it) |
| `POST sobjects/OpportunityHistory` | HTTP 400 `CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY`, "entity type cannot be inserted: Opportunity History". So only load mode can insert it |
| `OpportunityHistory` has `IsClosed` / `IsWon` | No: `INVALID_FIELD` when queried. They exist on `Opportunity` only |
| Insert campaign | Two `CampaignMemberStatus` rows at once: `Sent` (`IsDefault` true, `HasResponded` false, `SortOrder` 1) and `Responded` (`IsDefault` false, `HasResponded` true, `SortOrder` 2) |

### Key prefixes

From `GET sobjects` (API 68.0, `keyPrefix`), for the standard objects
SalesCompel has or this plan adds:

| Object | Prefix | Object | Prefix |
| --- | --- | --- | --- |
| Account | `001` | Product2 | `01t` |
| Contact | `003` | Pricebook2 | `01s` |
| Lead | `00Q` | PricebookEntry | `01u` |
| Opportunity | `006` | User | `005` |
| OpportunityLineItem | `00k` | Profile | `00e` |
| OpportunityContactRole | `00K` | UserRole | `00E` |
| OpportunityHistory | `008` | Group (queues, groups) | `00G` |
| Campaign | `701` | Task | `00T` |
| CampaignMember | `00v` | Event | `00U` |
| CampaignMemberStatus | `01Y` | Case | `500` |
| Attachment | `00P` | Note (classic, Plan 40) | `002` |
| ContentDocument | `069` | ContentVersion | `068` |
| ContentNote | `069` (same as ContentDocument) | ContentDocumentLink | `06A` |
| Order | `801` | Organization | `00D` |

Collisions to remember: `OpportunityPartner`, `AccountPartner` and `Partner`
all use `00I`; `LeadStatus` and `OpportunityStage` both use `01J`;
`ContentNote` shares `069`. The prefix test must therefore be keyed on the
objects SalesCompel has, not on a global prefix-to-object map. Quote
(`0Q0`) and QuoteLineItem (`0QL`) are not enabled in this org and are
`documented` only.

## Decisions

Copied from the spec's designer's calls; the builder revises a row only by
adding a dated note below it.

| # | Decision |
| --- | --- |
| D45-01 | CLI only (`salescompel import load`), no web page to run a load. |
| D45-02 | Source IDs become SalesCompel record IDs when the prefix matches and the ID is free; custom objects adopt the source prefix when they have no records; otherwise IDs are remapped and reported. Old-ID translation for remapped rows is a gap. **2026-12-22.** [Plan 84](plan-84-delta-load.md#decisions) (D84-10): a record GET for the old ID returns 404 naming the new ID when the object matches. |
| D45-03 | A full load rerun skips already-loaded rows. **2026-12-22.** [Plan 84](plan-84-delta-load.md#decisions) applies changes from a delta and keeps local edits by default. |
| D45-04 | Objects without a source `Id` column are refused, since they can't be made idempotent. |
| D45-05 | Unmatched source users are created inactive with no login; matched by username, then unique email; a mapping file overrides. Queues as owners map to the `--as` user. |
| D45-06 | Audit fields come from the source ("Set Audit Fields" behavior); provenance lives in the ID map and run tables, not in extra record columns. |
| D45-07 | Each hook declares keep, skip or defer; history rows, default campaign statuses and quote line mirroring are skipped; totals are deferred and recomputed once per parent. |
| D45-08 | Unresolved nillable references are nulled with a warning; unresolved required references fail the row. |
| D45-09 | Plan 45 adds Attachment, ContentDocument, ContentVersion and ContentDocumentLink with blob storage, blob download, base64 REST create and a read-only Notes & Attachments related list. Classic `Note` stays with Plan 40; enhanced notes come through ContentVersion. |
| D45-10 | A blocked dry run needs `--accept-blockers`; invalid input never loads. |
| D45-11 | Exit codes 0, 4, 2, 3, 5 and 1. |
| D45-12 | The load deploys the input's metadata first unless `--skip-metadata`. |

Notes from the observation that bear on these calls:

- D45-07: confirmed that Salesforce writes the history row on create and on
  stage or amount change, and the default `Sent` and `Responded` statuses on
  campaign create, so skipping both on load and loading the source rows as data
  matches what a Salesforce load with its own history would hold.
- D45-09: `Checksum` is MD5 hex; `FileType`/`FileExtension` derive from
  `PathOnClient`; the VersionData download content type is the literal
  `application/octetstream`; `ShareType` is `I` for the owner link and for a
  first-publish record link.

## Hook load table

Final behaviors, confirmed against the code in Task 3 (2026-12-09).
`HookLoadBehaviors()` in `internal/records` returns the declared value of
each hook; a test fails if a registered hook declares none. A hook that does
several things is declared by its most consequential effect: **defer** when
any of its work waits for the `derived` phase, else **skip** when any effect
is left out, else **keep**. The Effects column lists each effect.

| Hook | Declared | Effects on load |
| --- | --- | --- |
| Opportunity | defer | `OpportunityHistory` row on create and on stage/amount change: **skip** (source rows load as data). Stage-derived `Probability`, `ForecastCategoryName`, `IsClosed`, `IsWon`: **keep**, filled from the stage only when the source left them blank (the three read-only ones are accepted as data in load mode). Campaign totals on `CampaignId`/`Amount`/`IsWon` change: **defer** to one recount per campaign. `SyncedQuoteId` change: **skip** the line mirroring and price book copy; the link is kept (`Quote.IsSyncing` set on the named quote only). Quote `AccountId` follow and line renames: keep. Price book and probability checks: keep. `CloseDate` is never moved (SalesCompel doesn't move it on close in any path). |
| OpportunityLineItem | defer | Pricing, references and the active-entry check: keep. Mirror to the synced quote: **skip**. Roll-up onto `Opportunity.Amount`/`HasOpportunityLineItem`: **defer** to one recompute per opportunity. |
| Quote | defer | `AccountId`/price book defaults and checks: keep. Price book copy to a syncing opportunity: **skip**. Quote totals on create and on `Tax`/`ShippingHandling` change: **defer** to one recompute per quote. |
| QuoteLineItem | defer | Pricing, references and checks: keep. Mirror to the opportunity: **skip**. Quote totals: **defer** to one recompute per quote. |
| CampaignMember | defer | Lookups, status resolution, person copies, `HasResponded`/`FirstRespondedDate`: keep. Campaign totals: **defer** to one recount per campaign. |
| Campaign | skip | Default `Sent`/`Responded` statuses: **skip** (source `CampaignMemberStatus` rows load as data). Hierarchy checks (cycle, five levels): keep. |
| Contact | keep | Refreshes campaign member copies on update (derived): keep. Campaign recount runs only on delete, which a load never does. |
| Lead | keep | Member copy refresh: keep. Converted-lead update refusal: not applied in load mode, so the references phase can set lookups on a converted lead loaded as data. No conversion runs; `IsConverted`, `ConvertedDate` and `Converted*Id` are accepted as data. |
| CampaignMemberStatus | keep | Unique label, one default, sort order, responded refresh: keep. |
| OpportunityContactRole | keep | Access checks and the one-primary invariant: keep. |
| Product2, Pricebook2, PricebookEntry | keep | Standard price rules, name/code copies, delete locks: keep. |
| Account | keep | The hierarchy check on `ParentId` (Plan 57): keep. Delete hook (cascade locks); a load never deletes. |
| EmailMessage | keep | Draft default for a missing `Status`, owner default and `Name` from the subject: keep. The draft-only update rule is not applied in load mode, so a load may store any status (Plan 52). |
| EmailMessageRelation | keep | `RelationObjectType` derived from `RelationId`, and the access checks: keep (Plan 52). |
| Attachment | keep | Body stored in the blob store, `BodyLength` and the hash set: keep. |
| ContentVersion | skip | Body stored, `ContentSize`, `Checksum` (MD5), `FileType`/`FileExtension`, `VersionNumber`, `IsLatest` and the document's `LatestPublishedVersionId`/`Title`: keep. Document created when the version names none, or (load mode) with the named source ID when it isn't loaded yet: keep. Owner and `FirstPublishLocationId` links on a new document: **skip** (source `ContentDocumentLink` rows load as data). |

`Tx.DeferredTouches()` lists the parents a chunk deferred (`Campaign`,
`Opportunity`, `Quote`), each once; `Tx.RecomputeDerived` runs their work and
any work it defers in turn (campaign totals after a recomputed `Amount`)
before it returns. Recompute writes no `OpportunityHistory` row in load mode.

Differences from the spec's initial table:

- Opportunity is declared **defer**, not skip: its campaign recount is
  deferred like the member counts, since `Amount` and `IsWon` feed the
  campaign totals. The history row is skipped as the spec says.
- Contact and Lead are **keep**: their hooks recount campaign totals only on
  delete, which a load never does; their update effect (member copies) is a
  cheap derived value.
- Quote is **defer**: its totals are deferred; its sync effect (price book
  copy) is skipped.

## Gaps

| # | Gap | What would settle it |
| --- | --- | --- |
| G45-01 | Salesforce release notes since Plan 32 for Set Audit Fields, inactive owners, ContentVersion/ContentDocumentLink and Attachment were not read (no web access from this session) | A person reads the Winter, Spring and Summer notes for those four topics and adds rows here |
| G45-02 | "Set Audit Fields upon Record Creation" not enabled in the reference org; accepted-field list and `SystemModstamp` behavior are documented, not observed | Enable the setting and permission in Setup, repeat the audit-field inserts |
| G45-03 | No inactive user in the reference org; inactive-owner behavior with and without "Update Records with Inactive Owners" is documented, not observed | Deactivate a test user, enable the permission, repeat |
| G45-04 | Multipart create of ContentVersion/Attachment not tried and not built | Observe the multipart request shape |
| G45-05 | Old-ID translation for remapped rows | **2026-12-22.** Closed by [Plan 84](plan-84-delta-load.md#decisions) (D84-10). A record GET for the old ID returns 404 naming the new ID when the object matches. |
| G45-06 | App upload and edit of files and notes; the app has a read-only related list | Follow-up plan |
| G45-07 | `ContentNote` as a SOQL/REST view over SNOTE versions (observed in Salesforce, not built) | Follow-up |
| G45-08 | Classic `Note` loading | Implemented in Plan 40, pending CI. See D45-24. |
| G45-09 | `ShareType` semantics beyond storing the value (V, C, I) | Observe access differences between `V`, `C` and `I` |
| G45-10 | S3 blob storage (Postgres behind an interface, as Plan 32 bulkstore) | Recorded follow-up |
| G45-11 | Load page in the app | Recorded follow-up |
| G45-12 | `OpportunityHistory` probability and forecast values in the observed row look like a trial default stage set; stage-derived values on load follow SalesCompel's own stage table | Compare with an org using default stages |
| G45-13 | Quote (`0Q0`) and QuoteLineItem (`0QL`) prefixes are not enabled in the reference org | Org with Quotes enabled |
| G45-14 | A load keeps the `SyncedQuoteId` link but doesn't pair quote lines with opportunity lines (`QuoteLineItem.OpportunityLineItemId` is not loaded), so a later edit of a loaded synced line mirrors as a new line | Load the pairing from the source, or re-pair by product and position in the derived phase |
| G45-16 | Bulk API 2.0 refusal of a blob column (`Body`, `VersionData`) is not observed. The candidate fails the job with `InvalidBatch : Blob field <name> is not supported in Bulk API 2.0` (the header-fault shape) | Upload an Attachment CSV with a `Body` column to the reference org and copy its job `errorMessage` |
| G45-17 | The answer to a multipart create is not observed (G45-04). The candidate answers 415 `UNSUPPORTED_MEDIA_TYPE` "Multipart create is not supported by this candidate; send JSON with a base64 Body/VersionData" | Observe a multipart insert and an unsupported content type |
| G45-15 | `CampaignMember.FirstRespondedDate` takes the load date for responded members, not the source date (the field is read-only and not relaxed in load mode) | Accept it as data in load mode |

## Decisions as built

Where the build differs from the spec or settles a point the spec left open
(operator guide: [load.md](../migration/load.md)).

| # | Decision |
| --- | --- |
| D45-13 | LeadStatus keeps SalesCompel's seeded prefix `01g` (Salesforce `01J`); changing a seed prefix would break existing tenants' IDs. LeadStatus and OpportunityStage load by natural key (ApiName, MasterLabel), never as record steps. |
| D45-14 | Redirects (alias IDs) are tenant-scoped rows in `sc_load.id_alias`, not run-scoped. |
| D45-15 | The input hash covers only bundle entries (not a report folder next to them). A corrected input, including a rebuilt metadata ZIP, is a new input: exit 5 until `--abandon`. |
| D45-16 | A source `Id` that cannot be keyed (neither 15 nor 18 valid characters) fails the row with `MALFORMED_ID`. The spec remapped it (`id-remapped`, `id-malformed`); the designer's call was to fail, because a remapped row without a key cannot be matched on a rerun. |
| D45-17 | New load codes beyond the spec's list: `owner-no-read` (warning: an owner without object read access is kept), `not-loaded` (a pass 2 row that pass 1 did not load), and a reason `prefix-mixed` on `prefix-not-adopted`. |
| D45-18 | `computed-value-dropped` (warning in a load report) also covers columns the record service does not let a load write: auto-number names and Opportunity fields that are not createable. `OpportunityLineItem.TotalPrice` is dropped when `UnitPrice` is present (Salesforce accepts only one; every real export carries both); the value is calculated. |
| D45-19 | Unresolved `OwnerId`, `CreatedById` and `LastModifiedById` are substituted with the acting user and the report says so. Unresolved lookups are `reference-unresolved` warnings (`unresolved`); lookups waiting for pass 2 are `deferred` and informational. |
| D45-20 | The files phase skips (not fails) a row whose required parent did not resolve, with `reference-unresolved`; it counts toward exit 4. |
| D45-21 | `load-report.json` adds `dryRun`, `state` and per-object `phase` and `pass`. Progress lines go to standard error, with `phase <name> done` at the end of each phase. |
| D45-22 | `--source-org` falls back to the manifest `source.orgId` (new optional key, see [bundle format](../migration/bundle-format.md)), then the single `Organization.csv` `Id`, then `unknown`. |
| D45-23 | The first Ctrl-C or SIGTERM stops after the current chunk commits (exit 1, rerun resumes); a second ends the process. Metadata deploy jobs cannot be cancelled mid-run (10-minute deadline). |
| D45-24 | As of 2026-12-12, classic `Note` rows load through the existing loader using Plan 40 metadata. [Plan 40 record](plan-40-activities-notes.md). |
| D45-25 | A component the deploy refuses is a blocker (`metadata-refused`), not invalid input: with `--accept-blockers` the load deploys the rest and lists it in the report. Only a file that can't be read stays invalid. Found by rehearsing a real trial org, where one stored roll-up field refused every profile (2026-12-23). |

## Gaps recorded at build

| # | Gap | What would settle it |
| --- | --- | --- |
| G45-18 | Closed by Plan 57: `Account.ParentId` exists and loads as a deferred self-reference ([record](plan-57-account-hierarchy.md)) | — |
| G45-19 | LeadStatus prefix `01g` differs from Salesforce `01J` (D45-13) | Migrate seeded prefixes with an ID rewrite |
| G45-20 | SOQL polymorphic traversal (for example `Attachment.Parent.Name`) is unsupported | Polymorphic parent paths in the SOQL engine |
| G45-21 | `Attachment.IsPrivate` is stored, not enforced. An Attachment's create needs parent Read while edit and delete need parent Edit; an owner change also needs ownership, a place above the owner or Modify All (Plan 48, D48-29) | Observe Salesforce's rules and enforce them |
| G45-22 | `User.Title` is dropped from loaded users | Add the field |
| G45-23 | A user-supplied `ContentType` is served from the app's origin with `nosniff` only; the write path does not validate it, so an uploaded `text/html` renders | Serve user content with `Content-Disposition: attachment` or from a separate origin |
| G45-24 | The files phase skips rows whose required parent did not resolve (D45-20) | None needed; recorded for the operator |
| G45-25 | An unkeyable `Id` fails with `MALFORMED_ID` where the spec remapped (D45-16) | Decide whether to remap |
| G45-26 | Fallback and placeholder users get the `--as` user's profile, often an administrator profile | Map to a least-privilege profile |
| G45-27 | Load mode relaxations (M1 to M3 of Task 3): `OpportunityHistory` is written by a system path past object and field permissions; audit-field relaxation reaches setup-object writers; a converted lead's update refusal is dropped for every field, not only lookups | Narrow each in a follow-up |

## Evidence

Local commands (no acceptance script, no Playwright, no full Go suite; those run
in CI), against the `sc-p45-pg` test database. Each result is from the task
reports in the plan workspace.

| Command | Result |
| --- | --- |
| `go test -p 1 ./internal/metadata` | ok |
| `go test -count=1 -p 1 ./internal/files` | ok |
| `go test -p 1 ./internal/records ./internal/soql ./internal/policy ./internal/layout` | ok |
| `go test -p 1 ./internal/migration` (includes `TestDataLoadMigration`) | ok |
| `go test -p 1 -count=1 ./internal/load` | ok (about 30 s) |
| `go test -p 1 ./internal/dryrun` and `./internal/platform -run TestDryRunFixtures` | ok |
| `go test -p 1 ./internal/platform -run 'TestLoad\|TestReportsDashboardsRuntimePrivileges'` | ok |
| `go test -p 1 ./internal/bundle ./internal/extract ./cmd/salescompel` | ok |
| `go test ./internal/dryrun -run Code` and `go test ./internal/load -run EveryLoadCode` | ok (every code has a section in dry-run-codes.md) |
| `go vet ./...`, `gofmt -l .`, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh` | clean |

CI run for `plan-45-data-load`: https://github.com/occupysaas/salescompel/actions/runs/48519533729 on commit aa044bf. Every
acceptance group passed (api, browser, clients, database, lab, web), as did the
compatibility laboratory and the file-size check. The acceptance steps are the
data load, crash, rerun and file steps added in Task 16. Earlier runs on the
branch failed on a describe contract that left out the file objects and on a
wall-clock ceiling in `TestDeployConcurrentTenants`; both are fixed.

### Validation rules

Migration loads skip validation rules by default. Check the dry run's
`validation-rule-rejects-rows` items for counts and example source record IDs.
Pass `--validation-rules=run` to `salescompel import load` to enforce the rules
and include refused rows in the load report.

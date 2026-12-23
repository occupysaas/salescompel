# Plan 44 — Dry-run report: observation and decisions

Status: 2026-12-07. Task 1 (observation record) of
[Plan 44](../superpowers/plans/2026-12-07-plan-44-dry-run-report.md); design in
the [spec](../superpowers/specs/2026-12-07-plan-44-dry-run-report-design.md).
Issue [#34](https://github.com/occupysaas/salescompel/issues/34).

## Summary

An unmodified Salesforce CLI (`sf` 2.160.6) was run read-only against a
disposable Base Edition trial org (API 68.0, no Apex). Only queries, bulk
exports and a metadata retrieve were run; nothing was created, changed or
deployed. The org has no Account, Contact, Opportunity, Lead, Case, Task,
Attachment, ContentVersion or Document records, so the CSV observations come
from the `User` object (a handful of rows), with the header and null cases
confirmed on the empty objects. Data Export ("Export Now") is UI-only and was
not run (G44-01). Public release notes could not be read directly (G44-02).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The Salesforce CLI, its plugins,
Data Loader and source-deploy-retrieve were treated as black boxes and their
source was not read. No org id, instance host, username, user id, record id,
email, name or record value appears here; raw outputs stay outside the
repository.

Every row is one of:

- `observed`: seen in CLI output or files written by the CLI.
- `documented`: a public page or search excerpt states it.
- `assumed`: recalled, inferred, or the brief's starting assumption. A gap says
  what would settle it.

## Observation (2026-12-07)

### Differences from the brief's assumed layout

Later tasks (2, 3 and 7) must use this table, not the brief's assumption.

| # | Brief assumed | Observed | Applies to |
| --- | --- | --- | --- |
| 1 | `sf data export bulk` CSVs have the same header style as a Data Export | Same header text (field API names), but every header and every value is double-quoted: `"Id","Name"` / `"true","2026-..."`. Nulls are `""` | `sf data export bulk --result-format csv` |
| 2 | Datetimes are `YYYY-MM-DDTHH:MM:SS.000Z` everywhere | Bulk export: `YYYY-MM-DDTHH:MM:SS.000Z`. `sf data query --result-format csv`: `YYYY-MM-DDTHH:MM:SS.000+0000` (numeric offset, no colon, no `Z`). Both must be accepted | query vs bulk |
| 3 | CRLF line endings | Both CLI outputs use LF only (no CR byte). CRLF is still `assumed` for Data Export ZIPs and Data Loader. Readers must accept both | CLI CSVs |
| 4 | `sf data query` CSV has the Data Export header style | Header is unquoted field names, values unquoted unless they need quoting. An empty result is a file holding a single `\n` (no header at all) | query CSV |
| 5 | Data Export ZIP layout (`WE_<org>_<n>.ZIP`, `<Object>.csv` at root, `Attachments/<Id>` and `ContentVersion/<Id>`) | Not observed (UI-only). The brief's layout stands as `assumed`, G44-01 | Data Export ZIP |
| 6 | Retrieved metadata ZIP has `package.xml` at the root or under one folder | `--target-metadata-dir` writes `unpackaged.zip` with a top folder `unpackaged/` (`unpackaged/package.xml`, `unpackaged/objects/Account.object`). No directory entries in the zip. With `--unzip` the folder nests once more (`unpackaged/unpackaged/...`) | metadata ZIP |
| 7 | An Apex class, active and inactive Flow, formula field and validation rule can be retrieved | Not possible in this org: `ApexClass` and `ApexTrigger` are "not available in this organization"; `Flow`, `ValidationRule` and `WorkflowRule` are available types with zero components; the retrieved Account and Contact objects have no formula and no validation rule. Fixtures for these come from public documentation (G44-03) | metadata fixtures |
| 8 | Data Loader uppercases headers | Not observed; Data Loader was not run. Stays `assumed` (G44-04) | Data Loader |

Nothing else differed from the brief. Header = API names, `true`/`false`
booleans, empty = null, UTF-8 and `YYYY-MM-DD` dates all match (dates: no Date
column was available in any row; see G44-05).

### CSV (CLI outputs)

| Fact | `sf data export bulk` | `sf data query --result-format csv` | Status |
| --- | --- | --- | --- |
| Header | Field API names as requested (case as in the query), each quoted | Same names, unquoted | observed |
| Value quoting | Every value quoted, including booleans and empty cells | Only when needed (not exercised with commas or newlines) | observed (bulk), assumed (query quoting) |
| Null | `""` | empty between commas | observed |
| Boolean | `"true"` / `"false"` | `true` / `false` | observed |
| Datetime | `2026-01-01T00:00:00.000Z` | `2026-01-01T00:00:00.000+0000` | observed |
| Date-only | not seen | not seen | assumed `YYYY-MM-DD` (G44-05) |
| Picklist, text | plain text | plain text | observed |
| Line ending | LF | LF | observed |
| Encoding | ASCII/UTF-8 (`file` reports ASCII text; no BOM) | same | observed (non-ASCII not seen) |
| Empty result | header line only (`"Id","Name","IsDeleted","CreatedDate"`) plus LF | file is one LF, no header | observed |
| `--result-format json` (bulk) | array of objects with all values as strings (`"true"`, ISO datetimes) | n/a | observed |
| Large exports | Not exercised; the CLI writes one file per command | | assumed |

An empty object therefore gives a valid header in the bulk format but a
headerless file from `query`. A reader should treat a zero-byte or LF-only CSV
as "no header, no rows" and not as `csv-malformed`.

### Metadata retrieve

| Fact | Status |
| --- | --- |
| `sf project retrieve start -m ... --target-metadata-dir <dir>` writes `<dir>/unpackaged.zip`; the zip's `package.xml` lists the requested types and members (wildcards stay `*`) and a `<version>` equal to the project `sourceApiVersion` | observed |
| Zip entries: `unpackaged/package.xml`, `unpackaged/objects/<Object>.object`; no directory entries; LF line endings, UTF-8, 4-space indentation | observed |
| Types the edition lacks (`ApexClass`, `ApexTrigger`) are only RetrieveResult `messages`: `Entity type 'ApexClass' is not available in this organization`; the retrieve succeeds and the zip has no folder for them | observed |
| Available types with no components (`Flow`, `ValidationRule`, `WorkflowRule`) return nothing and no message. The zip's `package.xml` still lists the wildcard | observed |
| `listMetadata` for `CustomField` returns thousands of installed Data Cloud fields (`manageableState installed`) and 2,102 `unmanaged` ones, all on `__dll`/`__dlm` objects, none on Account | observed |
| Standard `Account.object` and `Contact.object` retrieved with no `<formula>` and no `<validationRules>` | observed |
| The retrieved zip passes Plan 35's reader layout (one top folder holding `package.xml`) | observed (layout), assumed (reader acceptance) |
| Flow file name `flows/<Name>.flow`, `<status>Active</status>` / `Draft` / `Obsolete` / `InvalidDraft`; ApexClass `classes/<Name>.cls` with `-meta.xml`; ValidationRule child of the object with `<active>`; formula fields with `<formula>` | documented / assumed (G44-03) |

### Release-notes review (Task 1 step 1)

| Finding | Status |
| --- | --- |
| Winter '26 added a rate limit on weekly Data Export downloads: files download one at a time with a 60-second wait between starts. It affects downloads, not the ZIP layout | documented (third-party blog excerpts) |
| Data Export ZIPs are cut into parts of roughly 512 MB, and files are deleted 48 hours after the email | documented (third-party blog excerpts) |
| No release note found that changes the Data Export CSV format, Bulk API 2.0 CSV format, or the Metadata API zip format since Plan 35 | documented (search; negative results are weak) |
| Bulk API CSV: UTF-8, comma delimiter by default, field values not trimmed; other delimiters and line endings have been selectable since API 41.0 | documented (developer guide excerpts, conflicting on delimiters) |
| The Salesforce release notes and the Bulk API guide were not read directly | assumed (G44-02) |

### Could not observe

- Data Export ("Export Now") ZIP: names, folder layout, binaries, multi-part
  splitting, line endings, header style (G44-01).
- Any CSV with a date-only column, a value containing commas, quotes or
  newlines, or non-ASCII text (the org holds no records of those kinds)
  (G44-05).
- Flow, validation rule, formula field and Apex retrieval files (G44-03).
- Data Loader CSV (G44-04).

## Decisions

Designer's calls from the spec (the maintainer chose only the entry point and
the approach). All are `assumed` as candidate choices.

| ID | Question | Decision |
| --- | --- | --- |
| D44-01 | Entry point | Command line only: `salescompel import dry-run` |
| D44-02 | Approach | Reuse the tenant's own engines read-only (approach A, maintainer's choice) |
| D44-03 | Exit codes | 0 ready or ready with warnings, 2 blocked, 3 invalid, 1 the command could not run |
| D44-04 | Report language | English only, with stable reason codes for later localization |
| D44-05 | Missing metadata | Adds warning `metadata-missing`; the verdict is at best ready with warnings |
| D44-06 | Unclassified stored types | Blockers (`type-not-reviewed`) |
| D44-07 | Unenforced security metadata (sharing rules, roles, groups, territories) | Blocker (`security-not-enforced`), because users would see less |
| D44-08 | Orphan references | Left to Plan 45 |
| D44-09 | Values SalesCompel can't hold | Blocker `value-rejected`, counted per field with the first five row numbers; not an invalid input. Inactive picklist values are accepted |
| D44-10 | Unenforced sign-in restrictions on profiles | Blocker (`login-restriction-not-enforced`) |
| D44-11 | Managed packages | One blocker per namespace (`package-not-run`); the org's own namespace comes from `--namespace` or `source.namespace` |
| D44-12 | Children of wholly stored objects | Classified one by one; needs `Check` to report them (a change to Plan 35's validation loop) |
| D44-13 | Declarative and integration types | Common declarative types get explicit warning rows, integration types are blockers, anything else is `type-not-reviewed` |
| D44-14 | Blocker links | To `docs/migration/dry-run-codes.md` on GitHub (commit of the build, else `main`) |
| D44-15 | ZIP limits | 100:1 compression ratio and 10 GB per entry by default; `--max-entry-size` raises it |
| D44-16 | Binary link in a bundle | `SalesCompelFileSha256` column in `data/ContentVersion.csv` and `data/Attachment.csv` |
| D44-17 | Read-only guarantee | One `READ ONLY` transaction rolled back at the end; no job rows, no remainders, no catalog lock |
| D44-18 | Bundle version 1 | `manifest.json`, `metadata/`, `data/<Object>.csv`, `files/<sha256>`; every file listed with SHA-256 and size; `version` above 1 is invalid; `inaccessible` list from the extractor |
| D44-19 | Verdict | invalid, else blocked, else ready with warnings, else ready |
| D44-20 | Empty CSV | (from observation) a zero-byte or LF-only CSV is an object with no header and no rows, not `csv-malformed` |
| D44-21 | CSV leniency | Datetimes accepted as `...000Z` and `...000+0000`; line endings LF or CRLF; all-quoted or minimally quoted fields |

| D44-22 | Metadata inventory | The dry run ignores the user's `package.xml`. `SplitCode` rewrites it to list the root element of every XML file as a type with members `*` (keeping `<version>`). A backup ZIP is an inventory, not a deploy request, so a narrow manifest can't hide a file. A real deploy is unchanged. A non-XML file that is not code becomes a `type-not-reviewed` blocker, and so does a file at the root of the ZIP |
| D44-23 | Code pairs | `dryrun.SplitCode` takes content and `-meta.xml` pairs (classes, triggers, pages, components, static resources, documents, email) and `lwc/` and `aura/` bundle folders out of the ZIP before `Check`, and classifies them from their folder. See G44-09 for why Plan 35's `mdapi.Split` is not changed |
| D44-24 | Object-file children | The dry run walks each CustomObject file itself for validation rules, list views and the like. Plan 35's `Split` emits only `__c` fields and record types, so an active validation rule on Account would pass without this walk |
| D44-25 | Stored-only objects | The data side owns the `object-absent` blocker for a missing or stored-only object that has rows (Rows = the row count, no per-column items). The metadata row for a standard object SalesCompel lacks is always a warning. One cause gives one blocker. Metadata alone no longer blocks on Case; the data decides |
| D44-26 | File keys | A missing key column (`Id` for an export, `SalesCompelFileSha256` for a bundle) gives one `file-missing` blocker covering the object's rows. An Attachment row with an empty hash cell is `file-missing`. A ContentVersion row with an empty hash and a non-empty `ContentUrl` is a link and expects no binary. Orphan checking is skipped when a file object could not be read in full |
| D44-27 | Package objects | An object or column in a namespace that the metadata lists as a package is info (`package-object`, `package-column`). The namespace's `package-not-run` blocker already covers it |
| D44-28 | Org-wide sign-in settings | `SecuritySettings` and `ProfileSessionSetting` are blockers `login-restriction-not-enforced`, like the profile sign-in elements, because unenforced limits let people in more broadly |
| D44-29 | Rule status | `ruleStatus` `Activating` and `Deactivating` count as active for matching rules: they are still in effect in the source org |
| D44-30 | Unknown folders | An entry outside `manifest.json`, `metadata/`, `data/` and `files/` in a bundle is `folder-unknown`: unsupported, warning, not invalid |
| D44-31 | CSV read problems | A CSV that cannot be read in full is invalid (`csv-malformed` or `encoding-not-utf8`). Its values are not judged, and file orphans are not counted |
| D44-32 | Object kinds | `__kav`, `__dlm`, `__dll` and `__chn` objects are `object-kind-unsupported`, like `__mdt` and `__e` |
| D44-33 | Long runs | The command runs without a timeout, because a multi-gigabyte export takes as long as it takes. Ctrl-C stops it. The read-only transaction rolls back |
| D44-34 | Read-only checksum | The test checksums every base table that has a `tenant_id` column outside `pg_catalog` and `information_schema`, and asserts that `sc_catalog.objects` and the Account table are covered |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G44-01 | Data Export ("Export Now") is UI-only and was not run. ZIP names (`WE_<org>_<n>.ZIP`), `<Object>.csv` at the root, `Attachments/<Id>` and `ContentVersion/<Id>` folders, CRLF, header style and multi-part splitting rest on the brief's assumption and recall. Task 3's layout is therefore a candidate | a person runs an export with and without binaries and records the layout |
| G44-02 | Salesforce release notes and the Bulk API and Data Export guides were not read directly; only search excerpts and third-party blogs | a person reads them |
| G44-03 | Apex, Flow, validation rule and formula files could not be retrieved (edition has none). Fixtures are built from public documentation | an org with Apex and flows, such as Developer Edition |
| G44-04 | Data Loader CSV (uppercase headers, quoting, BOM) not observed | running Data Loader on a disposable org |
| G44-05 | Date-only columns, quoted commas, embedded quotes and newlines, non-ASCII values in CLI CSVs not observed (the org has no such data). `YYYY-MM-DD` and RFC 4180 quoting are assumed | an org with sample records |
| G44-06 | Multi-part export splitting of one object across ZIPs is assumed from the spec (`object-split-mismatch` rule) | G44-01 |
| G44-07 | The Plan 35 reader's acceptance of a CLI-written `unpackaged.zip` (top folder `unpackaged/`) is assumed from the Plan 35 layout rules | Task 2 or 3 test |
| G44-08 | Closed by Plan 45, which added the objects. Before it: SalesCompel has no Attachment or ContentVersion object. An export with binaries gets `object-absent` blockers for them (next to `file-missing` when a binary is absent) | closed |
| G44-09 | A real `sf project deploy` of Apex, LWC or static resources fails in Plan 35's parser: `mdapi.Split` treats every file, including code bodies, as XML. The dry run works around it with `SplitCode` (D44-23). `Split` is not changed here, because a deploy would then drop code bodies without saying so | a Plan 35 follow-up |
| G44-10 | Orphan reference checking (a lookup that points at a row in no file) is left to Plan 45 (D44-08) | Plan 45 |
| G44-11 | The report is English only. Reason codes are stable so a later plan can localize them (D44-04) | a localization plan |

## Classification

Final table, as built (Task 13). It follows `internal/dryrun/rules.go`,
`data.go` and `files.go`. Where it differs from the spec, the row says so.

### Metadata items

| Type (and condition) | Classification | Severity | Reason code |
| --- | --- | --- | --- |
| ApexClass, ApexTrigger, ApexPage, ApexComponent | unsupported | blocker | `apex-not-run` |
| LightningComponentBundle, AuraDefinitionBundle, FlexiPage with custom components | unsupported | blocker | `custom-ui-not-run` |
| InstalledPackage, or any component with a namespace prefix other than the org's | unsupported | blocker, one per namespace | `package-not-run` |
| Flow with `<status>Active</status>` | stored not enforced | blocker | `flow-inactive` |
| Flow not active | stored not enforced | warning | `flow-stored` |
| WorkflowRule, ApprovalProcess, AssignmentRules, AutoResponseRules, EscalationRules with an active entry | stored not enforced | blocker | `automation-inactive` |
| The same, none active | stored not enforced | warning | `automation-stored` |
| ValidationRule with an unsupported formula | unsupported | blocker | `validation-rule-unsupported` |
| ValidationRule that refuses exported rows | supported | warning | `validation-rule-rejects-rows` |
| ValidationRule not active | supported | info | `config-stored` |
| CustomField with `<formula>` | stored not enforced | blocker | `formula-not-live` |
| CustomField of type Summary that SalesCompel calculates (Plan 63) | supported | none | none |
| CustomField of type Summary that SalesCompel cannot calculate (Plan 63) | stored not enforced | blocker | `rollup-not-live` |
| Other CustomField types Plan 35 stores | stored not enforced | blocker | `field-type-stored` |
| SharingRules, SharingCriteriaRule, SharingOwnerRule, Role, Group, Territory | stored not enforced | blocker | `security-not-enforced` |
| Profile entries restricting sign-in (`loginIpRanges`, `loginHours`, `loginFlows`, session settings) | stored not enforced | blocker | `login-restriction-not-enforced` |
| Other Profile or PermissionSet entries Plan 35 stores | stored not enforced | warning | `permission-stored` |
| DuplicateRule, MatchingRule, MatchingRules active (`ruleStatus` Active, Activating or Deactivating counts as active) | stored not enforced | blocker | `duplicate-rule-inactive` |
| The same, not active | stored not enforced | warning | `config-stored` |
| ProfileSessionSetting, SecuritySettings | stored not enforced | blocker | `login-restriction-not-enforced` |
| CustomObject of kind `__mdt`, `__e`, `__x`, `__b`, `__kav`, `__dlm`, `__dll`, `__chn`, or a custom setting | unsupported | blocker | `object-kind-unsupported` |
| Standard object SalesCompel lacks | stored not enforced | warning (the data side owns the blocker, D44-25) | `object-absent` |
| Any other CustomObject not applied by Plan 35 | stored not enforced | blocker | `type-not-reviewed` |
| ListView, CompactLayout, WebLink, FieldSet, ActionOverride, CustomTab, CustomApplication, Report, Dashboard, ReportFolder, DashboardFolder, EmailFolder, EmailTemplate, CustomLabels, Translations, CustomObjectTranslation, Layout, Letterhead | stored not enforced | warning | `presentation-stored` |
| StaticResource, Document, ContentAsset | stored not enforced | warning | `asset-stored` |
| StandardValueSet, GlobalValueSet, CustomPermission, QuickAction, PathAssistant, FlexiPage without custom components, BusinessProcess, SharingReason, RecordType, Queue | stored not enforced | warning | `config-stored` |
| CustomMetadata records, RemoteSiteSetting, NamedCredential, ExternalDataSource, ConnectedApp, AuthProvider | unsupported | blocker | `integration-not-run` |
| `*Settings` types (a listed set, and any other type ending in `Settings`) | stored not enforced | warning | `settings-stored` |
| Workflow file with an active `rules` entry | stored not enforced | blocker | `automation-inactive` |
| Workflow file, none active | stored not enforced | warning | `automation-stored` |
| Any other stored type | stored not enforced | blocker | `type-not-reviewed` |
| No metadata supplied | n/a | warning | `metadata-missing` |

### Data items

| Case | Classification | Severity | Reason code |
| --- | --- | --- | --- |
| Object exists (or would be created), every column maps | supported | info | none |
| Object neither in the target nor created, with rows | absent | blocker | `object-absent` |
| The same, zero rows | absent | info | `object-absent-empty` |
| Column with no field in the target or the metadata | absent | blocker | `field-absent` |
| System field (`Id`, `CreatedDate`, owner fields and so on) | supported | info | `system-field` |
| Column for a formula or roll-up field | stored not enforced | info | `computed-value-dropped` |
| Column for a field Plan 35 stores without a column | stored not enforced | info | `field-type-stored` |
| Field in the metadata but missing from the CSV | inaccessible | warning | `field-not-exported` |
| Entry in a bundle's `inaccessible` list | inaccessible | warning | `extractor-inaccessible` |
| Value SalesCompel can't hold | absent | blocker | `value-rejected` |
| Value not in a picklist that is unrestricted | supported | info | `value-unlisted` |
| Object from a package that does not run | unsupported | info | `package-object` |
| Column from a package that does not run | unsupported | info | `package-column` |

### File items

| Case | Classification | Severity | Reason code |
| --- | --- | --- | --- |
| Row whose binary is present | supported | info | none |
| Row whose binary is missing | inaccessible | blocker | `file-missing` |
| Binary with no row | inaccessible | warning | `file-orphan` |

### Invalid-input codes

`path-unsafe`, `path-duplicate`, `size-limit`, `archive-corrupt`,
`encoding-not-utf8`, `csv-malformed`, `manifest-invalid`, `hash-mismatch`,
`file-missing` (bundle), `file-unlisted`, `metadata-invalid`,
`object-split-mismatch`, `input-empty`. `folder-unknown` is not invalid: it is an
unsupported warning (D44-30).

## Acceptance evidence

CI run: pending CI (the URL is filled after the plan branch is pushed).

Two steps in
[`compat/clients/node/src/candidate-dry-run.ts`](../../compat/clients/node/src/candidate-dry-run.ts)
run in the candidate acceptance:

| Step | What it proves |
| --- | --- |
| `import/dry-run-fixtures` | Every fixture under `compat/fixtures/plan-44` runs through the real `salescompel` binary. The exit code, the verdict and the set of reason codes match `expected.json`, and the reports hold no cell value |
| `import/dry-run-read-only` | The runs left the tenant's record and object counts unchanged |

The Go tests cover the same ground without a binary:

| Test | What it proves |
| --- | --- |
| `TestDryRunFixtures` (`internal/dryrun`) | The same fixtures through the library, with row counts |
| `TestKnownTypesCovered`, `TestRuleRows`, `TestProfileStoredElements` | Every known metadata type has a rule row and a fixture |
| `TestEveryCodeHasMessageAndDoc` | Every reason code has a message and a section in `docs/migration/dry-run-codes.md` |
| `TestVerdict`, `TestDeterministic`, `TestShareable`, `TestNoValuesLeak` | Verdict rules, stable output, counts-only share block, no values in reports |
| `TestDryRunWritesNothing` (`internal/platform`, named `TestDryRunReadOnly` until Plan 62) | A row count and checksum of every tenant table are the same before and after a dry run, including one that evaluates validation rules (D44-34) |
| `cmd/salescompel` import tests | Flags, exit codes 0, 2, 3 and 1, refusal to overwrite, summary |

See [dry-run guide](../migration/dry-run.md), [reason codes](../migration/dry-run-codes.md)
and [bundle format](../migration/bundle-format.md).

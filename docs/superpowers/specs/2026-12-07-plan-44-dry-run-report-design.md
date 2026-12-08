# Plan 44 — Dry-run report: design

Issue: [#34](https://github.com/occupysaas/salescompel/issues/34).
Brief: [docs/paths/plan-44-dry-run-report.md](../../paths/plan-44-dry-run-report.md).
Roadmap: §3, Plan 44. Status: written 2026-12-07. The maintainer chose the
entry point (command line only) and the approach (A, below). Every other
decision is marked as the designer's call.

## Intent

Someone thinking about moving a Salesforce org to SalesCompel runs one command
on the machine where SalesCompel is installed. It reads what they already have:
a Salesforce backup ZIP, a folder of CSV exports, or a SalesCompel bundle, plus
an optional metadata ZIP. It checks that input against the target tenant and
writes a report saying what would carry over, what would be kept but not run,
and what would be lost. It changes nothing.

The roadmap calls this the product's most important honesty feature. The
report is also the source of demand data for roadmap §5: people share their
blocker counts, and those counts reorder the post-release work. There is no
telemetry, so the report must be easy and safe to share.

**Goals**

- `salescompel import dry-run` accepts a Salesforce Data Export ZIP (one or
  several parts), a folder of CSV files (Data Loader or `sf data export bulk`
  style), or a SalesCompel bundle (folder or ZIP), plus an optional metadata
  ZIP in Metadata API format.
- It validates paths, sizes, encodings, CSV structure, schemas and, for a
  bundle, hashes.
- It classifies every item as **supported**, **stored not enforced**,
  **absent**, **inaccessible** or **unsupported**, and marks each as a
  **blocker**, **warning** or **info**.
- It writes `report.json` (machine-readable, versioned schema) and `report.md`
  (human-readable), prints a short summary and sets an exit code.
- It never writes to the target tenant.
- It defines version 1 of the SalesCompel bundle format, which Plan 47 writes
  and Plans 45 and 46 read.

**Non-goals**

- Loading anything (Plan 45). Writing a bundle (Plans 46 and 47).
- Connected extraction from a live org (Plan 47).
- Checking that every reference in the data points at a record in the input
  (orphan lookups, polymorphic targets). Plan 45 resolves references and
  reports what it can't resolve.
- A page in the app. Plan 45 adds the import screen and can show this same
  report.
- Translating the report. It is English in this plan; stable reason codes let
  a later UI localize it (designer's call).

**Anti-goals** (failure even if it technically works)

- A report with no blockers for input that contains Apex, active Flow,
  formulas, active validation rules or any other item that SalesCompel stores
  but does not run. A missed blocker is worse than a missing feature (roadmap
  §9).
- A malformed, truncated or tampered input that produces anything other than
  an **invalid** verdict.
- Any write to the target tenant, including job rows or metadata remainders.
- Record values (field contents, file contents) in either report file. Row
  numbers and counts are fine.
- A second copy of Plan 35's rules that can drift from what a real deploy does.

## Constraints

- `CLEAN_ROOM.md` applies. The Salesforce export formats are learned by
  observation (Task 1) and public documentation, never by reading CLI or
  Data Loader source.
- Inputs can be several GB. Data files are streamed and never held whole in
  memory. The metadata ZIP keeps Plan 35's limits (39 MB compressed, 400 MB
  uncompressed, 10,000 files) because it goes through the same reader.
- No source file over 500 lines. Tests follow AGENTS.md: no wall-clock limits,
  acceptance runs in CI only.
- The command uses the operator database connection
  (`MIGRATION_DATABASE_URL`), like `user`, `layout` and `sharing`.

## Approaches

The maintainer chose the entry point first: **command line only**. A Setup
page with uploads and background jobs would roughly double the work, and Plan
45 needs an import screen anyway.

Three ways to build the command were considered:

- **A. Reuse the tenant's own engines, read-only (chosen).** The metadata ZIP
  goes through Plan 35's deploy validation in check-only mode. Data files are
  compared with the tenant's live catalog. One source of truth, so the report
  and the eventual load can't disagree, and tenant-specific gaps (custom
  fields already present, objects SalesCompel lacks) are visible. The cost is
  that it needs database access, so it runs where the server runs.
- **B. A standalone offline checker with its own rule table.** It would run
  anywhere, but it duplicates Plan 35's rules, drifts from them, and can't see
  the tenant's custom schema. That drift is the anti-goal "a report passes an
  org that then behaves differently".
- **C. An API client against a running server.** It needs a running server
  and admin credentials, and the data side still has to describe and compare
  on its own. More moving parts for the same answer as A.

## Command

```text
salescompel import dry-run --tenant <tenant> [--metadata <metadata.zip>]
    [--out <dir>] [--force] <input> [<input> ...]
```

- `<input>` is one of the following. The kind is detected, not flagged:
  - a SalesCompel bundle: a folder or ZIP with `manifest.json` at its root
  - a Salesforce Data Export: one or more ZIPs holding `<Object>.csv` files at
    the root (a multi-part export is passed as several inputs)
  - a CSV folder: a folder of `<Object>.csv` files
  Mixing a bundle with other inputs is refused. Several ZIPs or folders of
  the other two kinds are merged into one input set. The same object in two
  inputs is merged when the headers are identical (a large export may split
  one object across parts), and is an **invalid** item (`object-split-mismatch`)
  when they differ.
- `--metadata` takes a Metadata API ZIP (`package.xml` at the root or under
  one folder, as `sf project retrieve start --target-metadata-dir` writes it).
  A bundle carries its own `metadata/` folder, so `--metadata` with a bundle
  is refused.
- `--out` defaults to `./dry-run-report`. The command refuses to overwrite a
  folder that already has `report.json` unless `--force` is given.
- `--tenant` takes the tenant id, like the other operator commands.
- `--namespace` names the org's own namespace prefix, if it has one. A
  bundle can carry it as `source.namespace`. Components in any other
  namespace are package components (see Metadata items).
- The summary on stdout gives the verdict, counts per classification and
  severity, the top blockers and the two report paths.

Exit codes (designer's call):

| Code | Meaning |
| --- | --- |
| 0 | Verdict **ready** or **ready with warnings** |
| 2 | Verdict **blocked**: at least one blocker |
| 3 | Verdict **invalid**: the input itself failed validation |
| 1 | The command could not run (bad flags, no database, unknown tenant, cannot write `--out`) |

## Bundle format, version 1

A bundle is a folder or a ZIP of that folder:

```text
manifest.json
metadata/            # Metadata API format: package.xml and type folders
data/<Object>.csv    # one file per object
files/<sha256>       # binaries, named by content hash
```

`manifest.json`:

```json
{
  "format": "salescompel-bundle",
  "version": 1,
  "createdAt": "2026-12-07T10:00:00Z",
  "source": {
    "kind": "salesforce",
    "apiVersion": "65.0",
    "edition": "Professional",
    "namespace": ""
  },
  "files": [
    {"path": "data/Account.csv", "sha256": "…", "size": 1234},
    {"path": "files/3f1c…", "sha256": "3f1c…", "size": 99}
  ],
  "inaccessible": [
    {"object": "Account", "field": "Secret__c", "reason": "field not visible to the extracting user"}
  ]
}
```

Rules:

- Every file under `metadata/`, `data/` and `files/` is listed in `files`
  with its SHA-256 and size. A listed file that is missing, an unlisted file,
  or a hash or size mismatch is **invalid**.
- `version` above 1 is **invalid**, with a message naming the highest version
  this build reads. Unknown keys in the manifest are ignored. Unknown top-level
  folders are a warning.
- `source.kind` is `salesforce` or `salescompel`. The other `source` keys are
  optional and informational.
- `inaccessible` is how an extractor (Plan 47) records what it could not read.
  Each entry becomes an **inaccessible** item.
- Data CSV conventions are those of the CSV inputs below. File binaries are
  referenced from `data/ContentVersion.csv` and `data/Attachment.csv` by a
  `SalesCompelFileSha256` column (designer's call). Plan 47 writes that
  column; a Salesforce export doesn't have it.
- `schema/` and `identity/`, sketched in the 2026-10-14 roadmap, are not in
  version 1. Plan 47 or Plan 45 adds them as optional folders in a later minor
  revision if needed.

## Validation

Validation runs before classification. Any failure makes that item
**invalid** and the whole verdict **invalid**. Every check below has a stable
reason code.

| Check | Applies to | Reason code |
| --- | --- | --- |
| Entry path is relative, has no `..`, no backslash, no drive letter, no NUL, and is not a symlink | ZIPs and folders | `path-unsafe` |
| No two entries differ only by case | ZIPs and folders | `path-duplicate` |
| Uncompressed size per entry and compression ratio under limits (designer's call: 100:1 ratio, 10 GB per entry by default, `--max-entry-size` to raise) | ZIPs | `size-limit` |
| The ZIP opens and every entry's CRC checks out | ZIPs | `archive-corrupt` |
| Text is UTF-8 (a BOM is allowed and dropped), with no NUL bytes | CSV and XML | `encoding-not-utf8` |
| CSV follows RFC 4180: balanced quotes, the same column count on every row, no duplicate header (case-insensitive), a non-empty header | CSV | `csv-malformed` |
| The file name maps to one object API name (`Account.csv`, `My_Object__c.csv`); unknown names are kept and classified, not refused | CSV | — |
| Manifest present, valid JSON, every listed file matches | bundle | `manifest-invalid`, `hash-mismatch`, `file-missing`, `file-unlisted` |
| Metadata ZIP passes Plan 35's reader (`mdapi.ReadZip`) and its parse checks | metadata | the Plan 35 message is kept; code `metadata-invalid` |

Structural problems (everything above except the value check) make the input
**invalid**: the file is damaged or unsafe and nothing after it can be
trusted. A value that fails its type check is different: the file is fine but
SalesCompel can't hold the value. Those are **absent** blockers with code
`value-rejected`, counted per field with the first five row numbers
(designer's call). Picklist values that the metadata lists as inactive are
accepted. A value the metadata doesn't list at all is a blocker on a
restricted picklist and info on an unrestricted one. Without metadata,
picklist values are checked against the tenant's catalog only for fields the
tenant already has. Empty cells are null. `#N/A` and similar are not special
(Task 1 confirms what the exports write for null).

Classification still runs when the input is invalid, as far as the readable
parts allow, so the report lists blockers next to the invalid items.

## Classification

Every item gets one classification and one severity.

| Classification | Meaning |
| --- | --- |
| **supported** | SalesCompel applies and enforces it |
| **stored not enforced** | SalesCompel keeps it and returns it on retrieve, but it has no effect (roadmap §1) |
| **absent** | The input has it and the target has nothing to hold it, so it would be dropped |
| **inaccessible** | The input says it exists but doesn't contain it |
| **unsupported** | Code, custom UI or packaging that SalesCompel cannot run in this release, even though it may be stored |

| Severity | Meaning |
| --- | --- |
| **blocker** | The org would behave differently, or data would be lost |
| **warning** | Something visible changes, but behavior and data are kept |
| **info** | Recorded for completeness |

Verdict: **invalid** if any item is invalid, otherwise **blocked** if any
blocker, otherwise **ready with warnings** if any warning, otherwise
**ready**.

### Metadata items

The metadata ZIP is passed to a new exported check entry point on the Plan 35
engine (see Code structure). Its result says, per component, applied, stored
or failed. The dry run maps that result as follows:

- **failed** → **invalid**, with Plan 35's message, line and column.
- **applied** → **supported**, info.
- **stored** → classified by a rule table in `internal/dryrun`, keyed by
  metadata type and, where it matters, by an element of the component.
  **Unclassified stored types are blockers** ("stored not enforced, not yet
  reviewed", code `type-not-reviewed`), so a new type can't slip through as a
  pass.

`Check` must report every component it sees, including the children of a
wholly stored object (a standard object SalesCompel lacks, custom settings,
`__mdt` and the like). Plan 35's validation loop currently skips those
children, so `Check` adds them with a "stored" result. An active validation
rule on `Case` is its own blocker even when `Case` itself is absent.

For Profile and PermissionSet, `Check` reports which top-level elements were
stored rather than applied, not just a yes or no per file, so the table below
can treat them separately. The table:

| Type (and condition) | Classification | Severity | Reason code |
| --- | --- | --- | --- |
| ApexClass, ApexTrigger, ApexPage, ApexComponent | unsupported | blocker | `apex-not-run` |
| LightningComponentBundle, AuraDefinitionBundle, FlexiPage with custom components | unsupported | blocker | `custom-ui-not-run` |
| InstalledPackage, or any component with a namespace prefix other than the org's (`--namespace`) | unsupported | blocker, **one per namespace** listing its component count | `package-not-run` |
| Flow with `<status>Active</status>` | stored not enforced | blocker | `flow-inactive` |
| Flow not active | stored not enforced | warning | `flow-stored` |
| WorkflowRule, ApprovalProcess, AssignmentRules, AutoResponseRules, EscalationRules with an active entry | stored not enforced | blocker | `automation-inactive` |
| The same, none active | stored not enforced | warning | `automation-stored` |
| ValidationRule with `<active>true</active>` | stored not enforced | blocker | `validation-rule-inactive` |
| CustomField with `<formula>` | stored not enforced | blocker | `formula-not-live` |
| CustomField of type Summary (roll-up) | stored not enforced | blocker | `rollup-not-live` |
| Other CustomField types Plan 35 stores (Location, Html, EncryptedText and so on) | stored not enforced | blocker | `field-type-stored` |
| SharingRules, SharingCriteriaRule, SharingOwnerRule, Role, Group, Territory | stored not enforced | blocker | `security-not-enforced` (fails closed: users see less than in Salesforce) |
| Profile entries that restrict sign-in and SalesCompel doesn't enforce: `loginIpRanges`, `loginHours`, `loginFlows`, session settings | stored not enforced | blocker (users get in more broadly than in Salesforce) | `login-restriction-not-enforced` |
| Other Profile or PermissionSet entries Plan 35 stores (tab settings, Apex access, custom permissions, unmodelled user permissions) | stored not enforced | warning (they fail closed: the user can do less) | `permission-stored` |
| DuplicateRule, MatchingRule active | stored not enforced | blocker | `duplicate-rule-inactive` |
| CustomObject of kind `__mdt`, `__e`, `__x`, `__b`, custom setting | unsupported | blocker | `object-kind-unsupported` |
| Standard object SalesCompel lacks (Case, Task when absent, and so on) | stored not enforced | blocker if the input has data for it, otherwise warning | `object-absent` |
| ListView, CompactLayout, WebLink, FieldSet, CustomTab, CustomApplication, Report, Dashboard, EmailTemplate, CustomLabels, Translations, CustomObjectTranslation, layout behavior kept in the remainder | stored not enforced | warning | `presentation-stored` |
| StaticResource, Document, ContentAsset | stored not enforced | warning | `asset-stored` |
| StandardValueSet, GlobalValueSet, CustomPermission, QuickAction, PathAssistant, FlexiPage without custom components, BusinessProcess, SharingReason, RecordType picklist limits, Queue | stored not enforced | warning | `config-stored` |
| CustomMetadata records, RemoteSiteSetting, NamedCredential, ExternalDataSource, ConnectedApp, AuthProvider | unsupported | blocker (integrations and code depend on them) | `integration-not-run` |
| `*Settings` types (org settings) | stored not enforced | warning | `settings-stored` |

Plan 35's `describeMetadata` varies per tenant, so it can't be the list the
test checks. Instead, `internal/dryrun` keeps a fixed list of known metadata
types: every type in the table above plus the types the Task 1 retrieve
returns. A test fails if a known type has no row or a row has no fixture,
which enforces the roadmap's rule that fixtures grow whenever a new type is
classified. Anything outside the list is `type-not-reviewed`.

Namespaced data columns and objects from a package are info, because the
namespace's `package-not-run` blocker already covers them.

Without `--metadata` and without a bundle `metadata/` folder, the report
adds one warning, `metadata-missing`: Apex, Flow, formulas and validation
rules can't be detected from data alone, so the report can't say the org is
ready. The verdict is at best **ready with warnings** (designer's call).

### Data items

One item per object file, plus one item per column that isn't plain
supported. The target schema is the tenant's catalog **plus** what the
metadata check would apply, so a custom field created by the same bundle
counts as present.

| Case | Classification | Severity | Reason code |
| --- | --- | --- | --- |
| Object exists in the target (or would be created), every column maps to an applied field | supported | info | — |
| Object neither in the target nor created by the metadata, with rows | absent | blocker | `object-absent` |
| The same, zero rows | absent | info | `object-absent-empty` |
| Column with no field in the target or the metadata | absent | blocker | `field-absent` |
| Column for a system field a load sets itself or keeps as provenance (`Id`, `CreatedDate`, `CreatedById`, `LastModifiedDate`, `LastModifiedById`, `SystemModstamp`, `IsDeleted`, `LastViewedDate`, `LastReferencedDate`, owner fields) | supported | info | `system-field` |
| Column for a formula or roll-up field | stored not enforced | info (the metadata item carries the blocker) | `computed-value-dropped` |
| Column for a field Plan 35 stores without a column | stored not enforced | info (same) | `field-type-stored` |
| Field defined in the metadata but missing from the object's CSV | inaccessible | warning | `field-not-exported` |
| Object in the metadata with records expected but no CSV | not reported (Data Export lets people pick objects) | — | — |
| Entry in a bundle's `inaccessible` list | inaccessible | warning | `extractor-inaccessible` |

One cause gives one blocker. A formula field is a blocker once, on its
metadata item. Its data column is info.

### File items

| Case | Classification | Severity | Reason code |
| --- | --- | --- | --- |
| Attachment or ContentVersion row whose binary is in the input (export: by the folder layout Task 1 records; bundle: by `SalesCompelFileSha256`) | supported | info | — |
| Row whose binary is missing | inaccessible | blocker | `file-missing` |
| Binary with no row | — | warning | `file-orphan` |

## Reports

Both files are written to `--out`. Neither contains record values or file
contents.

`report.json`:

```json
{
  "format": "salescompel-dry-run-report",
  "version": 1,
  "generatedAt": "2026-12-07T10:00:00Z",
  "salescompelVersion": "…",
  "tenant": "…",
  "inputs": [{"path": "backup_1.zip", "kind": "salesforce-export", "sha256": "…", "size": 123}],
  "verdict": "blocked",
  "counts": {
    "supported": 120, "storedNotEnforced": 14, "absent": 2,
    "inaccessible": 1, "unsupported": 3, "invalid": 0,
    "blocker": 6, "warning": 9, "info": 125
  },
  "items": [
    {
      "area": "metadata",
      "type": "ApexTrigger",
      "name": "AccountTrigger",
      "path": "triggers/AccountTrigger.trigger",
      "classification": "unsupported",
      "severity": "blocker",
      "code": "apex-not-run",
      "message": "Apex triggers are stored but never run.",
      "rows": null,
      "lines": null,
      "line": null,
      "column": null
    }
  ],
  "shareable": {"apex-not-run": 3, "formula-not-live": 7}
}
```

- `area` is `bundle`, `metadata`, `data` or `file`. `classification` is one
  of the five classes or `invalid`.
- `rows` is the row count for data items. `lines` holds up to five row
  numbers for `value-rejected`.
- Items are sorted by severity, then area, type and name, so two runs on the
  same input give the same file apart from `generatedAt`.
- `shareable` holds the counts per reason code, with no names, paths or
  tenant. This is what people paste into an issue to feed roadmap §5.

`report.md` has a headline verdict, the counts, then sections in this order:
**Blockers**, **Invalid input** (if any), **Warnings**, **Supported**
(collapsed into per-object and per-type counts), and **Share this summary**
(the `shareable` block as a fenced code block, with a line explaining what it
contains and what it doesn't). Each blocker says what happens after a load and
links to its reason code's section in `docs/migration/dry-run-codes.md`,
which this plan creates. The link is a GitHub URL on the commit the binary
was built from, or on `main` when the build has no commit (designer's call).
Plan 50 may move it to a docs site later.

## Read-only guarantee

- The whole run, including the metadata check, uses one database transaction
  opened `READ ONLY` and rolled back at the end. Postgres refuses any write
  inside it, so a bug can't change the tenant.
- The new check entry point on the Plan 35 engine runs validation only: no
  job row, no remainders, no catalog lock.
- A test runs a dry run on a populated test tenant and compares a checksum of
  every tenant table before and after.

## Code structure

| Package | Content |
| --- | --- |
| `internal/bundle` (new, pure) | Input detection; streaming readers for ZIPs and folders; path, size and encoding checks; CSV reader with RFC 4180 checks; manifest parse and hash checks. Produces an input set: objects with headers and a row iterator, file binaries by key, the metadata ZIP bytes, and validation items |
| `internal/dryrun` (new) | The metadata rule table; data and file classification; verdict; `report.json` and `report.md` writers |
| `internal/metadeploy` | A new exported `Check(ctx, tx, tenant, user, zip)` that runs the existing validation in check-only mode against a given transaction and returns the per-component result without creating a job |
| `internal/platform` | A store method that opens the read-only transaction, loads the catalog snapshot, calls `Check` and returns what `internal/dryrun` needs |
| `cmd/salescompel` | `import dry-run` flags, summary, exit codes |

The builder decides the internal types, function names and file split, within
the 500-line rule.

## Task 1: observation

Under `CLEAN_ROOM.md`, on the reference trial org when a session is
available:

- Run a Data Export ("Export Now"), with and without images, documents and
  attachments, and record the ZIP's file names, folder layout for binaries,
  CSV header style, encoding, line endings, null and boolean spelling, date
  and datetime format, and how a multi-part export is split.
- Run `sf data export bulk` and `sf data query --result-format csv` for a few
  objects and record the same CSV details.
- Retrieve a metadata ZIP containing an Apex class, an active and an inactive
  Flow, a formula field and a validation rule, if the trial edition allows
  them. Otherwise build those files from public documentation.

Anything not observed stays `documented` or `assumed` in the compatibility
record with a gap. This task never blocks the plan.

## Fixtures and acceptance

Fixtures live in `compat/fixtures/plan-44/`. Each fixture has the expected
verdict and the set of reason codes it must produce. A test fails if a code is
missing **or** an unexpected blocker appears.

| Fixture | Expected |
| --- | --- |
| `clean-export`: Accounts, Contacts and Opportunities with standard and custom fields, metadata creating the custom fields | ready |
| `apex`: metadata with an Apex class and trigger | blocked, `apex-not-run` |
| `flow-active` / `flow-inactive` | blocked `flow-inactive` / ready with warnings `flow-stored` |
| `formula`: formula field in the metadata and its column in the CSV | blocked `formula-not-live`, info `computed-value-dropped` |
| `validation-rule` | blocked `validation-rule-inactive` |
| `absent-object`: `Case.csv` with rows, and `Case.object` with an active validation rule | blocked `object-absent`, `validation-rule-inactive` |
| `package`: two components and a data column in namespace `acme` | blocked, one `package-not-run` |
| `login-hours`: a profile with `loginHours` | blocked `login-restriction-not-enforced` |
| `bad-values`: an invalid date and an unknown restricted picklist value | blocked `value-rejected` (not invalid) |
| `split-export`: `Account.csv` in two parts with the same header | ready, rows summed |
| `no-metadata`: the clean data without `--metadata` | ready with warnings, `metadata-missing` |
| `bundle-good` | ready |
| Malformed: Latin-1 CSV, unbalanced quote, short row, duplicate header, `../` entry, case-colliding entries, zip bomb, truncated ZIP, hash mismatch, unlisted file, manifest version 2, the same object in two parts with different headers, metadata with an invalid field type | invalid, with the matching code each time |
| `missing-binary`: attachment row without its file | blocked `file-missing` |

Go unit tests cover `internal/bundle` and `internal/dryrun` against these
fixtures without a database where possible. The read-only test and the
metadata check need the test database. A CI acceptance step runs the built
binary on every fixture against a provisioned tenant, checks the exit code,
the verdict and codes in `report.json`, and checks that the tenant is
unchanged. Acceptance runs in CI only.

## Documentation

- `docs/compat/plan-44-dry-run-report.md`: the observation, decisions, the
  classification table, the gaps.
- `docs/migration/bundle-format.md`: bundle version 1, written for Plan 47's
  builder.
- `docs/migration/dry-run.md`: how to run the command and read the report,
  including what the shareable block is for.
- `docs/migration/dry-run-codes.md`: one section per reason code, with an
  anchor named after the code, saying what it means and what would remove
  it. A test checks that every code the program can emit has a section.

## Left to the builder

- Internal types, names and file layout.
- How the CSV reader streams (a standard `encoding/csv` reader with strict
  settings is expected to be enough).
- The exact message text for each reason code, in the project's documentation
  style.
- Whether the Plan 35 snapshot is loaded once and shared between the metadata
  check and the data comparison.

## Designer's calls to check

- Exit codes 0, 2, 3 and 1.
- Report in English only, with reason codes for later localization.
- Missing metadata caps the verdict at **ready with warnings**.
- Unclassified stored types count as blockers.
- Security metadata SalesCompel doesn't enforce (sharing rules, roles) is a
  blocker, because users would see less than they did.
- Orphan references are left to Plan 45.
- Values SalesCompel can't hold are blockers (`value-rejected`), not invalid
  input; inactive picklist values are accepted.
- Unenforced sign-in restrictions on profiles are blockers.
- A managed package is one blocker per namespace; the org's own namespace
  comes from `--namespace` or `source.namespace`.
- Children of wholly stored objects are classified one by one, which needs a
  change to Plan 35's validation loop.
- Common declarative types get explicit warning rows; integration types are
  blockers; anything else is `type-not-reviewed`.
- Blocker links go to `docs/migration/dry-run-codes.md` on GitHub.
- ZIP limits: 100:1 compression ratio and 10 GB per entry by default.
- `SalesCompelFileSha256` links data rows to bundle binaries.

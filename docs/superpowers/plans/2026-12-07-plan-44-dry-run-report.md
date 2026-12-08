# Plan 44 — Dry-run Report Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `salescompel import dry-run` reads a Salesforce backup ZIP, a CSV
folder or a SalesCompel bundle (plus optional metadata), checks it against a
tenant without writing anything, and writes `report.json` and `report.md`
classifying every item.

**Architecture:**
- **`internal/bundle`** (new, pure, no database) detects the input kind,
  walks ZIPs and folders safely, streams strict CSV, and verifies a bundle
  manifest. It produces an `Input` plus validation problems.
- **`internal/metadeploy`** gains `Engine.Check`: Plan 35's validation run
  against a caller's transaction, with no job row, reporting every component
  (including children of wholly stored objects and the stored elements of
  profiles and permission sets).
- **`internal/dryrun`** (new) holds the metadata rule table, the data and
  file classification, the verdict, and the two report writers.
- **`internal/platform`** opens one `READ ONLY` transaction, loads the
  catalog, calls `Check`, and hands `internal/dryrun` what it needs.
- **`cmd/salescompel`** adds `import dry-run` with flags, summary and exit
  codes.

**Tech Stack:** Go 1.25, PostgreSQL 17, pgx v5, standard library
`archive/zip`, `encoding/csv`, `encoding/json`, `crypto/sha256` (no new Go
module). The acceptance step is TypeScript in `compat/clients/node`.

**Spec:** [Plan 44 design](../specs/2026-12-07-plan-44-dry-run-report-design.md).
Approved by the maintainer on 2026-12-07; its "Designer's calls to check"
are binding. Issue #34.

## Global Constraints

- **Clean room:** never read Salesforce CLI, Data Loader, plugin or SDR source
  (CLEAN_ROOM.md). Export formats come from Task 1 observation and public docs.
- **No identifiers:** no org id, instance host, username, session or token in
  any committed file. Fixtures are synthetic.
- **Read-only:** the dry run never writes to the target database. No job
  rows, no remainders, no catalog lock.
- **No record values** in `report.json`, `report.md` or stdout. Row numbers
  and counts only.
- **Exit codes:** 0 ready or ready with warnings, 2 blocked, 3 invalid,
  1 could not run.
- **Format strings, exact:** report `"format": "salescompel-dry-run-report"`,
  `"version": 1`; manifest `"format": "salescompel-bundle"`, `"version": 1`.
- **Classifications, exact JSON values:** `supported`, `storedNotEnforced`,
  `absent`, `inaccessible`, `unsupported`, `invalid`. Severities: `blocker`,
  `warning`, `info`. Verdicts: `ready`, `readyWithWarnings`, `blocked`,
  `invalid`.
- **Limits:** metadata ZIP keeps `mdapi.DefaultLimits` (39 MB / 400 MB /
  10,000 files). Data entries: compression ratio over 100:1 or uncompressed
  size over 10 GB (`--max-entry-size` raises it) is `size-limit`.
- **Default `--out`:** `./dry-run-report`. Existing `report.json` there
  without `--force` is exit 1.
- **File size:** no source file over 500 lines (`sh scripts/check-file-size.sh`).
- **Commits:** `git commit -s`, message carries `Refs #34`.
- **Local checks per task:** focused `go test -p 1` for touched packages,
  `go vet ./...`, `gofmt -l .`; for Task 12, the Node type check; file size
  and DCO. Acceptance and the full Go suite run in CI only. Database tests
  use the `sc-p44-pg` container on 55444 (see memory "Local test database").
- **Work location:** commits on local `main`; when every task and the final
  review are done, push as branch `plan-44-dry-run-report`.

## Review Focus

1. **Salesforce CSV shapes:** CRLF line endings, quoted fields holding
   newlines and commas, a UTF-8 BOM. Row numbers count records, not lines
   (test in Task 3).
2. **Header case:** Data Loader writes `ID`, `NAME`; headers match field API
   names case-insensitively (test in Task 7).
3. **Empty input:** a ZIP or folder with no CSV, no metadata and no manifest
   is `invalid` with `input-empty`, never `ready` (test in Task 2).
4. **Values leaking:** a sentinel value in a CSV cell, a file binary and a
   metadata description never appears in `report.json`, `report.md` or
   stdout (test in Task 8).
5. **Metadata ZIP under a folder:** `unpackaged/package.xml` (what retrieve
   writes) classifies the same as a root `package.xml` (test in Task 5).

---

### Task 1: Observation and records skeleton

**Files:**
- Create: `docs/compat/plan-44-dry-run-report.md`
- Create: `openspec/changes/plan-44-dry-run-report/proposal.md`,
  `openspec/changes/plan-44-dry-run-report/tasks.md`,
  `openspec/changes/plan-44-dry-run-report/specs/migration/spec.md`
  (follow `openspec/changes/plan-35-metadata-subset/` for shape)

**Interfaces:**
- Produces: the observed export layout that Tasks 2, 3 and 7 rely on. If
  unobserved, the assumed layout below stands and is listed as a gap.

Assumed layout until observed: Data Export ZIPs named `WE_<org>_<n>.ZIP`
with `<Object>.csv` at the root, UTF-8, CRLF, header = field API names,
empty cell = null, booleans `true`/`false`, dates `YYYY-MM-DD`, datetimes
`YYYY-MM-DDTHH:MM:SS.000Z`; binaries in `Attachments/<Id>` and
`ContentVersion/<Id>` folders; `sf data export bulk` CSVs have the same
header style; Data Loader uppercases headers.

- [ ] **Step 1:** Review Salesforce release notes since Plan 35 for Data
  Export, Bulk API CSV and Metadata API format changes. Record findings.
- [ ] **Step 2:** On the reference trial org (memory "Reference trial org"),
  try Data Export "Export Now" with and without binaries; run
  `sf data export bulk` and `sf data query --result-format csv` on Account
  and Contact; retrieve a metadata ZIP with an Apex class, active and
  inactive Flow, a formula field and a validation rule if the edition allows.
  Record file names, layout, header style, encoding, line endings, null,
  boolean, date and datetime spelling, multi-part splitting. Redact ids.
  Anything not seen is `documented`/`assumed` with a gap `G44-NN`. This step
  never blocks the plan.
- [ ] **Step 3:** Write the compat record with sections Summary,
  Observation, Decisions (D44-01… copying the spec's designer's calls),
  Gaps, Classification table (copied from the spec, to be finalized in
  Task 13), Acceptance evidence (placeholder). Write the OpenSpec proposal
  (Why / What Changes / Impact) and tasks list.
- [ ] **Step 4:** Commit: `docs(compat): Plan 44 observation and records skeleton`.

---

### Task 2: `internal/bundle` — input detection and safe entry walking

**Files:**
- Create: `internal/bundle/input.go`, `internal/bundle/entries.go`,
  `internal/bundle/problems.go`
- Test: `internal/bundle/input_test.go`, `internal/bundle/entries_test.go`

**Interfaces:**
- Produces:

```go
type Kind string
const (
    KindBundle  Kind = "bundle"
    KindExport  Kind = "salesforce-export"
    KindCSV     Kind = "csv-folder"
)
type Problem struct {
    Code    string // stable reason code
    Path    string // entry path relative to its input
    Message string // English, no record values
    Rows    []int  // up to five 1-based record numbers, when relevant
}
type Entry struct {
    Input string // the input path given on the command line
    Path  string // slash-separated, relative
    Size  int64  // uncompressed
    Open  func() (io.ReadCloser, error)
}
type Limits struct{ MaxEntry int64; MaxRatio int64 } // defaults 10<<30, 100
var DefaultLimits = Limits{MaxEntry: 10 << 30, MaxRatio: 100}
type SourceInfo struct{ Path string; Kind Kind; SHA256 string; Size int64 } // SHA256/Size of the file; folders: empty/0
type Input struct {
    Kind     Kind
    Sources  []SourceInfo
    Objects  map[string]*ObjectFile // key: object API name as written in the file name
    Binaries map[string]Entry       // export: "<folder>/<Id>"; bundle: "<sha256>"
    Metadata []byte                 // bundle metadata/ re-zipped, or nil
    Manifest *Manifest              // bundle only (Task 4)
    Extra    []Entry                // entries no rule claims
    Problems []Problem
}
type ObjectFile struct {
    Name  string
    Parts []Entry
}
func Open(paths []string, lim Limits) (*Input, error)
```

`Open` returns an error only for things that stop the command (path does not
exist, unreadable). Every input defect becomes a `Problem`.

- [ ] **Step 1: Write failing tests** (`input_test.go`, `entries_test.go`),
  building ZIPs and folders in `t.TempDir()`:
  - `TestOpenDetectsKinds`: folder with `manifest.json` → `KindBundle`; ZIP
    with root `Account.csv` → `KindExport`; folder of CSVs → `KindCSV`.
  - `TestOpenRefusesBundleMix`: bundle plus a CSV folder → error
    `"a bundle can't be combined with other inputs"`.
  - `TestUnsafePaths`: entries `../x.csv`, `/abs.csv`, `a\\b.csv`, `C:x.csv`,
    a NUL in the name, and a symlink in a folder each give `path-unsafe`.
  - `TestCaseCollision`: `Account.csv` and `account.csv` → `path-duplicate`.
  - `TestRatioAndSize`: an entry of 2 MB of zeros (ratio > 100) →
    `size-limit`; `Limits{MaxEntry: 10}` with an 11-byte entry → `size-limit`.
  - `TestCorruptZip`: a ZIP truncated by 10 bytes → `archive-corrupt`.
  - `TestInputEmpty`: a ZIP with only `readme.txt` → `input-empty`, and the
    entry is in `Extra`.
  - `TestMultiPartMerge`: two ZIPs each with `Account.csv` → one
    `ObjectFile` with two `Parts`, in command-line order.
  - `TestBinariesByFolder`: `Attachments/00P000000000001` and
    `ContentVersion/068000000000001` land in `Binaries` under those keys.
- [ ] **Step 2:** Run `go test ./internal/bundle/ -run 'TestOpen|TestUnsafe|TestCase|TestRatio|TestCorrupt|TestInputEmpty|TestMultiPart|TestBinaries' -v`. Expected: FAIL (package does not compile).
- [ ] **Step 3:** Implement `Open`. Use `zip.OpenReader`; reject an entry when
  `UncompressedSize64 > MaxEntry` or `UncompressedSize64 > MaxRatio*max(CompressedSize64,1)`;
  wrap `Open` readers with a counting reader that also stops at `MaxEntry`
  (declared sizes can lie). CRC errors surface on read; Task 3's reader and
  Task 4's hashing turn read errors into `archive-corrupt`. Folders: walk with
  `filepath.WalkDir`, `Lstat` to catch symlinks. Object name = file base
  without `.csv` for root-level `*.csv` (export, CSV folder) or `data/*.csv`
  (bundle). Bundle `metadata/**` is re-zipped in memory into `Metadata`.
- [ ] **Step 4:** Run the same tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(bundle): detect inputs and walk entries safely`.

---

### Task 3: `internal/bundle` — strict streaming CSV

**Files:**
- Create: `internal/bundle/csv.go`
- Test: `internal/bundle/csv_test.go`

**Interfaces:**
- Consumes: `ObjectFile`, `Entry`, `Problem` (Task 2).
- Produces:

```go
// Header reads the first part's header. Parts must share it exactly
// (case-insensitive); otherwise object-split-mismatch.
func (o *ObjectFile) Header() ([]string, []Problem)
// Rows streams every record of every part. n is the 1-based record number
// across parts. fn returning an error stops the scan and Rows returns it.
func (o *ObjectFile) Rows(fn func(n int, rec []string) error) ([]Problem, error)
```

- [ ] **Step 1: Write failing tests:**
  - `TestCSVSalesforceShapes`: BOM + CRLF + a quoted field with `"a\r\nb, c"`
    → header without BOM, 2 records, record 2's field equals `a\r\nb, c`
    (record numbers count records, Review Focus 1).
  - `TestCSVLatin1`: bytes `0xE9` in a cell → `encoding-not-utf8`, `Rows`
    holds record number 1.
  - `TestCSVNul`: a NUL byte → `encoding-not-utf8`.
  - `TestCSVMalformed`: unbalanced quote, a short row, duplicate header
    `Name,NAME`, empty header → `csv-malformed` each, with the record number
    where it applies.
  - `TestCSVSplitMismatch`: two parts with headers `Id,Name` and `Id,Phone`
    → `object-split-mismatch`.
  - `TestCSVCorruptPart`: a part whose reader returns a CRC error →
    `archive-corrupt`.
- [ ] **Step 2:** Run `go test ./internal/bundle/ -run TestCSV -v`. Expected: FAIL.
- [ ] **Step 3:** Implement with `encoding/csv.Reader` (`FieldsPerRecord = 0`,
  `LazyQuotes = false`, `ReuseRecord = true`) over a reader that drops a
  leading BOM and checks `utf8.Valid` and NUL per record. After the first
  structural problem in a part, stop scanning that part (one problem per
  file, not one per row).
- [ ] **Step 4:** Run the same tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(bundle): strict streaming CSV reader`.

---

### Task 4: `internal/bundle` — bundle manifest v1

**Files:**
- Create: `internal/bundle/manifest.go`
- Test: `internal/bundle/manifest_test.go`

**Interfaces:**
- Consumes: Task 2's walker.
- Produces:

```go
type Manifest struct {
    Format    string         `json:"format"`
    Version   int            `json:"version"`
    CreatedAt string         `json:"createdAt"`
    Source    ManifestSource `json:"source"`
    Files     []ManifestFile `json:"files"`
    Inaccessible []InaccessibleEntry `json:"inaccessible"`
}
type ManifestSource struct{ Kind, APIVersion, Edition, Namespace string } // json: kind, apiVersion, edition, namespace
type ManifestFile struct{ Path, SHA256 string; Size int64 }               // json: path, sha256, size
type InaccessibleEntry struct{ Object, Field, Reason string }             // json: object, field, reason
const ManifestVersion = 1
```

`Open` fills `Input.Manifest` and appends problems for bundles.

- [ ] **Step 1: Write failing tests:**
  - `TestManifestGood`: a bundle with matching hashes → no problems,
    `Manifest.Source.Namespace` read.
  - `TestManifestProblems`: one sub-test each: invalid JSON or wrong
    `format` → `manifest-invalid`; `version: 2` → `manifest-invalid` with
    message containing `"reads bundle version 1"`; a byte flipped →
    `hash-mismatch`; wrong size → `hash-mismatch`; listed file absent →
    `file-missing`; file under `data/` not listed → `file-unlisted`.
  - `TestManifestUnknownFolder`: top-level `extra/` → problem code
    `folder-unknown` (a warning in Task 8, not invalid).
  - `TestManifestUnknownKeys`: an extra JSON key is ignored.
- [ ] **Step 2:** Run `go test ./internal/bundle/ -run TestManifest -v`. Expected: FAIL.
- [ ] **Step 3:** Implement: decode with `encoding/json` (unknown keys
  allowed); hash every entry under `metadata/`, `data/`, `files/` while
  streaming; compare with the list.
- [ ] **Step 4:** Run the same tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(bundle): read and verify bundle manifest v1`.

---

### Task 5: `metadeploy.Engine.Check`

**Files:**
- Create: `internal/metadeploy/check.go`
- Modify: `internal/metadeploy/validate.go` (split into a transaction-taking
  core), `internal/metadeploy/profiles.go` and `permsets.go` (return stored
  element names)
- Test: `internal/metadeploy/check_test.go` (database)

**Interfaces:**
- Produces:

```go
type Outcome string
const (OutcomeApplied Outcome = "applied"; OutcomeStored Outcome = "stored"; OutcomeFailed Outcome = "failed")
type Checked struct {
    Component      mdapi.Component
    Outcome        Outcome
    Messages       []mdapi.DeployMessage
    StoredElements []string // Profile/PermissionSet: top-level element names kept in the remainder, sorted, unique
}
type CheckResult struct {
    ErrorMessage string    // package-level failure (invalid ZIP, no package.xml)
    Components   []Checked // every component, children of wholly stored objects included
}
// Check validates zip against tenant inside tx (which the caller opened,
// read-only). It writes nothing and creates no job.
func (e *Engine) Check(ctx context.Context, tx pgx.Tx, tenant, user string, zip []byte) (CheckResult, error)
```

- [ ] **Step 1: Write failing tests** (pattern: `deploy_dry_run_test.go`):
  - `TestCheckOutcomes`: a ZIP with a custom object + text field (applied),
    an ApexClass (stored), and a field `<type>NotARealType</type>` (failed,
    message `Error parsing file: 'NotARealType' is not a valid value for the enum 'FieldType'`).
  - `TestCheckWholeChildren`: `objects/Case.object` with a `<validationRules>`
    child `<active>true</active>` and a formula field → `Checked` entries
    for `Case` (stored) **and** for `Case.Rule` (ValidationRule, stored) and
    the field (CustomField, stored), each with `Component.Node` set.
  - `TestCheckProfileStoredElements`: a profile with `objectPermissions`
    (applied) plus `loginHours` and `loginIpRanges` → `StoredElements ==
    ["loginHours","loginIpRanges"]`.
  - `TestCheckUnpackagedFolder`: the same ZIP with everything under
    `unpackaged/` → identical `Components` (Review Focus 5).
  - `TestCheckWritesNothing`: run inside `pgx.TxOptions{AccessMode: pgx.ReadOnly}`;
    no error (any write would fail), and `sc_setup.metadata_jobs` count is
    unchanged.
  - `TestDeployUnchanged`: existing deploy tests still pass (no new messages
    for whole children in a real deploy result).
- [ ] **Step 2:** Run `go test -p 1 ./internal/metadeploy/ -run 'TestCheck' -v`. Expected: FAIL.
- [ ] **Step 3:** Move the body of `validate`'s transaction into
  `func (e *Engine) validateTx(ctx context.Context, tx pgx.Tx, j job, a *mdapi.Archive, cs []mdapi.Component, d *mdapi.DeployDetails, seen func(Checked)) ([]operation, error)`.
  `validate` opens its transaction as today and passes `seen == nil`.
  Skip the `metadata_jobs` state update when `j.id == ""`. When
  `s.whole[c.Parent]` and `seen != nil`, call `seen` with
  `OutcomeStored` instead of returning silently. Outcome: failed if any
  message has `Success == false`; stored if any message has
  `ProblemType == "Info"`; otherwise applied. `permissionComponent` returns
  the names of top-level elements it kept; the stored text message is
  unchanged. `Check` reads the ZIP with `mdapi.ReadZip`, filters by the
  manifest and sorts exactly as `deploy` does (extract that into a shared
  helper), then calls `validateTx`.
- [ ] **Step 4:** Run `go test -p 1 ./internal/metadeploy/ -v`. Expected: PASS (all existing tests too).
- [ ] **Step 5:** Commit: `feat(metadeploy): read-only Check reporting every component`.

---

### Task 6: `internal/dryrun` — item model, codes and metadata rules

**Files:**
- Create: `internal/dryrun/item.go`, `internal/dryrun/codes.go`,
  `internal/dryrun/rules.go`, `internal/dryrun/metadata.go`
- Test: `internal/dryrun/rules_test.go`, `internal/dryrun/metadata_test.go`

**Interfaces:**
- Consumes: `metadeploy.CheckResult`, `metadeploy.Checked` (Task 5);
  `mdapi.Node.Child`, `Node.Value` (`internal/mdapi/tree.go`).
- Produces:

```go
type Class string    // "supported","storedNotEnforced","absent","inaccessible","unsupported","invalid"
type Severity string // "blocker","warning","info"
type Item struct {
    Area           string   `json:"area"` // bundle, metadata, data, file
    Type           string   `json:"type"`
    Name           string   `json:"name"`
    Path           string   `json:"path"`
    Classification Class    `json:"classification"`
    Severity       Severity `json:"severity"`
    Code           string   `json:"code"`
    Message        string   `json:"message"`
    Rows           *int     `json:"rows"`
    Lines          []int    `json:"lines"`
    Line           *int     `json:"line"`
    Column         *int     `json:"column"`
}
// Codes lists every reason code the program can emit with its English message.
var Codes map[string]string
// KnownTypes is the reviewed metadata type list; anything else is type-not-reviewed.
var KnownTypes []string
type MetadataView struct {
    Items     []Item
    Objects   map[string]FieldSet // objects the metadata would create or that exist only as stored; key lower-case
    Computed  map[string]bool     // "object.field" lower-case: formula, Summary, other stored types
    Package   map[string]bool     // namespaces seen
}
type FieldSet map[string]FieldDef // key: lower-case field name
type FieldDef struct{ Type string; Length, Precision, Scale int; Values []string; Inactive []string; Restricted bool; Stored bool }
func ClassifyMetadata(r metadeploy.CheckResult, namespace string, hasData func(object string) bool) MetadataView
```

- [ ] **Step 1: Write failing tests:**
  - `TestRuleRows` is table-driven over the spec's metadata table: for each
    row, a `Checked` built from a small XML node gives the expected class,
    severity and code (Flow active/inactive via `<status>`, ValidationRule
    via `<active>`, WorkflowRule with one active `<rules>`, formula field via
    `<formula>`, Summary type, `__mdt` object, Case with and without data,
    `loginHours` → `login-restriction-not-enforced`, `tabSettings` →
    `permission-stored`, `RemoteSiteSetting` → `integration-not-run`,
    `AccountSettings` → `settings-stored`, unknown `FooBar` →
    `type-not-reviewed` blocker).
  - `TestPackageOncePerNamespace`: three components `acme__X__c`,
    `acme__Y__c`, `acme__Z` with namespace `""` → one `package-not-run`
    blocker naming `acme` and `Rows == 3` (component count); with namespace
    `"acme"` → no package item.
  - `TestFailedIsInvalid`: an `OutcomeFailed` with line 4 column 9 → class
    `invalid`, code `metadata-invalid`, `Line == 4`, `Column == 9`, message
    is the Plan 35 text.
  - `TestKnownTypesCovered`: every `KnownTypes` entry has a rule and a
    fixture directory under `compat/fixtures/plan-44/types/<Type>/`.
  - `TestEveryCodeHasMessageAndDoc`: every key in `Codes` has a non-empty
    message and a `## <code>` heading in `docs/migration/dry-run-codes.md`
    (the doc is created in Task 13; this test is written now and expected to
    fail until then; mark it `t.Skip` until Task 13 removes the skip).
- [ ] **Step 2:** Run `go test ./internal/dryrun/ -v`. Expected: FAIL.
- [ ] **Step 3:** Implement. `rules.go` holds the table as data:
  `[]rule{Type string; When func(*mdapi.Node) bool; Class; Severity; Code}`,
  first match wins. A component named `<ns>__…` where `<ns>` is not the
  org's namespace is grouped into `package-not-run` before the table runs.
  `FieldDef` is read from the field node: `type`, `length`, `precision`,
  `scale`, `valueSet/valueSetDefinition/value/fullName` with `isActive`,
  `valueSet/restricted`. `KnownTypes` = every type in the table plus the
  Task 1 retrieve's types. Create one minimal fixture per known type under
  `compat/fixtures/plan-44/types/<Type>/` (a metadata ZIP folder with
  `package.xml` and the component) and an `expected.json`
  `{"code": "...", "severity": "..."}`.
- [ ] **Step 4:** Run the same tests. Expected: PASS (codes test skipped).
- [ ] **Step 5:** Commit: `feat(dryrun): metadata classification rules`.

---

### Task 7: `internal/dryrun` — data and file classification

**Files:**
- Create: `internal/dryrun/data.go`, `internal/dryrun/values.go`,
  `internal/dryrun/files.go`
- Test: `internal/dryrun/data_test.go`, `internal/dryrun/values_test.go`,
  `internal/dryrun/files_test.go`

**Interfaces:**
- Consumes: `bundle.Input`, `ObjectFile.Header/Rows` (Tasks 2–3);
  `metadata.Snapshot` (`internal/metadata/model.go`); `MetadataView` (Task 6).
- Produces:

```go
// Target merges the tenant catalog with what the metadata would add.
type Target struct{ Catalog metadata.Snapshot; Meta MetadataView }
func ClassifyData(in *bundle.Input, t Target, metadataGiven bool) []Item
func ClassifyFiles(in *bundle.Input) []Item
```

System fields (always `supported`/`info`/`system-field`): `Id`,
`CreatedDate`, `CreatedById`, `LastModifiedDate`, `LastModifiedById`,
`SystemModstamp`, `IsDeleted`, `LastViewedDate`, `LastReferencedDate`,
`OwnerId`.

- [ ] **Step 1: Write failing tests** with an in-memory snapshot holding
  Account (Name text 255, Rating picklist restricted Hot/Warm/Cold,
  AnnualRevenue currency 18,2, Founded__c date):
  - `TestHeaderCaseInsensitive`: header `ID,NAME,RATING` maps to fields
    (Review Focus 2); one `supported` info item for Account with `Rows`.
  - `TestObjectAbsent`: `Case.csv` with 2 rows → `object-absent` blocker;
    with 0 rows → `object-absent-empty` info.
  - `TestObjectCreatedByMetadata`: `Thing__c.csv` absent from the catalog but
    in `Meta.Objects` → supported.
  - `TestFieldAbsent`: column `Unknown__c` → `field-absent` blocker.
  - `TestComputedColumn`: column of a `Meta.Computed` field →
    `computed-value-dropped` info (not a blocker).
  - `TestFieldNotExported`: metadata defines `Account.Secret__c`, CSV lacks
    it → `field-not-exported` warning.
  - `TestValueRejected`: `Founded__c` value `2026-13-40` in records 3 and 7,
    `Rating` value `Lukewarm` in record 5, Name of 256 chars → one
    `value-rejected` blocker per field with `Lines` `[3,7]`, `[5]`, `[n]`.
  - `TestInactivePicklistAccepted`: value listed in `Inactive` → no item.
  - `TestUnrestrictedPicklist`: unknown value on an unrestricted picklist →
    `value-unlisted` info.
  - `TestPackageColumnsInfo`: column `acme__Score__c` when `Meta.Package`
    has `acme` → `package-column` info.
  - `TestManifestInaccessible`: a bundle `Inaccessible` entry →
    `extractor-inaccessible` warning.
  - `TestFileMissing` / `TestFileOrphan`: Attachment row whose `Id` has no
    `Attachments/<Id>` binary → `file-missing` blocker; binary with no row →
    `file-orphan` warning; bundle rows matched by `SalesCompelFileSha256`.
- [ ] **Step 2:** Run `go test ./internal/dryrun/ -run 'TestHeader|TestObject|TestField|TestComputed|TestValue|TestInactive|TestUnrestricted|TestPackage|TestManifest|TestFile' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement. Value checks by field kind: Id (15 or 18
  alphanumerics), boolean (`true`/`false`, case-insensitive, also `1`/`0`),
  integer, decimal within precision and scale, date `2006-01-02`, datetime
  RFC 3339 with optional milliseconds, picklist membership, text length.
  Empty cell is null and always passes. Keep at most five record numbers per
  field and a count.
- [ ] **Step 4:** Run the same tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(dryrun): classify data columns, values and files`.

---

### Task 8: `internal/dryrun` — verdict and report writers

**Files:**
- Create: `internal/dryrun/report.go`, `internal/dryrun/markdown.go`
- Test: `internal/dryrun/report_test.go`

**Interfaces:**
- Consumes: `Item` (Task 6), `bundle.Input`, `bundle.Problem`.
- Produces:

```go
type Report struct {
    Format             string             `json:"format"`  // "salescompel-dry-run-report"
    Version            int                `json:"version"` // 1
    GeneratedAt        string             `json:"generatedAt"`
    SalesCompelVersion string             `json:"salescompelVersion"`
    Tenant             string             `json:"tenant"`
    Inputs             []bundle.SourceInfo `json:"inputs"`
    Verdict            string             `json:"verdict"`
    Counts             map[string]int     `json:"counts"`
    Items              []Item             `json:"items"`
    Shareable          map[string]int     `json:"shareable"`
}
func ProblemItems(ps []bundle.Problem) []Item // invalid, except folder-unknown → warning
func Build(items []Item, meta Meta) Report
type Meta struct{ Now time.Time; Version, Commit, Tenant string; Inputs []bundle.SourceInfo; MetadataGiven bool }
func (r Report) WriteJSON(w io.Writer) error
func (r Report) WriteMarkdown(w io.Writer, commit string) error
func (r Report) ExitCode() int // 0, 2, 3
```

- [ ] **Step 1: Write failing tests:**
  - `TestVerdict`: invalid item → `invalid`/3; blocker → `blocked`/2;
    warning → `readyWithWarnings`/0; only info → `ready`/0.
  - `TestMetadataMissingCapsVerdict`: `MetadataGiven == false`, only info
    items → a `metadata-missing` warning is added, verdict
    `readyWithWarnings`.
  - `TestDeterministic`: the same items shuffled give byte-identical JSON
    apart from `generatedAt`; order is severity (blocker, warning, info,
    with invalid first), then area, type, name.
  - `TestShareable`: counts per code for blockers and warnings only; no
    names, paths or tenant in the `shareable` object.
  - `TestMarkdownSections`: headings in order `Blockers`, `Invalid input`
    (only when present), `Warnings`, `Supported`, `Share this summary`;
    each blocker line links
    `https://github.com/occupysaas/salescompel/blob/<commit>/docs/migration/dry-run-codes.md#<code>`,
    with `main` when commit is empty.
  - `TestNoValuesLeak` (Review Focus 4): run Tasks 2–8 end to end (no
    database; a fixed snapshot) on a fixture with the sentinel
    `SENTINEL-7f3a` in a CSV cell, a binary and a metadata `<description>`;
    neither output contains it.
- [ ] **Step 2:** Run `go test ./internal/dryrun/ -run 'TestVerdict|TestMetadataMissing|TestDeterministic|TestShareable|TestMarkdown|TestNoValues' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement. Counts keys: the six classes (as JSON values)
  plus the three severities. Markdown: verdict headline, counts table, the
  sections; `Supported` collapses to one line per object or metadata type
  with counts.
- [ ] **Step 4:** Run the same tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(dryrun): verdict and report writers`.

---

### Task 9: Platform read-only run

**Files:**
- Create: `internal/platform/dry_run.go`
- Test: `internal/platform/dry_run_test.go` (database)

**Interfaces:**
- Consumes: `bundle.Open`, `metadeploy.Engine.Check`, `dryrun.*`.
- Produces:

```go
type DryRunOptions struct {
    Tenant    string
    Inputs    []string
    Metadata  string // path or ""
    Namespace string
    Limits    bundle.Limits
    Version, Commit string
    Now       time.Time
}
func (s *Store) DryRun(ctx context.Context, o DryRunOptions) (dryrun.Report, error)
```

Errors only for exit-1 cases: unknown tenant (`"unknown tenant"`), database
failure, unreadable input, `--metadata` with a bundle
(`"a bundle carries its own metadata; drop --metadata"`).

- [ ] **Step 1: Write failing tests:**
  - `TestDryRunReadOnly`: provision a tenant with a few accounts and a stored
    component; checksum every tenant table (`select md5(string_agg(t::text, '' order by t::text)) from <table> t` for each table in
    `sc_setup`, `sc_data` and `public` with a `tenant_id` column); run
    `DryRun` on the `clean-export` and `apex` fixtures; checksums unchanged.
  - `TestDryRunUnknownTenant` → error `"unknown tenant"`.
  - `TestDryRunMetadataWithBundle` → the error above.
  - `TestDryRunCustomFieldFromMetadata`: data column `Founded__c` that only
    the metadata creates → supported.
- [ ] **Step 2:** Run `go test -p 1 ./internal/platform/ -run TestDryRun -v`. Expected: FAIL.
- [ ] **Step 3:** Implement: `bundle.Open`; begin
  `pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}`;
  set `salescompel.tenant_id`; check the tenant exists; `metadata.LoadSnapshot`;
  `(&metadeploy.Engine{Pool: s.pool}).Check` with user `""` when metadata
  exists; `dryrun.ClassifyMetadata`, `ClassifyData`, `ClassifyFiles`,
  `ProblemItems`, `Build`; roll back.
- [ ] **Step 4:** Run the same tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(platform): read-only dry run`.

---

### Task 10: `salescompel import dry-run`

**Files:**
- Create: `cmd/salescompel/import.go`
- Modify: `cmd/salescompel/main.go` (dispatch `import`; exit code from the
  command instead of always 1)
- Test: `cmd/salescompel/import_test.go`

**Interfaces:**
- Consumes: `Store.DryRun` (Task 9), `Report.WriteJSON/WriteMarkdown/ExitCode`.
- Produces: `func importCommand(ctx context.Context, s *platform.Store, args []string, out io.Writer) (int, error)`.

Flags: `--tenant` (required), `--metadata`, `--out` (default
`./dry-run-report`), `--force`, `--namespace`, `--max-entry-size` (bytes,
default 10737418240). Positional args: inputs (at least one). Version and
commit come from `runtime/debug.ReadBuildInfo` (`vcs.revision`).

Summary on stdout, exact shape:

```text
Verdict: blocked
Blockers 6 · Warnings 9 · Info 125 · Invalid 0
Top blockers:
  apex-not-run (3)
  formula-not-live (2)
Report: dry-run-report/report.md
        dry-run-report/report.json
```

(Top blockers: up to five codes by count, then code name.)

- [ ] **Step 1: Write failing tests** (using a fake that returns a canned
  `Report`, so no database):
  - `TestImportUsage`: no inputs, or no `--tenant` → exit 1 and usage text
    `usage: salescompel import dry-run --tenant <tenant> [--metadata <zip>] [--out <dir>] [--force] [--namespace <ns>] <input>...`.
  - `TestImportRefusesOverwrite`: `--out` holding `report.json` → exit 1,
    the file untouched; with `--force` → overwritten.
  - `TestImportExitCodes`: canned reports for each verdict → 0, 0, 2, 3.
  - `TestImportSummary`: stdout equals the shape above for a canned report.
- [ ] **Step 2:** Run `go test ./cmd/salescompel/ -run TestImport -v`. Expected: FAIL.
- [ ] **Step 3:** Implement; inject `DryRun` behind a small function type so
  the test can fake it. Write both files to a temp name in `--out` then
  rename.
- [ ] **Step 4:** Run the same tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(cmd): import dry-run command`.

---

### Task 11: Fixtures and the fixture suite

**Files:**
- Create: `compat/fixtures/plan-44/<fixture>/` for each fixture below, each
  with `inputs/`, optional `metadata/` (unzipped), `args.json`
  (`{"namespace": "", "zipInputs": true}`) and `expected.json`
  (`{"verdict": "...", "codes": ["..."], "exit": 2}`)
- Create: `internal/dryrun/fixtures_test.go` (database-free, fixed snapshot
  of the seeded standard objects loaded from
  `internal/dryrun/testdata/snapshot.json`)
- Create: `internal/platform/dry_run_fixtures_test.go` (database, real
  tenant)

**Fixtures:** `clean-export`, `apex`, `flow-active`, `flow-inactive`,
`formula`, `validation-rule`, `absent-object` (Case CSV + Case.object with an
active validation rule), `no-metadata`, `bundle-good`, `package`,
`login-hours`, `bad-values`, `split-export`, `missing-binary`, and malformed:
`latin1`, `unbalanced-quote`, `short-row`, `duplicate-header`, `dotdot`,
`case-collision`, `zip-bomb`, `truncated-zip`, `hash-mismatch`,
`unlisted-file`, `manifest-v2`, `split-mismatch`, `bad-field-type`,
`empty-input`. Expected values are the spec's fixture table; malformed ones
are `invalid` with their code. Archives that must be malformed
(`zip-bomb`, `truncated-zip`, `dotdot`, `case-collision`) are committed as
small `.zip` files; others are zipped by the test at run time when
`zipInputs` is true.

- [ ] **Step 1:** Write `TestFixtures` in both files: for each fixture
  folder, run the pipeline (Task 8's end-to-end helper, or `Store.DryRun`),
  assert the verdict and exit code, assert every expected code is present,
  and assert **no blocker or invalid code outside the expected set**.
- [ ] **Step 2:** Run `go test ./internal/dryrun/ -run TestFixtures -v` and
  `go test -p 1 ./internal/platform/ -run TestFixtures -v`. Expected: FAIL
  (fixtures missing).
- [ ] **Step 3:** Create the fixtures; fix any classification bug they expose
  in the owning package (list each fix in the commit message).
- [ ] **Step 4:** Run both commands. Expected: PASS.
- [ ] **Step 5:** Commit: `test(dryrun): blocker and malformed-input fixtures`.

---

### Task 12: Acceptance step

**Files:**
- Create: `compat/clients/node/src/candidate-dry-run.ts`
- Modify: `compat/clients/node/src/candidate-acceptance-contract.ts`
  (register steps), `compat/clients/node/src/candidate-oauth-worker.ts`
  (call `dryRunFlows` next to `metadataFlows`)

**Interfaces:**
- Consumes: `GateContext` (`c.binary`, `c.env`, `c.tenants.first`,
  `c.processes`), `runCommand` (as in
  `candidate-oauth-worker-provision.ts:58`, but **without** requiring exit 0).
- Produces: `export const dryRunSteps = ["import/dry-run-fixtures", "import/dry-run-read-only"]`
  and `export async function dryRunFlows(c: GateContext, o: Options)`.

- [ ] **Step 1:** Implement `dryRunFlows`: for each fixture in
  `compat/fixtures/plan-44/` (excluding `types/`), zip inputs where
  `args.json` says so (into the run's temp folder), run
  `salescompel import dry-run --tenant <first> --out <tmp> [--metadata] [--namespace] <inputs>`,
  check the exit code and that `report.json` has the expected verdict and
  codes and no unexpected blocker → `o.passed("dry-run-fixtures", "import")`.
  Before and after, query the tenant's row counts for Account, Contact and
  `sc_setup.metadata_components` through the existing database helper and
  compare → `o.passed("dry-run-read-only", "import")`.
- [ ] **Step 2:** Run `npm --prefix compat/clients/node run typecheck` (or
  the project's type-check script). Expected: no errors. Do **not** run the
  acceptance script locally.
- [ ] **Step 3:** Commit: `test(acceptance): dry-run fixtures through the binary`.

---

### Task 13: Documentation and records

**Files:**
- Create: `docs/migration/bundle-format.md`, `docs/migration/dry-run.md`,
  `docs/migration/dry-run-codes.md`
- Modify: `docs/compat/plan-44-dry-run-report.md`,
  `openspec/changes/plan-44-dry-run-report/*`, `docs/paths/README.md`
  ("Free today" paragraph), roadmap §4 implementation record line,
  `internal/dryrun/rules_test.go` (remove the `t.Skip`)

- [ ] **Step 1:** Write `dry-run-codes.md`: one `## <code>` per key in
  `dryrun.Codes`, each saying what it means, what happens after a load, and
  what would remove it.
- [ ] **Step 2:** Write `bundle-format.md` (the spec's bundle section,
  written for Plan 47's builder) and `dry-run.md` (how to run, exit codes,
  how to read the report, what the shareable block holds and doesn't).
- [ ] **Step 3:** Finalize the compat record: decisions, gaps, the final
  classification table, acceptance steps (run URL filled after CI).
- [ ] **Step 4:** Remove the skip and run `go test ./internal/dryrun/ -run TestEveryCodeHasMessageAndDoc -v`. Expected: PASS.
- [ ] **Step 5:** Run `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`,
  `gofmt -l .`, `go vet ./...`. Expected: clean.
- [ ] **Step 6:** Commit: `docs(migration): dry-run guide, reason codes and bundle format`.

---

## After the last task

Run the final whole-branch review, then push `plan-44-dry-run-report` and
open the pull request with `Closes #34`. CI runs the acceptance.

# Plan 47 — Connected extraction Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `salescompel extract` reads data, metadata and files from an org the user authorizes and writes a bundle v1 folder that `salescompel import dry-run` accepts.

**Architecture:** A new `internal/extract` package talks to the source over REST (describe, paged query, blob download) and the SOAP Metadata API (describeMetadata, listMetadata, retrieve, checkRetrieveStatus). It writes through a new streaming `bundle.Writer` next to the Plan 44 reader. A thin `cmd/salescompel/extract.go` handles flags, sign-in and exit codes. No database is used.

**Tech Stack:** Go 1.25 standard library (`net/http`, `encoding/json`, `encoding/xml`, `encoding/csv`, `archive/zip`, `crypto/sha256`); Node harness (TypeScript) for acceptance.

**Spec:** `docs/superpowers/specs/2026-12-08-plan-47-connected-extraction-design.md`

## Global Constraints

- CLEAN_ROOM.md: behavior from public docs and observed wire traffic only; never read Salesforce CLI, plugin or SDR source.
- No org identifiers (org/user names, ids, instance hosts) in any committed file; recorded responses are redacted to synthetic values.
- No secrets or record values in logs, errors, progress lines or the manifest. The access token never reaches disk or output.
- The command only reads from the source. It needs no database and does not read `MIGRATION_DATABASE_URL`.
- Token variable: `SALESCOMPEL_SOURCE_TOKEN`. Shortcut: `--sf-org ALIAS` runs `sf org display --target-org ALIAS --json`.
- `--instance-url` must be `https://`, except `http://127.0.0.1` and `http://localhost` (any port).
- Default API version `65.0`.
- Bundle folders mode 0700, files 0600. Output goes to `DIR.partial`, renamed to `DIR` on success.
- Exit 0: bundle written (may have `inaccessible` entries). Exit 1: no bundle.
- No source file over 500 lines (`sh scripts/check-file-size.sh`); every commit `git commit -s` with trailer `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>` and `Refs #37`.
- No wall-clock assertions in tests. Waits use generous deadlines.
- Acceptance and the full Go suite run in CI only. Locally run only the focused tests each task names, `go vet ./...`, `gofmt -l .`, file size and DCO checks.

## Review Focus

- **Token expires mid-run (401 after some objects):** the run stops with exit 1, no `DIR` is created, `DIR.partial` is removed, and the message says the token expired without printing it. Test in Task 8.
- **Values that break CSV naively** (commas, quotes, newlines, non-ASCII, very large integers and decimals like `12345678901234567890.123`): written exactly, no float rounding. Test in Task 5.
- **A server that returns an error body on page 2 of a query:** the object's partial CSV is removed and it is listed as inaccessible, not left half-written. Test in Task 5.
- **Two files with identical content:** stored once under `files/<sha256>`; both rows carry the hash; manifest lists the file once. Test in Task 6.
- **Interrupt or failure after some files are written:** `DIR` never appears; an existing `DIR` is untouched unless the new bundle completed and `--force` was given. Test in Task 8.

---

### Task 1: Observation against the trial org

**Files:**
- Create: `docs/compat/plan-47-connected-extraction.md`
- Create: `openspec/changes/plan-47-connected-extraction/{proposal.md,tasks.md,specs/migration/spec.md}`
- Create: `internal/extract/testdata/` recorded, redacted response bodies (names below)

**Interfaces:**
- Produces: testdata files used by Tasks 3–7: `describe-global.json`, `describe-account.json`, `describe-contentversion.json`, `query-page1.json`, `query-page2.json`, `query-error.json`, `describe-metadata.xml`, `list-metadata-customobject.xml`, `retrieve.xml`, `check-retrieve-done.xml`, `check-retrieve-pending.xml`, `retrieve-limit-error.xml`. Every id, name, host and value replaced with synthetic ones; shapes (keys, nesting, element names, number formats) kept exactly.

- [ ] **Step 1:** With the local `sf` alias for the reference trial org (see memory "Reference trial org"), observe read-only with `sf api request rest` / `curl` using the session from `sf org display`. Record each item as observed, documented or assumed: describe global object flags (`queryable`, `retrieveable`, suffixes); objects that fail an unfiltered `SELECT Id FROM X LIMIT 1` and the error code (expect ContentDocumentLink and others); query page size and `nextRecordsUrl` shape; JSON shapes of datetime, date, number, currency, percent, boolean, null and relationship fields; Attachment `Body` and ContentVersion `VersionData` download (status, Content-Type, gzip); `describeMetadata` folder types; a wildcard `retrieve` of all types (component count, zip size, any limit error); the SOQL length limit from public docs.
- [ ] **Step 2:** Write the compat record (Observation, Decisions D47-NN, Gaps G47-NN, Evidence) in the style of `docs/compat/plan-44-dry-run-report.md`, and the final skip list (suffixes from the spec plus observed names).
- [ ] **Step 3:** Write the OpenSpec change (proposal, tasks, one requirement per spec section: command, data, ContentDocumentLink, files, metadata, manifest keys).
- [ ] **Step 4:** Save the redacted testdata files listed above. `grep -ri` the new files for the org's real domain, org id prefix `00D`, the username and the instance host; expect no matches.
- [ ] **Step 5:** Commit `docs(compat): Plan 47 observation`.

### Task 2: Bundle writer and richer inaccessible entries

**Files:**
- Create: `internal/bundle/writer.go`, `internal/bundle/writer_test.go`
- Modify: `internal/bundle/manifest.go` (InaccessibleEntry), `internal/dryrun/data.go:44-53`, `internal/dryrun/data_test.go`, `docs/migration/bundle-format.md`

**Interfaces:**
- Produces:
  - `type InaccessibleEntry struct { Area, Object, Field, Type, Name, Reason string; Count int }` with JSON keys `area,object,field,type,name,reason,count` (`area,type,name,count` `omitempty`).
  - `func NewWriter(dir string, src ManifestSource, now time.Time) (*Writer, error)` — creates `dir` (0700) with `metadata/`, `data/`, `files/`; fails if `dir` exists and is non-empty.
  - `func (w *Writer) Create(rel string) (io.WriteCloser, error)` — `rel` must start with `metadata/`, `data/` or `files/` and be a clean relative path; the file is 0600; size and SHA-256 are recorded on Close.
  - `func (w *Writer) AddFile(r io.Reader) (sha string, size int64, err error)` — streams to a temp file in `files/`, renames to `files/<sha>`; identical content is stored and listed once.
  - `func (w *Writer) Remove(rel string) error` — deletes a created file and its manifest entry.
  - `func (w *Writer) Inaccessible(e InaccessibleEntry)`
  - `func (w *Writer) Close() error` — writes `manifest.json` (files sorted by path) last.

- [ ] **Step 1: Failing tests** in `writer_test.go`: `TestWriterRoundTrip` (write `data/Account.csv`, `metadata/package.xml`, two `AddFile` calls with identical bytes; Close; `Open([]string{dir}, DefaultLimits)` gives `Kind` bundle, no Problems, one `files/` entry, manifest `Format` `salescompel-bundle`, `Version` 1); `TestWriterRejectsBadPaths` (`../x`, `/abs`, `other/x`, `data/../x` → error); `TestWriterRemove` (removed file absent from dir and manifest); `TestWriterModes` (dir 0700, file 0600, skip on Windows); `TestWriterNonEmptyDir` (error).
- [ ] **Step 2:** Run `go test ./internal/bundle/ -run Writer`; expect FAIL (undefined).
- [ ] **Step 3:** Implement `writer.go` (hash with `io.MultiWriter` while writing).
- [ ] **Step 4: Failing test** in `internal/dryrun/data_test.go`: `TestInaccessibleAreas` — manifest entries `{Area:"metadata",Type:"ApexClass",Name:"X",Reason:"r"}` → item `Area "metadata", Type "ApexClass", Name "X"`; `{Area:"files",Object:"Attachment",Count:3}` → `Area "files", Type "Attachment", Rows 3`; `{Object:"Account",Field:"F"}` (no area) → unchanged `Area "data", Type "Field", Name "Account.F"`; `{Area:"data",Object:"Case"}` → `Type "Object", Name "Case"`. All keep code `extractor-inaccessible`, warning, inaccessible.
- [ ] **Step 5:** Implement the mapping in `data.go`; run `go test ./internal/dryrun/ ./internal/bundle/`; expect PASS.
- [ ] **Step 6:** Document the four optional keys in `docs/migration/bundle-format.md` under `inaccessible`.
- [ ] **Step 7:** Commit `feat(bundle): streaming writer and inaccessible areas`.

### Task 3: Source client

**Files:**
- Create: `internal/extract/client.go`, `internal/extract/client_test.go`, `internal/extract/fake_test.go` (shared fake server for later tasks)

**Interfaces:**
- Produces:
  - `type Client struct` built by `func NewClient(instanceURL, token, apiVersion string, hc *http.Client) (*Client, error)` — validates the URL rule; `hc` nil means a default client.
  - `func (c *Client) GetJSON(ctx context.Context, path string, out any) error` — `path` relative to `/services/data/v<ver>/` or absolute starting `/services/`.
  - `func (c *Client) GetBody(ctx context.Context, path string) (io.ReadCloser, error)`
  - `func (c *Client) SOAP(ctx context.Context, body any, out any) error` — POST to `/services/Soap/m/<ver>`, `SessionHeader` with the token, namespace `http://soap.sforce.com/2006/04/metadata`.
  - `type APIError struct { Status int; Code string; Op string }`; `Error()` gives `"<Op>: <status> <code>"` where Op is a path pattern with ids and query text removed.
  - `var ErrUnauthorized`, `var ErrLimit` (sentinels matched with `errors.Is`; 401 → ErrUnauthorized; error code `REQUEST_LIMIT_EXCEEDED` → ErrLimit).
  - In `fake_test.go`: `func newFake(t *testing.T) *fake` with `fake.handle(pattern string, h http.HandlerFunc)`, `fake.URL`, and `fake.calls()` for assertions.
- [ ] **Step 1: Failing tests:** `TestNewClientURLRule` (`http://example.com` rejected; `https://x`, `http://127.0.0.1:8080`, `http://localhost` accepted); `TestBearerHeader`; `TestRetries` (two 503 then 200 → success, 3 calls; four 503 → error); `TestNoRetryOn400`; `TestUnauthorized` (401 → `errors.Is(err, ErrUnauthorized)`); `TestLimit` (403 body `[{"errorCode":"REQUEST_LIMIT_EXCEEDED","message":"m"}]` → ErrLimit, no retry); `TestErrorHidesTokenAndQuery` (error text for a failing `query?q=SELECT+Secret` with token `tok-SECRET` contains neither `tok-SECRET`, `SELECT` nor `Secret`); `TestSOAPSessionHeader` (request XML has `<SessionHeader>` with the token and the metadata namespace); `TestGzip` (gzip-encoded response decodes).
- [ ] **Step 2:** Run `go test ./internal/extract/ -run 'Client|Bearer|Retr|Unauth|Limit|Error|SOAP|Gzip'`; expect FAIL.
- [ ] **Step 3:** Implement. Retries: up to 3 retries for 5xx and connection errors, backoff 1s/2s/4s scaled by an unexported `retryDelay` variable tests set to 0.
- [ ] **Step 4:** Run; expect PASS. Commit `feat(extract): source client`.

### Task 4: Objects and fields

**Files:**
- Create: `internal/extract/objects.go`, `internal/extract/objects_test.go`

**Interfaces:**
- Consumes: `Client.GetJSON`.
- Produces:
  - `type Object struct { Name string; Fields []string; Base64 []string }`
  - `func ListObjects(ctx context.Context, c *Client, only []string) ([]string, error)` — describe global, `queryable` only, minus the skip list, sorted; when `only` is non-empty, the intersection (case-insensitive, result uses the org's spelling; an unknown name is an error naming it).
  - `func Describe(ctx context.Context, c *Client, name string) (Object, error)` — fields in describe order, excluding types `address`, `location` and `base64` (base64 names go to `Base64`).
  - `var skipSuffixes = []string{"Share", "History", "Feed", "ChangeEvent", "__e", "__mdt", "__x", "__b", "Tag"}` plus `var skipNames` from Task 1.
- [ ] **Step 1: Failing tests** using `describe-global.json` / `describe-account.json`: `TestListObjectsSkips` (AccountShare, AccountHistory, AccountFeed, AccountChangeEvent, X__e, X__mdt, X__x, X__b, AccountTag and a non-queryable object absent; Account, Contact, Custom__c present, sorted); `TestListObjectsOnly` (`only=["account"]` → `["Account"]`; `["Nope"]` → error containing `Nope`); `TestDescribeFields` (BillingAddress absent, BillingStreet present, order kept, base64 field in `Base64` not `Fields`).
- [ ] **Step 2:** Run; FAIL. **Step 3:** Implement. **Step 4:** Run; PASS. Commit `feat(extract): object and field selection`.

### Task 5: Data to CSV

**Files:**
- Create: `internal/extract/data.go`, `internal/extract/data_test.go`

**Interfaces:**
- Consumes: `Object`, `Client`, `bundle.Writer`.
- Produces:
  - `type DataResult struct { Rows int64; Inaccessible *bundle.InaccessibleEntry }`
  - `func ExtractObject(ctx context.Context, c *Client, w *bundle.Writer, o Object, where string) (DataResult, error)` — writes `data/<Name>.csv`; `where` is an optional SOQL `WHERE` clause body (Task 6 passes `IsLatest = true`). Returns an error only for ErrUnauthorized, ErrLimit, context cancel and writer failures; an API error on the object removes the file and returns `Inaccessible{Area:"data",Object:name,Reason:<error code>}`.
  - `func WriteRows(ctx context.Context, c *Client, soql string, header []string, emit func(row []string) error) (int64, error)` — runs `query?q=`, follows `nextRecordsUrl`, decodes with `json.Decoder.UseNumber()`, formats cells; Task 6 reuses it.
  - `func cell(v any) string` — `nil`→`""`, `bool`→`true`/`false`, `json.Number`→its text, `string`→as is; nested objects (relationships, `attributes`) are not columns.
  - SOQL longer than `maxSOQL = 100000` characters → `Inaccessible{Area:"data",Object:name,Reason:"query too long"}` without a call.
- [ ] **Step 1: Failing tests** (fake serves `query-page1.json` then `query-page2.json`): `TestExtractPaged` (rows from both pages, header = fields in order, row count returned); `TestCellValues` (a record with `"Name":"a,\"b\"\nc é"`, `"Big":12345678901234567890.123`, `"Flag":false`, `"Gone":null`, a datetime `2026-01-01T00:00:00.000+0000` → CSV read back with `encoding/csv` gives exactly `a,"b"\nc é`, `12345678901234567890.123`, `false`, ``, `2026-01-01T00:00:00.000+0000`); `TestEmptyObjectHeaderOnly`; `TestPage2ErrorMakesInaccessible` (page 2 returns 400 `INVALID_QUERY_LOCATOR` → no `data/X.csv` in the writer, Inaccessible reason `INVALID_QUERY_LOCATOR`); `TestQueryTooLong`; `TestUnauthorizedStops` (401 → error, `errors.Is(err, ErrUnauthorized)`); `TestBundleReadsBack` (Close the writer, `bundle.Open` has no Problems and `Rows` iterates the same values).
- [ ] **Step 2:** Run; FAIL. **Step 3:** Implement. **Step 4:** Run; PASS. Commit `feat(extract): paged data to CSV`.

### Task 6: Files and ContentDocumentLink

**Files:**
- Create: `internal/extract/files.go`, `internal/extract/files_test.go`

**Interfaces:**
- Consumes: `WriteRows`, `Describe`, `Client.GetBody`, `Writer.AddFile`, `Writer.Create`.
- Produces:
  - `func ExtractFileObject(ctx context.Context, c *Client, w *bundle.Writer, o Object) (DataResult, []bundle.InaccessibleEntry, error)` for `Attachment` (body path `sobjects/Attachment/<Id>/Body`) and `ContentVersion` (`WHERE IsLatest = true`, body path `sobjects/ContentVersion/<Id>/VersionData`, rows with a non-empty `ContentUrl` get no download and an empty hash cell). Pass 1: rows to a temp file outside the bundle (0600, removed after). Pass 2: download each body via `AddFile`, write `data/<Object>.csv` with `SalesCompelFileSha256` as the last column. Failed downloads leave the cell empty and are summed into one `{Area:"files",Object:<Object>,Reason:"download failed: <status or code>",Count:n}` entry per distinct reason. ErrUnauthorized/ErrLimit stop.
  - `func ExtractLinks(ctx context.Context, c *Client, w *bundle.Writer, docIDs []string) (DataResult, error)` — `ContentDocumentLink` with every described field, `WHERE ContentDocumentId IN ('id1',...)` in batches; the batch size keeps each SOQL under `maxSOQL` and is at most 200 ids; all batches append to one `data/ContentDocumentLink.csv`. ContentDocument ids come from the ContentVersion pass (column `ContentDocumentId`).
- [ ] **Step 1: Failing tests:** `TestAttachmentBodies` (two rows, bodies `"x"` and `"x"` → one `files/` entry, both rows' last column = sha256 of `x`, header ends `SalesCompelFileSha256`, no `Body` column); `TestContentUrlRowNoDownload` (no request to its VersionData path; empty cell); `TestDownloadFailureCounted` (one 404 → cell empty, one entry `Area files, Count 1`, run continues); `TestLinksBatched` (450 doc ids → 3 queries, each `IN` list ≤ 200, one CSV with all rows, ids quoted); `TestFilesBundleValid` (bundle.Open has no Problems; dry run `ClassifyFiles` gives no `file-orphan`).
- [ ] **Step 2:** Run; FAIL. **Step 3:** Implement. **Step 4:** Run; PASS. Commit `feat(extract): files and content document links`.

### Task 7: Metadata retrieve

**Files:**
- Create: `internal/extract/metadata.go`, `internal/extract/metadata_soap.go` (SOAP envelopes and result types), `internal/extract/metadata_test.go`

**Interfaces:**
- Consumes: `Client.SOAP`, `Writer.Create`.
- Produces:
  - `type MetadataResult struct { Namespace string; Components int; Inaccessible []bundle.InaccessibleEntry }`
  - `func ExtractMetadata(ctx context.Context, c *Client, w *bundle.Writer, apiVersion string, poll time.Duration, deadline time.Duration) (MetadataResult, error)`:
    1. `describeMetadata` → types and `organizationNamespace`.
    2. Members: non-`inFolder` types get `*`; `CustomObject` adds the names `listMetadata` returns; `inFolder` types (`Report`, `Dashboard`, `Document`, `EmailTemplate`) list their folder type (`ReportFolder`, `DashboardFolder`, `DocumentFolder`, `EmailFolder`), then `listMetadata` each folder's members (`folder` set), listing the folders themselves as members too.
    3. One `retrieve` (`apiVersion`, `singlePackage` true), poll `checkRetrieveStatus` with `includeZip` every `poll` until `done`, up to `deadline` (default 30 minutes from the command).
    4. If the retrieve fails with a limit message (shape from `retrieve-limit-error.xml`), retry as one retrieve per type, merging.
    5. Unzip into `metadata/` with `unpackaged/` stripped when present; reject unsafe zip paths (`..`, absolute) as an error; write one combined `package.xml` listing every retrieved type with its members.
    6. Each retrieve message (`fileName`, `problem`) → `{Area:"metadata",Type:<type from the file's folder>,Name:<member>,Reason:problem}`.
- [ ] **Step 1: Failing tests** with the recorded XML: `TestRetrieveRequest` (request has `<members>*</members>` for ApexClass, Account and Custom__c names for CustomObject, folder members `F/R1` for Report, `F` under ReportFolder); `TestPollUntilDone` (pending, pending, done → 3 status calls; poll 0 in test); `TestDeadline` (always pending, deadline 0 → error mentioning `retrieve`); `TestUnzipStripsUnpackaged` (`unpackaged/classes/A.cls` → `metadata/classes/A.cls`); `TestUnsafeZipPath` (`../x` → error, nothing written outside); `TestLimitSplitsByType` (first retrieve returns the limit error → one retrieve per type, merged files); `TestRetrieveMessages` (message → metadata inaccessible entry); `TestNamespace`.
- [ ] **Step 2:** Run; FAIL. **Step 3:** Implement. **Step 4:** Run; PASS. Commit `feat(extract): metadata retrieve`.

### Task 8: Run and the `extract` command

**Files:**
- Create: `internal/extract/run.go`, `internal/extract/run_test.go`, `cmd/salescompel/extract.go`, `cmd/salescompel/extract_test.go`
- Modify: `cmd/salescompel/main.go` (dispatch `extract` before the 20-second context, like `import`)

**Interfaces:**
- Consumes: everything above.
- Produces:
  - `type Options struct { Out string; Force bool; Objects []string; NoData, NoMetadata, NoFiles bool; APIVersion string; Now time.Time; Progress io.Writer; RetrievePoll, RetrieveDeadline time.Duration }`
  - `type Summary struct { Path string; Objects int; Rows int64; Files int; Components int; Inaccessible int }`
  - `func Run(ctx context.Context, c *Client, o Options) (Summary, error)` — writes into `o.Out + ".partial"` (removes a stale `.partial` first); order: objects/data (Attachment, ContentVersion via Task 6, then `ExtractLinks` when ContentVersion was extracted; every other object via `ExtractObject`), metadata, edition (`SELECT OrganizationType FROM Organization`; failure → empty), manifest (`source.kind "salesforce"`, namespace from metadata); then rename to `o.Out`. With `Force` and an existing `o.Out`, rename the old one aside, rename the new one in, then remove the old one. Any error removes `.partial` and leaves `o.Out` untouched. Progress lines: `object <Name>: <n> rows`, `files <Object>: <n> files`, `metadata: <n> components`. No values.
  - `func extractEntry(args []string, stdout, stderr io.Writer) (int, error)` in `cmd/salescompel` — flags `--out`, `--instance-url`, `--sf-org`, `--api-version` (default `65.0`), `--objects` (comma list), `--no-data`, `--no-metadata`, `--no-files`, `--force`; token from `SALESCOMPEL_SOURCE_TOKEN`; exactly one of (`--instance-url` + token) or `--sf-org`; `--sf-org` runs `sf org display --target-org ALIAS --json` through a package variable `runSF func(ctx, alias) (token, instanceURL string, err error)` (tests replace it) and reads `result.accessToken` and `result.instanceUrl`. `--out` existing and non-empty without `--force` → exit 1 before any network call. Summary to stdout ends with the line `Next: salescompel import dry-run --tenant <tenant> <out>`.
- [ ] **Step 1: Failing tests** (`run_test.go`, full fake org with all testdata): `TestRunWritesBundle` (Out exists, no `.partial`, `bundle.Open` no Problems, Summary counts match fixtures); `TestRunTokenExpiresMidway` (401 on the third object → error `ErrUnauthorized`, Out absent, `.partial` absent); `TestRunKeepsOldOutOnFailure` (Out exists with a marker file, Force, failure → marker still there); `TestRunForceReplaces`; `TestRunNoFlags` (`NoData` → no data/ files; `NoMetadata` → no SOAP calls; `NoFiles` → Attachment/ContentVersion/ContentDocumentLink not extracted); `TestProgressHasNoValues` (fixture value strings and the token absent from Progress).
- [ ] **Step 2:** Failing tests in `extract_test.go`: `TestExtractFlagRules` (neither or both sign-in ways → exit 1 with usage; `http://example.com` → exit 1; non-empty `--out` without `--force` → exit 1 and the fake saw no request); `TestExtractSFOrg` (stub `runSF` returns the fake's URL and token → exit 0); `TestExtractTokenNeverPrinted` (stdout+stderr lack the token on success and on a 401).
- [ ] **Step 3:** Run `go test ./internal/extract/ ./cmd/salescompel/ -run 'Run|Extract'`; FAIL. **Step 4:** Implement. **Step 5:** Run; PASS. Commit `feat(cmd): extract command`.

### Task 9: SalesCompel as the source (Go integration)

**Files:**
- Create: `internal/platform/extract_source_test.go`

**Interfaces:**
- Consumes: `extract.NewClient`, `extract.Run`, `Store.DryRun`, test helpers `testStore`, `principals` (token `"token-" + tenant`), `NewHandler`.
- [ ] **Step 1: Test** `TestExtractFromSalesCompel`: provision tenant a with principals; create 3 Accounts and 2 Contacts through the store (existing helpers); `httptest.NewServer(NewHandler(s, ""))`; `extract.Run` with `NoFiles` true into `t.TempDir()/b`; assert Summary.Rows ≥ 5, `data/Account.csv` has 3 rows, `metadata/` has `objects/Account.object`; then `s.DryRun` on the bundle with tenant a → verdict not `invalid`, no item with code `manifest-invalid`, `hash-mismatch`, `file-unlisted`. Record any `inaccessible` entries in the test log (names and reasons only).
- [ ] **Step 2:** Run `go test -p 1 ./internal/platform -run TestExtractFromSalesCompel -v` with the TEST_* env; expect PASS. If an endpoint SalesCompel lacks breaks the run, fix the extractor to list it as inaccessible (not the server), and record the limit as a gap.
- [ ] **Step 3:** Commit `test(extract): SalesCompel as the source`.

### Task 10: Acceptance step

**Files:**
- Create: `compat/clients/node/src/candidate-extract.ts`, `compat/clients/node/test/candidate-extract.test.ts`
- Modify: `compat/clients/node/src/candidate-acceptance-contract.ts` (register `import/extract-salescompel`, `import/extract-read-only`), `compat/clients/node/test/candidate-acceptance-contract.test.ts`, `compat/clients/node/src/candidate-oauth-worker.ts` (call `extractFlows` right after `dryRunFlows`)

**Interfaces:**
- Consumes: the harness admin connection (`o.admin.accessToken`, instance URL as in `candidate-metadata.ts`), `runCommand`, `privateOutput`, the `tenant-counts` schemafixture action and `firstLine` redaction from `candidate-dry-run.ts`.
- Produces: `export const extractSteps`, `export async function extractFlows(c, o)`, `export function checkExtract(manifest, report, tenantObjects): string[]` (failure notes, codes and object names only).
- [ ] **Step 1: Failing unit test** for `checkExtract`: an `invalid` verdict → a note; an object in `tenantObjects` with no `data/<Object>.csv` in the manifest files and no inaccessible entry → a note naming it; a clean case → `[]`.
- [ ] **Step 2:** Implement: counts before; run the binary `extract --instance-url <url> --out <tmp>/bundle --no-files` with `SALESCOMPEL_SOURCE_TOKEN`; exit must be 0 (on non-zero, note the first redacted stderr line); then `import dry-run --tenant <tenant> --out <tmp>/report <tmp>/bundle`; apply `checkExtract`; counts after must equal. Temp folder removed in `finally`.
- [ ] **Step 3:** Run `npm --prefix compat/clients/node run typecheck`, `format:check`, `test`; expect pass, including the contract test listing the two ids. Never run the acceptance script.
- [ ] **Step 4:** Commit `test(acceptance): extract from the candidate`.

### Task 11: Trial-org run, docs and records

**Files:**
- Create: `docs/migration/extract.md`
- Modify: `docs/compat/plan-47-connected-extraction.md`, `docs/migration/README.md`, `docs/migration/dry-run.md` (mention the third input path), `openspec/changes/plan-47-connected-extraction/tasks.md`, `docs/paths/README.md` ("Free today"), `docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md` (§4 implementation record, "CI pending")

- [ ] **Step 1:** Build the binary and run `salescompel extract --sf-org <trial alias> --out <scratchpad>/trial-bundle` once, then `salescompel import dry-run` on it against a local test tenant. Record in the compat record only: object, row, file and component counts, elapsed time, inaccessible entries by reason, and the verdict with blocker codes. No names or values. Delete the bundle afterwards.
- [ ] **Step 2:** Write `docs/migration/extract.md`: what it does, sign-in (token variable, `--sf-org`), flags, exit codes, what the bundle holds (only what the user can see; use an administrator with View All Data), skipped objects, the ContentDocumentLink handling, the limits (REST only, no resume, no ZIP, metadata size not capped, old file versions left out), and the next step (dry run).
- [ ] **Step 3:** Fill the compat record's decisions and gaps (files path not testable against SalesCompel until Plan 45; Bulk follow-up after Plan 32; FLS/sharing invisibility; no resume) and the evidence section (Go tests, the two acceptance step ids, CI run URL "pending CI"). Update the paths README and roadmap record.
- [ ] **Step 4:** Run `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh <plan base> HEAD`. Commit `docs(migration): extract guide and Plan 47 records`.

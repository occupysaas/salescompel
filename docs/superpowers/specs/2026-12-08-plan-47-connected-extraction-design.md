# Plan 47 — Connected extraction: design

Issue: [#37](https://github.com/occupysaas/salescompel/issues/37).
Brief: [docs/paths/plan-47-connected-extraction.md](../../paths/plan-47-connected-extraction.md).
Roadmap: §3, Plan 47.

## Intent

A team leaving Salesforce needs a copy of its org that SalesCompel can check
and later load. Plan 44 gave two ways in: a Data Export ZIP and a folder of
CSVs. Both depend on steps the user runs by hand, and the Data Export is a
UI-only, once-a-week job. Plan 47 is the third way in: one command that signs
in to an org the user authorizes and writes everything it can read into a
SalesCompel bundle ([bundle format v1](../../migration/bundle-format.md)). The
user then runs `salescompel import dry-run` on that bundle, and later Plan 45
loads it.

Success: a user with an access token runs one command and gets a bundle that
the dry run accepts as valid, with every object, field, metadata type and file
it could not read listed in the manifest instead of silently missing.

## Goals

- `salescompel extract` writes a bundle v1 folder: `manifest.json`,
  `metadata/`, `data/<Object>.csv`, `files/<sha256>`.
- Data: every queryable object the user can read, every field the describe
  shows, live rows only.
- Metadata: every type the org's `describeMetadata` lists, retrieved in
  metadata format.
- Files: Attachment bodies and the latest ContentVersion of each document.
- Anything that cannot be read goes to the manifest's `inaccessible` list
  with a reason that carries no record values.
- Works against Salesforce and against SalesCompel itself as the source.

## Non-goals

- Deltas, incremental runs, resume after a failure, and final-window cutover
  (roadmap §5). A failed run is run again from the start.
- Bulk API. It is a later follow-up once Plan 32 gives SalesCompel a Bulk API
  that CI can test against (decided: approach A, below).
- Our own browser sign-in (OAuth web flow) or storing credentials.
- Writing a ZIP. The command writes a folder; the dry run reads folders. A
  user who wants a ZIP zips the folder.
- Old ContentVersion versions, `Document` object bodies, Chatter feed files.
- Loading anything into SalesCompel (Plan 45).

## Anti-goals

- No silent gaps: an object, field, type or file the run skipped and did not
  list in `inaccessible` is a bug.
- No writes to the source org. The command only reads.
- No secrets or record values in logs, errors, progress lines or the manifest.
  The access token never reaches disk or output.
- No dependency on the `sf` CLI except the optional `--sf-org` shortcut.

## Constraints

- CLEAN_ROOM.md: behavior comes from public documentation and from observing
  the trial org's wire traffic, never from CLI, plugin or SDR source.
- No org identifiers in committed files (names, ids, instance hosts, users).
- No source file over 500 lines; every commit signed off.
- Acceptance runs in CI only. CI cannot reach the trial org, so CI tests
  against SalesCompel as the source; the trial-org run is done once by hand
  and recorded, with its limits logged (roadmap E2E rule).
- No timing assertions in tests.

## Approaches

Sign-in (decided by the maintainer: option 3 with 1 as a shortcut):

1. Reuse an `sf` CLI login. Needs `sf` installed.
2. Our own browser OAuth flow. Needs a connected app in the source org; new
   orgs restrict creating them.
3. **Chosen:** an access token in an environment variable plus
   `--instance-url`, with `--sf-org <alias>` as a shortcut that asks
   `sf org display` for both. Works for any source, SalesCompel included.

Build (decided by the maintainer: A):

- **A. Chosen: REST only.** Describe, paged SOQL query, blob downloads, SOAP
  Metadata API retrieve. Every call works against SalesCompel today, so CI
  tests the whole path. Slower on large orgs (one call per 2,000 rows) and
  uses more API allowance.
- B. Bulk API 2.0 for data with a REST fallback. Fast, but the Bulk path could
  only be tested by hand until Plan 32.
- C. Wrap `sf data export bulk` and `sf project retrieve`. Least code, but
  requires `sf` for everyone and depends on its output staying stable.

## Design

### Command

```text
salescompel extract --out DIR [--instance-url URL | --sf-org ALIAS]
                    [--api-version 65.0] [--objects A,B,...]
                    [--no-data] [--no-metadata] [--no-files] [--force]
```

- Token: `SALESCOMPEL_SOURCE_TOKEN`. With `--sf-org`, the command runs
  `sf org display --target-org ALIAS --json` and reads the access token and
  instance URL from its result; `--instance-url` and the variable are then
  not needed. Exactly one of the two ways must be given.
- `--instance-url` must be `https://`, except `http://127.0.0.1` and
  `http://localhost` (tests and a local SalesCompel).
- `--objects` limits data to the named objects. Attachment, ContentVersion
  and ContentDocumentLink, and their files, are extracted only when named
  (no parent filtering). Metadata is still retrieved in full unless
  `--no-metadata`.
- `--out` must not exist, or be an empty folder, unless `--force`. The run
  writes into `DIR.partial` next to it and renames on success, so a failed or
  interrupted run never leaves something that looks like a finished bundle.
  With `--force` an existing `DIR` is removed only after the new one is
  complete.
- The command needs no database. It does not read `MIGRATION_DATABASE_URL`.
- Exit 0: bundle written (it may have `inaccessible` entries; the summary
  counts them). Exit 1: no bundle (bad flags, sign-in failed, token expired,
  API limit reached, disk error).
- Progress goes to stderr, one line per object or phase, with counts only.
  The final summary prints the bundle path, object count, row count, file
  count, metadata component count and the number of `inaccessible` entries,
  and suggests the dry-run command.

### Data

1. `GET /services/data/vNN/sobjects` (describe global). Keep objects with
   `queryable: true`. Skip, without listing them as inaccessible, objects that
   are derived or not data: names ending `Share`, `History`, `Feed`,
   `ChangeEvent`, `__e`, `__mdt` (comes with metadata), `__x`, `__b`, `Tag`,
   and the list Task 1 records. The skip list is a table in the code and in
   the compat record.
2. For each kept object, `GET .../sobjects/<Object>/describe`. Use every field
   except compound fields (type `address` and `location`; their parts are
   separate fields) and `base64` fields (bodies are handled as files).
3. Query `SELECT <fields> FROM <Object>` with `query` (not `queryAll`), and
   follow `nextRecordsUrl` until `done`. If the SOQL would be longer than
   the documented limit, split nothing: list the object as inaccessible with
   reason `query too long` (Task 1 checks whether any real object reaches it).
4. Write `data/<Object>.csv` as rows arrive: header of field API names in
   describe order, then one row per record. Values follow the bundle rules:
   `true`/`false`, empty for null, numbers as their JSON text (decoded with
   `json.Number`, never through float64), strings as is, dates and datetimes
   as the API returns them (the reader accepts both `Z` and `+0000`). The
   `attributes` key and nested relationship objects are dropped.
5. An object with zero rows still gets a header-only file.
6. If an object's query fails (for example `INSUFFICIENT_ACCESS`,
   `INVALID_TYPE_FOR_OPERATION`, an object that needs a filter), its partial
   CSV is removed and the object goes to `inaccessible` with the API error
   code as the reason. The run continues.

Field-level security and sharing: describe only returns fields the user can
see, and a query only returns rows the user can see. Neither hidden fields
nor hidden rows can be named, so they cannot be listed in `inaccessible`. The
summary says once that the bundle holds what the signed-in user can see, and
the docs recommend an administrator with "View All Data" (gap). Objects the
user cannot query are listed as above.

### ContentDocumentLink

Salesforce refuses an unfiltered query on ContentDocumentLink, and without it
every file loses its link to its records. It is the one filter-required
object the extractor handles specially: after ContentVersion is written, it
queries `SELECT <fields> FROM ContentDocumentLink WHERE ContentDocumentId IN
(...)` in batches of ContentDocument ids taken from the ContentVersion rows
(batch size chosen so the SOQL stays under the length limit), appending to
one `data/ContentDocumentLink.csv`. Every other filter-required object goes
to `inaccessible` (builder check; my call).

### Files

- Attachment: the data step writes `Attachment.csv` without `Body`. For each
  row, download `GET .../sobjects/Attachment/<Id>/Body`.
- ContentVersion: the data step queries with `WHERE IsLatest = true`. For each
  row without a `ContentUrl`, download `.../sobjects/ContentVersion/<Id>/VersionData`.
- Each body streams to a temporary file while its SHA-256 is computed, then
  moves to `files/<sha256>` (identical content is stored once). The row's
  `SalesCompelFileSha256` cell gets the hash; the column is the last column of
  those two CSVs.
- A failed download leaves the cell empty and adds an `inaccessible` entry
  (object, the record Id is **not** included; reason is the HTTP status or
  error code, with a count per object). The dry run then reports
  `file-missing` for those rows.
- Because the hash column is filled after the query, these two objects are
  written in two passes: query to a temporary CSV, then download and rewrite
  with the hash column. No body is held in memory.

### Metadata

1. SOAP `describeMetadata` gives the type list and the org namespace.
2. Build one retrieve request: every type without `inFolder` gets member
   `*`. `CustomObject` also gets the standard objects named by `listMetadata`
   (a wildcard returns only custom ones). Folder types (Report, Dashboard,
   Document, EmailTemplate) get their folders from `listMetadata` and then
   their members.
3. SOAP `retrieve`, then `checkRetrieveStatus` until done (a generous
   deadline, configurable, default 30 minutes). Unzip into `metadata/`,
   dropping the `unpackaged/` top folder.
4. If the retrieve as a whole fails on size or count limits, split the
   request by type into batches and retrieve each; the results go into one
   `metadata/` folder with one combined `package.xml`.
5. Per-component problems the retrieve reports become `inaccessible` entries
   (type and name; reason is the message, which names metadata, not records).
6. Plan 35's limits (39 MB compressed, 400 MB uncompressed, 10,000 files) are
   not enforced by the extractor. A bigger org gets a bundle the dry run marks
   `size-limit`, which is the honest answer (gap).

### Manifest and bundle writer

- A new `bundle.Writer` in `internal/bundle` (next to the Plan 44 reader)
  creates the folder layout, hashes every file as it is written, and writes
  `manifest.json` last. It streams rows and files and holds nothing large in
  memory. Plan 46 reuses it and extends it if it needs more (for example ZIP
  output); no Plan 46 requirement is designed in now (my call).
- `inaccessible` entries get optional keys, which bundle v1 allows because
  unknown keys are ignored: `area` (`data`, `metadata` or `files`; absent
  means `data`), `type` and `name` (a metadata component), and `count` (how
  many rows or files an entry covers). The reader keeps them, the dry run
  maps them to an item in the right area (`Area: metadata`, `Type: <type>`,
  `Name: <name>`; files entries with `Rows: count`), and
  `docs/migration/bundle-format.md` documents them. Older bundles read as
  before. Every extractor entry uses these keys: object query failures and
  `query too long` are `area: data` with empty field; metadata problems are
  `area: metadata`; failed downloads are `area: files` with the object and
  a count (my call).
- `source.kind` is `salesforce`: the extractor reads through the Salesforce
  API, whatever serves it. Nothing reads the field today (my call). `source.apiVersion` is the version used.
  `source.edition` is `Organization.OrganizationType` when that query works,
  otherwise empty. `source.namespace` comes from `describeMetadata`.
- Folders are created with mode 0700 and files with 0600: a bundle holds the
  org's records.

### HTTP client

- One client for REST and SOAP, with `Authorization: Bearer` (REST) and the
  `SessionHeader` (SOAP). The token is held in memory only and never logged;
  errors carry the method, path pattern (no ids, no query text) and status.
- 401 stops the run (token expired). `REQUEST_LIMIT_EXCEEDED` stops the run.
  Other 5xx and connection resets are retried three times with backoff.
- `Sforce-Call-Options` is not sent. Compression (`Accept-Encoding: gzip`) is
  used when the server offers it.

### Code layout

- `internal/extract`: `client.go` (HTTP, auth, retries), `objects.go`
  (describe global, skip list, describe), `data.go` (query and CSV), `files.go`,
  `metadata.go` (SOAP calls and retrieve), `run.go` (orchestration and
  summary).
- `internal/bundle/writer.go`: the writer.
- `cmd/salescompel/extract.go`: flags, sign-in, exit codes.

### Tests and acceptance

- Unit tests use an `httptest` server that serves recorded, redacted response
  shapes from Task 1 (describe global, describe, paged query, blob, SOAP
  metadata calls, error bodies).
- Every bundle a test writes is opened with `bundle.Open` and must have no
  problems.
- Go integration test: start the SalesCompel HTTP handler on a test tenant
  with seed data, extract from it, and run `DryRun` on the result; the
  verdict must not be `invalid`, and counts must match the tenant.
- The files path cannot run against SalesCompel: it has no Attachment or
  ContentVersion objects and no body endpoints until Plan 45 adds them
  (G44-08). It is tested with the `httptest` fixtures and the hand-run trial
  org extraction; the compat record logs this limit (my call). The Go
  integration test and acceptance therefore cover data and metadata.
- Acceptance step (Node harness, CI): `import/extract-salescompel` runs the
  built binary against the candidate tenant with an OAuth token the harness
  already has, then runs `salescompel import dry-run` on the bundle and checks
  the verdict is not `invalid` and the manifest lists every object the
  tenant has rows in. It runs as the tenant's administrator (metadata access
  and every row visible), using the harness's existing admin token.
  `import/extract-read-only` checks the tenant's counts
  are unchanged.
- Trial org: run once by hand in the last task against the reference trial
  org; record counts, timings, inaccessible entries and the dry-run verdict in
  the compat record with no org identifiers.

### Task 1: observation (trial org, read-only)

Observe and record in `docs/compat/plan-47-connected-extraction.md`:
describe global flags; which queryable objects fail an unfiltered query and
with what code; the query page size and `nextRecordsUrl` shape; Attachment
and ContentVersion body downloads (status, content type, compression);
`describeMetadata` folder types; a wildcard retrieve's size and duration and
the limit errors; datetime and number shapes in JSON. Each observation is
marked observed, documented or assumed.

## Left to the builder

- Exact skip-list entries beyond the suffixes above (from Task 1).
- Retry backoff numbers and the retrieve poll interval.
- Progress line wording.
- How the acceptance step obtains its token (use the harness's existing
  OAuth helpers).

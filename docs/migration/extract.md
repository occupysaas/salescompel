# Extract from an org

`salescompel extract` signs in to an org you authorize and writes what it can
read into a SalesCompel bundle: data as CSV, metadata as a Metadata API
retrieve, and file bodies. You then check the bundle with
`salescompel import dry-run` (see the [dry-run guide](dry-run.md)). It is the
third way in, next to a Data Export ZIP and a folder of CSVs.

The command only reads from the org. It needs no database and does not read
`MIGRATION_DATABASE_URL`.

## Run it

```bash
export SALESCOMPEL_SOURCE_TOKEN=...      # an access token for the org
salescompel extract --instance-url https://example.my.salesforce.com \
  --out ./acme-bundle
salescompel import dry-run --tenant acme ./acme-bundle
```

```text
salescompel extract --out <dir> (--instance-url <url> | --sf-org <alias>)
    [--api-version 65.0] [--objects A,B] [--no-data] [--no-metadata]
    [--no-files] [--since <time|bundle>] [--resume] [--force]
```

| Flag | Meaning |
| --- | --- |
| `--out` | The bundle folder. It must not exist or must be empty, unless `--force`. Required. |
| `--instance-url` | The org's URL. Must be `https://`; `http://127.0.0.1` and `http://localhost` (any port) are allowed for a local SalesCompel. The token comes from `SALESCOMPEL_SOURCE_TOKEN`. |
| `--sf-org` | A Salesforce CLI org alias. The command runs `sf org display --target-org <alias> --json` and takes the access token and instance URL from it. Give either this or `--instance-url`, not both. |
| `--api-version` | API version to call. Default `65.0`. |
| `--objects` | Extract data only for these objects (comma-separated API names). Metadata is still retrieved in full. Attachment, ContentVersion and ContentDocumentLink are extracted only when named here. |
| `--no-data` | Skip data (and so files). |
| `--no-metadata` | Skip the metadata retrieve. |
| `--no-files` | Skip Attachment and ContentVersion, with their bodies, and ContentDocumentLink. |
| `--since` | Extract a delta: only what changed since a time (`2026-12-01T00:00:00Z`, or a date) or since an earlier bundle (its folder or ZIP). See [Deltas](#deltas). |
| `--resume` | Continue the interrupted run kept in `<dir>.partial`. See [Resuming](#resuming). |
| `--force` | Replace a non-empty `--out`. The old folder is removed only after the new bundle is complete. |

The run writes into `<dir>.partial` and renames it to `<dir>` when it is done,
so a failed or interrupted run never leaves something that looks like a
finished bundle. If `<dir>.old` is left over from an earlier forced run, remove
it first.

There is no time limit on the run as a whole; a large org takes as long as it
takes. The metadata retrieve has a 30-minute budget, shared by all retrieves
when it has to be split (below). Press Ctrl-C to stop; no bundle is written
then. Every record value the run writes, including its working copy of the
Attachment and ContentVersion rows, stays inside `<dir>.partial`.

## Resuming

A run that fails or is stopped after it has finished at least one object
keeps `<dir>.partial`, and the error says so. Run the same command again with
`--resume` and it continues: objects that were finished are not read again,
and file bodies that were already downloaded are not downloaded again. An
expired token is the usual cause on a long run: get a new token, then
`--resume`.

```bash
salescompel extract --instance-url https://example.my.salesforce.com \
  --out ./acme-bundle --resume
```

- Repeat the flags of the interrupted run (`--objects`, `--no-data`,
  `--no-metadata`, `--no-files`, `--since`, `--api-version`), against the
  same org. Other flags or another org are refused; nothing is mixed.
- Without `--resume`, a run removes `<dir>.partial` and starts from the
  beginning.
- The object that was being read when the run stopped is read again from its
  first row. The metadata retrieve is not resumed either; it runs last.
- A resumed bundle has the `createdAt` and `coveredUntil` of the first
  attempt. Objects read later can hold newer changes; the next delta starts
  from `coveredUntil` and takes them again.
- A connection failure, a server error or a broken answer stops the run
  instead of marking the object `inaccessible`, so `--resume` reads that
  object again.
- `<dir>.partial` holds records. Delete it if you won't resume.

## Deltas

A busy org can't stop for the hours a full extraction takes. Take a full
bundle early, then a delta of what changed since:

```bash
salescompel extract --instance-url https://example.my.salesforce.com \
  --out ./acme-bundle
# ... days later ...
salescompel extract --instance-url https://example.my.salesforce.com \
  --out ./acme-delta-1 --since ./acme-bundle
salescompel import dry-run --tenant acme --base ./acme-bundle ./acme-delta-1
```

`--since <bundle>` starts where that bundle ends (its `coveredUntil`) and
records which bundle it continues. An object that bundle could not read, or
could not list all deletions of, starts earlier, where that bundle's own span
for it began, so its changes are not lost between the two; after a full
bundle it is read whole. The command prints a line for each such object.
`--out` can't be the earlier bundle's folder. The next delta can continue the first one:
`--since ./acme-delta-1`. `--since <time>` starts at a time you give and
records no base.

A delta bundle holds, per object:

- the records created or changed since then, read with
  `SystemModstamp >= <time>` (or `LastModifiedDate` where the object has no
  `SystemModstamp`). The run reads from 15 minutes before the start, so a
  change that was being saved while the earlier run began is not missed. Rows
  can therefore repeat between a bundle and its delta; they are the same
  records.
- the records deleted since then, in `deleted/<Object>.csv`, from the org's
  list of deleted records (`sobjects/<Object>/deleted`).
- the files of the changed Attachment and ContentVersion rows.
- ContentDocumentLink rows that changed, for every document, not only the
  changed ones.

Metadata is retrieved in full, as always; add `--no-metadata` to skip it. An
object with no modification stamp is copied whole and listed in the manifest.
Use the same `--objects`, `--no-data` and `--no-files` flags as for the base,
so the delta covers the same things.

**Deletions have a time limit.** Salesforce lists deleted records for about
15 days, and for less once the Recycle Bin has been emptied or the org's
delete log was trimmed. A delta that reaches further back can't see older
deletions. The command then prints a warning with the number of objects
affected, the bundle records each one, and the dry run reports them as
`delta-deletions-incomplete`. The changed records are still complete. To be
sure of deletions, take deltas at least every two weeks, or take a full
extraction. Some objects never list deletions; the dry run names them
(`delta-deletions-unlisted`).

To load a delta into the tenant that holds its base, see
[Loading a delta](load.md#loading-a-delta). To check it, see
[Checking a delta](reconcile.md#checking-a-delta).

## Sign in

The token is read from `SALESCOMPEL_SOURCE_TOKEN` and held in memory only. It
is never written to the bundle, to the terminal or to an error message. Any
access token the org accepts works: one from an OAuth flow your org allows,
or a session id.

`--sf-org` reuses a Salesforce CLI login. Newer CLI versions mask the access
token in `sf org display`; the command then reads it with
`sf org auth show-access-token`. If that fails too, it stops
before it sends anything to the org, with: "the sf CLI did not reveal an
access token for this org (it may mask it); set SALESCOMPEL_SOURCE_TOKEN and
use --instance-url instead". Do that.

If the org cannot be reached at all, the error is followed by: "could not
connect to the source; check the instance URL and, for a private
certificate, SSL_CERT_FILE".

A user without access to the Metadata API still gets a bundle: the metadata
part becomes one `inaccessible` entry, `retrieve failed: <code>` (for example
`INSUFFICIENT_ACCESS`), and the data is written as usual. Add
`--no-metadata` to skip the metadata calls altogether.

A token that expires during the run stops it with the same message. Sign in
again and run the command again with `--resume` (see [Resuming](#resuming)).

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | The bundle was written. It may list things that could not be read (`inaccessible`); the summary counts them. |
| 1 | No bundle: bad flags, `--out` not usable, sign-in failed, the token expired, the org's API request limit was reached, the retrieve ran out of time, or a disk error. When the error says the finished part was kept, `--resume` continues it. |

Progress goes to stderr, one line per object or phase, with counts only. The
last lines on stdout give the bundle path, the counts of objects, rows, files,
metadata components and inaccessible entries, and the dry-run command to run
next. A delta adds the number of deleted records listed and, if any, the
warning about incomplete deletions.

## What the bundle holds

The [bundle format](bundle-format.md) describes the layout: `manifest.json`,
`data/<Object>.csv`, `metadata/` and `files/<sha256>`. Folders are created
readable by you only (0700) and files 0600, because a bundle holds the org's
records.

- **Data.** Every object the describe lists as queryable, minus the skipped
  ones below, with every field the describe shows except compound fields
  (address and location; their parts are separate fields) and base64 fields
  (bodies are files). Live rows only; the recycle bin is not read. An object
  with no rows still gets a header-only CSV.
- **Metadata.** Every type the org's `describeMetadata` lists, retrieved in
  metadata format into `metadata/`. Standard objects are named one by one,
  because a wildcard returns only custom ones. Reports, dashboards, documents
  and email templates are retrieved folder by folder.
- **Files.** Attachment bodies and the latest version of each ContentVersion
  document, stored once per content hash. The row's `SalesCompelFileSha256`
  column names the file.
- **`inaccessible`.** Everything the run could not read: objects whose query
  failed (with the API error code), objects whose query would be over the
  100,000-character SOQL limit (`query too long`), failed downloads (counted
  per object, no record ids), problems the retrieve reported, a metadata
  describe or retrieve that failed (`retrieve failed: <code>`), folder types
  the command does not know how to list (`folder type not supported`), and
  ContentDocumentLink when it could not be read because ContentVersion was
  not extracted (`needs ContentVersion`). The dry run turns each one into a
  warning. No reason holds a record value.

**Only what the signed-in user can see.** The describe leaves out fields the
user can't see, and queries leave out rows the user can't see. Neither can be
named, so they are not in `inaccessible` either. Sign in as an administrator
with "View All Data" so the bundle is complete.

### Skipped objects

Some objects are left out without an `inaccessible` entry, because they are
derived, computed, telemetry or not stored in the org:

- names ending in `Share`, `History`, `Feed`, `ChangeEvent`, `Tag`, `__e`,
  `__mdt` (custom metadata comes with the metadata), `__x`, `__b`, `__dlm`,
  `__dll`, `ViewStat` and `VoteStat`;
- objects the describe marks `retrieveable: false` (views over metadata and
  per-user state);
- usage metrics, sessions, sign-in telemetry, the audit trail, the recycle
  bin and Salesforce-provisioned licenses (`AuthSession`, `LoginIp`,
  `SetupAuditTrail`, `DeleteEvent`, `UserLicense` and the like).

The full list is in the
[compatibility record](../compat/plan-47-connected-extraction.md#skip-list-final).

### ContentDocumentLink

Salesforce refuses a query on ContentDocumentLink without a filter, and
without it every file loses the records it is linked to. The command queries
it by the document ids of the ContentVersion rows it wrote, in batches, into
one `data/ContentDocumentLink.csv`. So ContentDocumentLink needs
ContentVersion: if `--objects` names ContentDocumentLink without
ContentVersion, or ContentVersion can't be read, it is listed as
`inaccessible` with `needs ContentVersion`. Other objects that need a filter
(for example ContentFolderItem or Vote) are listed as `inaccessible`.

## Limits

- **REST only.** Data is read 2,000 rows per call at most, so a large org
  takes many calls and uses part of its daily API allowance. Bulk API support
  is a later follow-up.
- **Resume is per object.** `--resume` skips finished objects and downloaded
  files; the object in progress and the metadata retrieve start again.
- **A delta's deletions reach back about 15 days**, and changed records are
  found by their modification stamp (see [Deltas](#deltas)).
- **A folder, not a ZIP.** Zip the folder yourself if you need one file; the
  dry run reads both.
- **Metadata size is not capped** at the dry run's limits. A bigger org gets
  a bundle the dry run marks `size-limit`. The command refuses a retrieve
  that unpacks to more than 4 GiB.
- **Split retrieves.** If the org has more metadata than one retrieve allows,
  the command retrieves type by type. Profiles and permission sets then hold
  less, because they only list access to components in the same retrieve.
  A single type still over the limit is listed as `inaccessible`.
- **Old file versions** of a ContentVersion document, `Document` bodies and
  Chatter feed files are left out.
- NUL characters in values are removed, because the database cannot store
  them.

## Next step

Run the dry run on the bundle:

```bash
salescompel import dry-run --tenant <tenant> ./acme-bundle
```

It reports what would and would not come across, including every
`inaccessible` entry. Then [load the bundle](load.md). For a delta, add
`--base <the earlier bundle>`.

## Checking and moving a tenant

[Reconcile the load or source export](reconcile.md) to review field, relationship
and file differences. To move a SalesCompel tenant, [export and reload its bundle](export.md).

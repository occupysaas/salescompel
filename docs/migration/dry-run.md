# Import dry run

`salescompel import dry-run` reads a Salesforce backup and says what would and
would not come across, before anything is loaded. It never writes to the
database. It writes two report files and exits with a code that says whether the
import is safe.

Reason codes are explained in [dry-run-codes.md](dry-run-codes.md). The bundle
layout is in [bundle-format.md](bundle-format.md).

## Run it

```bash
export MIGRATION_DATABASE_URL=postgres://...   # operator connection
salescompel import dry-run --tenant acme \
  --metadata retrieved/unpackaged.zip \
  --out ./dry-run-report \
  export-part-1.zip export-part-2.zip
```

```text
salescompel import dry-run --tenant <tenant> [--metadata <zip>] [--out <dir>]
    [--force] [--namespace <ns>] [--base <bundle>] [--max-entry-size <bytes>]
    <input>...
```

| Flag | Meaning |
| --- | --- |
| `--tenant` | The tenant to compare against. Required. |
| `--metadata` | A Metadata API ZIP, as `sf project retrieve start --target-metadata-dir` writes it. Without it the report can't see Apex, flows, formulas or validation rules. |
| `--out` | Report folder. Default `./dry-run-report`. |
| `--force` | Overwrite an existing `report.json` in `--out`. |
| `--namespace` | The org's own package namespace. Components in other namespaces are reported as packages. |
| `--base` | For a delta bundle: the bundle it continues, to compare it with. See below. |
| `--max-entry-size` | Largest data entry in bytes. Default 10 GB. Raise it for a genuine very large file. |

The inputs can be:

- a Salesforce Data Export, as one or more ZIPs (pass every part),
- a folder of `<Object>.csv` files,
- a SalesCompel bundle (a folder or ZIP with `manifest.json`), such as one
  `salescompel extract` writes from a connected org (see the
  [extract guide](extract.md)).

The kind is detected. A bundle can't be mixed with other inputs or with
`--metadata`. Parts of one object are merged when their headers match.

A **delta bundle** (`salescompel extract --since`) holds only what changed.
The dry run checks its rows and files like any bundle and adds what a delta
is about: its time span (`delta-bundle`), per object the changed and deleted
records (`delta-object`), and every object whose deletions the source could
not list in full (`delta-deletions-incomplete`). Pass the earlier bundle as
`--base` and the report also checks that it is the bundle the delta was
extracted from (`delta-base-mismatch` if not), splits changed records from
new ones, counts deleted records the base never held, and names fields that
were added or removed since (`delta-columns-changed`). `--base` with an input
that is not a delta is an error. The base is read in full, so the run takes
about as long as a dry run of the base.

A dry run has no time limit, because a large export takes as long as it takes.
Press Ctrl-C to stop it; no report is written then. Nothing in the database is
changed either way: the run is one read-only transaction that is rolled back.

## Exit codes

| Code | Verdict | Meaning |
| --- | --- | --- |
| 0 | ready, or ready with warnings | Nothing blocks the import. |
| 2 | blocked | At least one blocker. |
| 3 | invalid | Part of the input could not be read or trusted. |
| 1 | none | The command could not run: bad flags, no database, unknown tenant, `--out` already holds a report, or the report can't be written. |

The verdict is invalid if any item is invalid, otherwise blocked if any
blocker, otherwise ready with warnings if any warning, otherwise ready. Without
metadata the verdict is at best ready with warnings.

## Read the report

`report.md` is for people. It has a headline, a table of counts, then:

1. **Blockers.** Each says what happens after a load and links to its reason
   code.
2. **Invalid input**, only when there is some.
3. **Warnings.**
4. **Supported.** What loads cleanly, as counts per area and type.
5. **Notes**, only when there is something to note. Info items that are not
   plain supported, such as columns whose values are dropped. Counts only.
6. **Share this summary.**

A blocker means the org would behave differently, or data would be lost. A
warning means something visible changes but behavior and data are kept.

`report.json` holds every item. Each has an area (`bundle`, `metadata`, `data`
or `file`), a type, a name, a classification, a severity, a reason code, a
message and, where it fits, a row count and up to five row numbers. Every
item also has `exampleIds` and `notEvaluated`, which only validation rules
fill: for `validation-rule-rejects-rows`, `exampleIds` lists up to five source
record IDs of the refused rows (null otherwise), and `notEvaluated` counts the
rows skipped because a column the rule reads holds a value the field cannot
take (0 otherwise). The
classifications are supported, storedNotEnforced, absent, inaccessible,
unsupported and invalid. The format is `salescompel-dry-run-report`, version 1.
Two runs on the same input differ only in `generatedAt`.

The summary on the terminal gives the verdict, the counts, the five most common
blockers and the report paths.

## Privacy

Neither report holds a record value, file content or cell. Rows are named by
number and counted. The one exception is `validation-rule-rejects-rows`, which
names up to five refused rows by their source record ID. Names of objects, fields and metadata components do appear in
the reports, so don't post the full report publicly if those names are private.

The **Share this summary** block, and the `shareable` and `shareableNames` keys
of `report.json`, hold counts per reason code and the verdict. `shareableNames`
adds the standard Salesforce object names behind `object-absent` and the
metadata type names behind `type-not-reviewed`, such as `Case` or
`WaveDashboard`. A name with an underscore, which covers every custom object
and namespace, is never included. They hold no custom names, paths, tenant or
values, so they are safe to paste into a
[dry-run blockers issue](https://github.com/occupysaas/salescompel/issues/new?template=dry-run-blockers.yml).
The project ranks its roadmap by these reports
([how](../plans/2026-12-12-parity-roadmap-and-estimates.md#how-demand-sets-the-order)).

## What it does not check

- A lookup that points at a row in no file (Plan 45 checks this).
- Whether the code or automation, once stored, would have done what you want.
  The report only says it won't run.
- Anything the input doesn't contain. Objects in the metadata with no CSV are
  not reported, because an export lets people pick objects.
- The report is in English only.
- Attachments and files. SalesCompel has no Attachment or ContentVersion
  object yet, so an export with binaries gets `object-absent` blockers for
  them until Plan 45 adds the objects (gap G44-08 in
  [the Plan 44 compat report](../compat/plan-44-dry-run-report.md#gaps)).

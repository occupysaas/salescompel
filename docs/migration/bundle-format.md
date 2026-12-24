# SalesCompel bundle format, version 1.1

A bundle is one portable package of an org's metadata, data and files. The
[dry run](dry-run.md), the [load](load.md) and the [reconciliation](reconcile.md)
read it. [Connected extraction](extract.md) and the [tenant export](export.md)
write it. This page is for anyone building a bundle themselves.

A bundle is a folder, or a ZIP of that folder with the same layout at its root:

```text
manifest.json
metadata/            Metadata API format: package.xml and type folders
data/<Object>.csv    one file per object
files/<sha256>       binaries, named by the SHA-256 of their content
deleted/<Object>.csv delta bundles only: the records deleted (1.1)
```

Nothing else is allowed at the top level. An entry outside these five places
gives a `folder-unknown` warning and is ignored.

Version 1.1 adds [delta bundles](#delta-bundles-version-11). The `version`
key stays `1`: a 1.1 bundle that is not a delta is a valid version 1 bundle
with one more optional key.

## manifest.json

```json
{
  "format": "salescompel-bundle",
  "version": 1,
  "createdAt": "2026-01-01T00:00:00Z",
  "source": {
    "kind": "salesforce",
    "apiVersion": "65.0",
    "edition": "Professional",
    "namespace": "",
    "orgId": "<18-character org ID>"
  },
  "files": [
    {"path": "data/Account.csv", "sha256": "<hex>", "size": 1234},
    {"path": "files/<hex>", "sha256": "<hex>", "size": 99}
  ],
  "inaccessible": [
    {"object": "Account", "field": "Secret__c", "reason": "field not visible to the extracting user"}
  ]
}
```

| Key | Rule |
| --- | --- |
| `format` | Must be exactly `salescompel-bundle`. |
| `version` | Must be `1`. A higher number is invalid, and the message names the highest version the build reads. |
| `createdAt` | Informational. |
| `source.kind` | `salesforce` or `salescompel`. |
| `source.apiVersion`, `edition` | Informational. |
| `source.orgId` | Optional. The source org's ID. `import load` uses it as the default `--source-org`. |
| `source.namespace` | The org's own package namespace, if it has one. The dry run uses it like `--namespace`. |
| `coveredUntil` | Optional (1.1). The source's time when the extraction began, cut to the minute, as `YYYY-MM-DDTHH:MM:SSZ`. Changes made after it may be missing. A bundle without it is covered up to `createdAt`. A later delta starts here. |
| `delta` | Optional (1.1). Present on a delta bundle only; see below. |
| `files` | Every file under `metadata/`, `data/`, `files/` and `deleted/` must be listed with its lowercase hex SHA-256 and its size in bytes. `manifest.json` is not listed. |
| `inaccessible` | What the extractor could not read. Each entry becomes an `extractor-inaccessible` warning. `field` may be empty for a whole object. `reason` is shown in the report. Optional keys: `area` (`data`, `metadata` or `files`; absent means `data`), `type` and `name` (a metadata component, e.g. `ApexClass` and its name; both may be empty when the source does not name the component), and `count` (rows or files affected, for `files`). |

Unknown keys are ignored, so a later minor revision can add optional keys.

## What makes a bundle invalid

| Problem | Code |
| --- | --- |
| `manifest.json` not valid: not JSON, wrong `format`, or `version` above 1 | `manifest-invalid` |
| A listed file is not in the bundle | `file-missing` |
| A file under `metadata/`, `data/`, `files/` or `deleted/` is not listed | `file-unlisted` |
| `delta.since` is not a time | `manifest-invalid` |
| A file's size or SHA-256 differs from the manifest | `hash-mismatch` |
| An unsafe or case-colliding path, a bad ZIP, an oversized entry | `path-unsafe`, `path-duplicate`, `archive-corrupt`, `size-limit` |

A bundle can't be passed together with other inputs or with `--metadata`.

## metadata/

The folder holds what `sf project retrieve start --target-metadata-dir`
writes inside its ZIP: `package.xml` and the type folders (`objects/`,
`classes/`, `flows/` and so on), with no extra top folder. Include everything
the org has. The dry run reads the files, not the `package.xml`, to decide
what exists, so a narrow manifest can't hide a component. Plan 35's limits
apply: 39 MB compressed, 400 MB uncompressed and 10,000 files.

## data/

One `<Object>.csv` per object, named by the object's API name (`Account.csv`,
`My_Object__c.csv`). The rules for every CSV:

- UTF-8, with or without a byte order mark. No NUL bytes.
- RFC 4180 quoting. Every row has the same column count. The first row is the
  header of field API names. A header may not repeat a name (any case) or be
  blank.
- Booleans are `true` and `false`. An empty cell is null.
- Dates are `YYYY-MM-DD`. Datetimes are `YYYY-MM-DDTHH:MM:SS.000Z`. The reader
  also accepts `+0000` in place of `Z`.
- Line endings are LF or CRLF. Cells may be all quoted or quoted only when
  needed.
- An object with no rows is a file with only its header, or a zero-byte file.

## files/ and the file link

Name each binary `files/<sha256>`, where the name is the SHA-256 of the
content. Link rows to binaries with an extra column named
`SalesCompelFileSha256`:

- `data/ContentVersion.csv` and `data/Attachment.csv` carry it. The cell holds
  the hash of that row's binary.
- A row with an empty cell has no binary and gives `file-missing`, except a
  ContentVersion row that holds a link in `ContentUrl`, which expects none.
- A file that no row refers to gives a `file-orphan` warning.
- A Salesforce export does not have the column. It uses `Attachments/<Id>` and
  `ContentVersion/<Id>` instead.

The extra column is not a field and is not reported as one.

## Delta bundles (version 1.1)

A delta bundle holds what changed in the source during a time span, not the
whole org. `salescompel extract --since` writes one. Its manifest carries a
`delta` key:

```json
{
  "coveredUntil": "2026-12-19T10:00:00Z",
  "delta": {
    "since": "2026-12-18T09:00:00Z",
    "base": {
      "createdAt": "2026-12-18T09:00:10Z",
      "orgId": "<18-character org ID>",
      "manifestSha256": "<hex>"
    },
    "fullObjects": ["Note__c"],
    "deletionGaps": [
      {"object": "Contact", "reason": "purged", "availableFrom": "2026-12-12T00:00:00Z"}
    ]
  }
}
```

| Key | Rule |
| --- | --- |
| `delta.since` | Required. The start of the span. With `coveredUntil` it is the span the delta stands for. The writer reads a little before `since` so that nothing is missed, which means a delta can repeat rows an earlier bundle already has. A repeated row is the same record, to be applied by its `Id`. |
| `delta.base` | The bundle the delta continues: its `createdAt`, its `source.orgId` and the SHA-256 of its `manifest.json`. Absent when the delta was started from a time, not a bundle. A delta may be the base of the next delta. |
| `delta.fullObjects` | Objects whose `data/` file holds every record, because the object has no modification stamp. |
| `delta.objectSince` | Optional. Objects whose span starts before `since`, because the bundle the delta continues could not read them or list all their deletions: object name to start time. An empty time means the `data/` file holds every record and no deletions are listed, because the bundle it continues holds none of the object's records. |
| `delta.deletionGaps` | Objects whose deletions may be incomplete. `reason` is `retention` (the span begins before the source lists deletions), `purged` (the source's list begins later than asked), `not-replicateable` (the source never lists deletions for the object), `not-settled` (the source's list had not reached the span yet) or the source's error code. After an error code, `deleted/` may still hold the part that was listed. `availableFrom` is where the listed deletions begin, when the source said. |

In a delta bundle:

- `data/<Object>.csv` holds only the records created or changed in the span,
  whole, with the same columns as in a full bundle. An object with no changed
  record still has its header-only file. Objects in `fullObjects` are complete.
- `deleted/<Object>.csv` lists the records deleted in the span. Its columns
  are `Id` and `DeletedDate` (a datetime, or empty when the source gave none),
  sorted by `Id`. An object with no deletions has no file. The CSV rules of
  `data/` apply.
- `files/` holds the binaries of the changed Attachment and ContentVersion
  rows only.
- `metadata/` is a full copy, as in a full bundle.
- A record that was changed and then deleted in the span is only in
  `deleted/`. A record that was deleted and restored is only in `data/`.

A reader older than 1.1 does not know `deleted/`. It reports a delta that
lists deletions as invalid (`file-missing`), so it can't ignore them without
saying so.

## Left out of version 1

`schema/` and `identity/` folders, sketched in the earlier roadmap, are not
part of version 1. A later revision adds them as optional folders if needed.

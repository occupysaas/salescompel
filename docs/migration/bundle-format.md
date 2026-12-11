# SalesCompel bundle format, version 1

A bundle is one portable package of an org's metadata, data and files. The
[dry run](dry-run.md) reads it today. Plan 47 (connected extraction) writes it.
This page is for the person building that writer.

A bundle is a folder, or a ZIP of that folder with the same layout at its root:

```text
manifest.json
metadata/            Metadata API format: package.xml and type folders
data/<Object>.csv    one file per object
files/<sha256>       binaries, named by the SHA-256 of their content
```

Nothing else is allowed at the top level. An entry outside these four places
gives a `folder-unknown` warning and is ignored.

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
| `files` | Every file under `metadata/`, `data/` and `files/` must be listed with its lowercase hex SHA-256 and its size in bytes. `manifest.json` is not listed. |
| `inaccessible` | What the extractor could not read. Each entry becomes an `extractor-inaccessible` warning. `field` may be empty for a whole object. `reason` is shown in the report. Optional keys: `area` (`data`, `metadata` or `files`; absent means `data`), `type` and `name` (a metadata component, e.g. `ApexClass` and its name; both may be empty when the source does not name the component), and `count` (rows or files affected, for `files`). |

Unknown keys are ignored, so a later minor revision can add optional keys.

## What makes a bundle invalid

| Problem | Code |
| --- | --- |
| `manifest.json` not valid: not JSON, wrong `format`, or `version` above 1 | `manifest-invalid` |
| A listed file is not in the bundle | `file-missing` |
| A file under `metadata/`, `data/` or `files/` is not listed | `file-unlisted` |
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

## Left out of version 1

`schema/` and `identity/` folders, sketched in the earlier roadmap, are not
part of version 1. A later revision adds them as optional folders if needed.

# Migration

## ADDED Requirements

### Requirement: Extract command

SalesCompel SHALL provide `salescompel extract --out DIR [--instance-url URL | --sf-org ALIAS] [--api-version 65.0] [--objects A,B,...] [--no-data] [--no-metadata] [--no-files] [--force]`. The token SHALL come from `SALESCOMPEL_SOURCE_TOKEN`, or with `--sf-org` from `sf org display --target-org ALIAS --json`; exactly one way SHALL be given. `--instance-url` SHALL be `https://`, except `http://127.0.0.1` and `http://localhost` on any port. The command SHALL write into `DIR.partial` and rename it to `DIR` on success, SHALL refuse a non-empty `DIR` without `--force`, SHALL send only read requests to the source, SHALL NOT need a database, and SHALL NOT print or store the token. It SHALL exit 0 when a bundle was written and 1 when none was.

#### Scenario: Token expires

- **WHEN** the source answers 401 part-way through
- **THEN** the command exits 1 and neither `DIR` nor `DIR.partial` is left behind.

### Requirement: Data extraction

The extractor SHALL take every object that describe global marks `queryable`, minus the skip list (name suffixes `Share`, `History`, `Feed`, `ChangeEvent`, `__e`, `__mdt`, `__x`, `__b`, `Tag`, `__dlm`, `__dll`, `ViewStat`, `VoteStat`; objects whose `retrieveable` key is present and false; and the named telemetry and license objects in the compatibility record). For each it SHALL query every described field except `address`, `location` and `base64` fields, follow `nextRecordsUrl` until `done`, and write `data/<Object>.csv` with field API names in describe order, `true`/`false`, empty for null, numbers as their JSON text and dates and times as returned. An object whose query fails, or whose SOQL would exceed 100,000 characters, SHALL have no CSV and SHALL be listed in `inaccessible` with the API error code or `query too long` as the reason.

#### Scenario: Filter-required object

- **WHEN** an unfiltered query on ContentFolderItem returns 400 `MALFORMED_QUERY`
- **THEN** there is no `data/ContentFolderItem.csv` and `inaccessible` lists ContentFolderItem with reason `MALFORMED_QUERY`, and the run continues.

### Requirement: ContentDocumentLink

The extractor SHALL query ContentDocumentLink with `WHERE ContentDocumentId IN (...)` in batches of at most 200 ids taken from the extracted ContentVersion rows, each batch under the SOQL limit, appending to one `data/ContentDocumentLink.csv`. No other filter-required object SHALL be queried with a filter.

#### Scenario: Many documents

- **WHEN** ContentVersion yields 450 document ids
- **THEN** three queries are sent and one CSV holds every link row.

### Requirement: Files

The extractor SHALL download `sobjects/Attachment/<Id>/Body` for every Attachment row and `sobjects/ContentVersion/<Id>/VersionData` for every latest ContentVersion row without a `ContentUrl`, store each body once as `files/<sha256>`, and put the hash in a last column `SalesCompelFileSha256`. A failed download SHALL leave the cell empty and add one `inaccessible` entry per object and reason with `area` `files` and a `count`, carrying no record id.

#### Scenario: Missing body

- **WHEN** one body download returns 404
- **THEN** its hash cell is empty and `inaccessible` has an entry with area `files`, the object, and count 1.

### Requirement: Metadata

The extractor SHALL call `describeMetadata`, build one retrieve request with member `*` for every type not in folders, the `listMetadata` names for CustomObject, and the folders and their members for Report, Dashboard, Document and EmailTemplate, poll `checkRetrieveStatus` until done within a deadline, and unzip the result into `metadata/` without the `unpackaged/` top folder. A retrieve that fails on a limit SHALL be split into one retrieve per type and merged. Each retrieve message SHALL become an `inaccessible` entry with `area` `metadata` and the problem text as the reason. Unsafe zip paths SHALL be an error.

#### Scenario: Permission message

- **WHEN** the retrieve reports "You do not have the proper permissions to access QuickAction."
- **THEN** `inaccessible` has a metadata entry with that reason and the retrieved files are still written.

### Requirement: Manifest keys

Bundle v1 `inaccessible` entries SHALL accept the optional keys `area` (`data`, `metadata` or `files`; absent means `data`), `type`, `name` and `count`. The bundle reader SHALL keep them and the dry run SHALL report each entry in its area. Bundles without them SHALL read as before. The manifest SHALL set `source.kind` `salesforce`, `source.apiVersion`, `source.edition` from `Organization.OrganizationType` when readable, and `source.namespace` from `describeMetadata`. Folders SHALL be created with mode 0700 and files with 0600.

#### Scenario: Metadata entry in the dry run

- **WHEN** a bundle lists an `inaccessible` entry with `area` `metadata`, `type` `QuickAction`
- **THEN** the dry run reports it as an inaccessible warning in the metadata area for type QuickAction.

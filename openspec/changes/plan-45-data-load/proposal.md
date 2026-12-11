# Data load

## Why

The dry run (Plan 44) says what would carry over. Without a load, a team that decides to move still has to write its own importer, and the moved data loses its IDs, owners, dates and files, which breaks links, reports and trust.

## What Changes

Add `salescompel import load`, which takes the same inputs as the dry run (a SalesCompel bundle, Salesforce Data Export ZIPs or a folder of CSV files, plus optional metadata) and loads them into a tenant in dependency order, with source IDs kept, source owners and audit fields kept, files and notes loaded, and a resumable run with a `load-report.json` and `load-report.md` that hold no record values. Add a load mode on the records principal, reachable only from `internal/load`. Add Attachment, ContentDocument, ContentVersion and ContentDocumentLink with blob storage, blob download, base64 REST create and a read-only Notes & Attachments related list.

## Impact

A new operator command, a new package `internal/load`, a load mode in `internal/records`, a file store (`sc_files`), an ID map and run tables, and one forward-only migration. Delta loads, old-ID translation, multipart upload, app upload, a load page in the app and S3 storage are outside this change. The [compatibility record](../../../docs/compat/plan-45-data-load.md) gives the observation of the reference org, the decisions D45-01 to D45-12 and the gaps G45-01 onward.

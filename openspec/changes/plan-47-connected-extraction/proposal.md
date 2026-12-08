# Connected extraction

## Why

The dry run (Plan 44) needs a bundle, and the only ways to get one depend on steps the user runs by hand, one of which is a UI-only weekly export. A team leaving Salesforce needs one command that reads an org it authorizes and writes everything it can read into a SalesCompel bundle, listing whatever it could not read instead of silently leaving it out.

## What Changes

Add `salescompel extract`, which signs in with an access token (`SALESCOMPEL_SOURCE_TOKEN` and `--instance-url`, or `--sf-org` through `sf org display`), reads data through describe and paged SOQL queries, downloads Attachment and latest ContentVersion bodies, retrieves every metadata type through the SOAP Metadata API, and writes a bundle v1 folder through a new `bundle.Writer`. Entries in `inaccessible` gain optional `area`, `type`, `name` and `count` keys. The command only reads from the source and needs no database. It works against Salesforce and against SalesCompel itself.

## Impact

A new operator command, a new package `internal/extract`, a bundle writer in `internal/bundle`, and the optional `inaccessible` keys in the bundle reader and dry run. No schema change. Bulk API, resume, deltas, browser sign-in and ZIP output are outside this change. The [compatibility record](../../../docs/compat/plan-47-connected-extraction.md) gives the observation of the trial org, the skip list, decisions D47-01 to D47-24 and gaps G47-01 to G47-18.

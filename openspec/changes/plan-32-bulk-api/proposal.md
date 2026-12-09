# Bulk API 2.0

## Why

Data loaders, backup tools and migration scripts move records through Bulk API 2.0, not row by row through REST. SalesCompel has no Bulk API, so `sf data import bulk`, `sf data export bulk`, JSforce `bulk2` and simple-salesforce `bulk2` all fail. Plans 45 and 46 build on the same job machinery.

## What Changes

Ingest jobs (`insert`, `update`, `upsert`, `delete`, `hardDelete`) with CSV upload, close, abort, delete, status, list and the three result files; query jobs (`query`, `queryAll`) with paged CSV results; row-level partial success and the observed handling of malformed files; a generic upsert by external ID in the record service, also used by REST and Composite; a Postgres file store behind a storage interface; background workers inside `serve` and as `salescompel bulk worker`; 7-day retention; real values for the Bulk entries of `/limits`; an outbox table written in the same transaction as every job state change; candidate OpenAPI entries.

## Impact

A new `sc_bulk` schema and migration, a new package `internal/bulk`, HTTP handlers under `/services/data/vNN.N/jobs/`, a `bulk worker` command and a `--bulk-workers` flag on `serve`, changes to the record service (upsert) and to `/limits`. Bulk API 1.0, events, S3 storage, enforcement of Bulk limits, a setup page and assignment rules are outside this change. The [compatibility record](../../../docs/compat/plan-32-bulk-api.md) gives the observation of the trial org, decisions D32-01 to D32-36 and gaps G32-01 to G32-21.

# Bulk API 1.0

## Why

Data Loader's Bulk mode, Informatica, Jitterbit and older scripts use Bulk API
1.0 (`/services/async/`), not 2.0 (G32-16). Plan 92 needs it beside SOAP to run
Data Loader unmodified.

## What Changes

A 1.0 facade over the 2.0 engine under `/services/async/65.0/`:
`POST/GET /job`, `GET/POST /job/{id}`, `DELETE /job/{id}` (extension),
`POST/GET /job/{id}/batch`, `GET /job/{id}/batch/{batchId}`,
`GET .../request`, `GET .../result` and `GET .../result/{resultId}`, in XML and
JSON, with CSV, XML and JSON batch payloads, serial and parallel concurrency,
`X-SFDC-Session` authentication, and the 1.0 job and batch states and counters.
A 1.0 job is a marked row in `sc_bulk.jobs`; each batch is an ordinary 2.0 job
row run by the existing worker, so no migration is needed. 1.0 rows are hidden
from the 2.0 API but count toward the same daily limits.

## Impact

`internal/bulk` (mapping, isolation, serial promotion, conversion, results),
`internal/platform` (`http_bulk1*.go`, routing and session auth),
`api/candidate-openapi.yaml`, `docs/compat/plan-91-bulk-api-1.md` and
`docs/compatibility.md`. The [design](../../../docs/superpowers/specs/2026-12-22-plan-91-bulk-api-1-design.md)
and the [compatibility record](../../../docs/compat/plan-91-bulk-api-1.md) hold
the decisions and gaps. The 2.0 tables, worker and wire shapes do not change.

# Security review and hardening

## Why

The first release needs a security review with no open critical or high finding (roadmap §4). Today no request is ever refused for volume: the daily API allowance and the Bulk allowances are counted but not enforced, and nothing limits how often one client address can try credentials. No test takes the oldest accepted database layout through every migration and compares the result with a fresh install.

## What Changes

A whole-repository review fills a findings register in the [compatibility record](../../../docs/compat/plan-48-security-review.md); each confirmed finding is fixed in its own commit with a test. A new standard-library package `internal/ratelimit` provides token buckets with a bounded key set. `serve` throttles the unauthenticated routes that check a credential or store a row by client address, and authenticated requests by user, answering `429` with `Retry-After`. The request counter is sharded, and the daily API allowance, `DailyBulkApiBatches` and `DailyBulkV2QueryJobs` are enforced; the web app's own requests are not counted. Two tests take the oldest accepted layouts through every migration and compare schema and tenant with a fresh install. `SECURITY.md` is revised.

## Impact

One forward-only migration (shard column, two tenant settings), new `serve` flags (`--auth-rate`, `--auth-burst`, `--user-rate`, `--user-burst`, `--trusted-proxy`), two new `org set` variables, 403 and 429 answers in `api/candidate-openapi.yaml`, localized web messages for both refusals, and acceptance steps in CI. The Salesforce limit pages were read in a browser session on 2026-12-12: the `403 REQUEST_LIMIT_EXCEEDED` refusal is `documented`, the candidate keeps a UTC day where Salesforce documents a rolling 24 hours (G48-05), and what Bulk job creation answers over its allowance stays `assumed`. Decisions D48-01 to D48-18 and gaps G48-01 to G48-05 are in the record.

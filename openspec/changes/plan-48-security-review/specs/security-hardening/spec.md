# Security hardening

## ADDED Requirements

### Requirement: Token-bucket limiter

`internal/ratelimit` SHALL provide a limiter with a rate per second, a burst and a maximum number of keys, reading time only from a clock passed to it. A new key's bucket SHALL start full. A refused call SHALL return the time until one token exists, rounded up to a whole second. When a new key arrives at the key cap, the least recently used bucket SHALL be dropped. A clock that goes backwards SHALL add no tokens. A nil limiter SHALL allow every call.

#### Scenario: Burst, refill and cap

- **WHEN** a limiter with rate 1 per second and burst 3 is asked four times at `t0`, then twice at `t0+1s`, then four times at `t0+11s`
- **THEN** the first three calls are allowed and the fourth refused with a wait of 1 s; at `t0+1s` one is allowed and one refused; at `t0+11s` three are allowed and the fourth refused.

#### Scenario: Concurrent calls

- **WHEN** 8 goroutines call one key 1000 times each, with burst 100 and the clock fixed
- **THEN** exactly 100 calls are allowed.

### Requirement: Throttle by client address

`serve` SHALL ask an address limiter before the handlers of `GET` and `POST /services/oauth2/authorize`, `/services/oauth2/token`, `/services/oauth2/revoke`, `/services/oauth2/introspect`, `/candidate/session/callback`, `/candidate/session/token` and `/candidate/session/logout` run. Discovery, `authorize.css` and session start SHALL NOT be throttled. A refusal SHALL answer `429` with `Retry-After`, do no database work, and be the same whether or not the named user or tenant exists. The address SHALL be the connection's remote address, unless it lies in a trusted proxy range; then the rightmost `X-Forwarded-For` entry that is not trusted. A trusted range of `/0` SHALL be refused. A malformed entry, or none, SHALL give the remote address. An IPv6 address SHALL be keyed by its /64. The default SHALL be 300 per minute with a burst of 100; a rate of `0` SHALL turn the throttle off.

#### Scenario: Token endpoint over the address rate

- **WHEN** with burst 2 and rate 1 per minute one address sends three token requests with an unknown refresh token
- **THEN** the first two answer `invalid_grant`, the third answers `429` with `Retry-After: 60` and `error` `temporarily_unavailable`, and a request from another address answers `invalid_grant`.

#### Scenario: Forwarded address behind a trusted proxy

- **WHEN** the remote address is `127.0.0.1`, `127.0.0.0/8` is trusted and `X-Forwarded-For` is `198.51.100.1, 127.0.0.1`
- **THEN** the request is keyed by `198.51.100.1`.

#### Scenario: Untrusted header ignored

- **WHEN** the remote address is `203.0.113.7` and nothing is trusted
- **THEN** the request is keyed by `203.0.113.7` whatever `X-Forwarded-For` says.

### Requirement: Throttle by user

`serve` SHALL ask a user limiter, keyed by tenant and user, once per authenticated request under `/services/` and `/id/`. A refusal SHALL answer `429` with `Retry-After` and an error array with `errorCode` `REQUEST_LIMIT_EXCEEDED`, a SOAP call SHALL get a fault with that code, and a refused request SHALL NOT count toward `DailyApiRequests`. A request with an unknown token SHALL consume no user token. The default SHALL be 50 per second with a burst of 100.

#### Scenario: One user over the rate

- **WHEN** with burst 2 and rate 1 per second one user sends three requests at once
- **THEN** the third answers `429` with `Retry-After: 1`, the day's count is unchanged by it, and another user of the same tenant is served.

### Requirement: Sharded request counter

The day's request count of a tenant SHALL be kept in up to 16 rows, one picked at random per request and summed on read. Existing rows SHALL become shard 0 with their count. Row-level security on the table SHALL stay enabled and forced. `Sforce-Limit-Info` SHALL never decrease for requests sent one after another.

#### Scenario: Concurrent counts are exact

- **WHEN** 200 requests of one tenant are counted at once
- **THEN** the day's sum is exactly 200, more than one shard is used, and another tenant's sum is unchanged.

#### Scenario: Upgrade keeps the count

- **WHEN** a database with a usage row of 7 for today is migrated
- **THEN** the row is shard 0 with 7.

### Requirement: Daily API allowance enforced

A counted request SHALL be counted on arrival and, when the day's count passes the tenant's `DailyApiRequests`, SHALL answer `403` with `errorCode` `REQUEST_LIMIT_EXCEEDED` and `Sforce-Limit-Info` before any handler runs. Requests that overlap may not see each other's count, so as many as overlap at the maximum MAY pass it together. A request whose count fails SHALL answer `503 SERVER_UNAVAILABLE`. A Composite Batch SHALL count all its subrequests before any runs and SHALL be refused whole when that passes the maximum. Requests made with the web app client's token, and those `salescompel export` makes in-process, SHALL be neither counted nor refused.

#### Scenario: Fourth request over an allowance of 3

- **WHEN** a tenant with `DailyApiRequests` 3 sends four requests, the fourth a record create
- **THEN** the first three answer with `api-usage=1/3` to `3/3`, the fourth answers `403 REQUEST_LIMIT_EXCEEDED` with `api-usage=4/3`, no record is created, and another tenant is served.

#### Scenario: Web app not counted

- **WHEN** ten requests are sent with a token of the web app client
- **THEN** all are served and the day's count does not change.

#### Scenario: Batch refused whole

- **WHEN** at a count of 1 of 3 a Composite Batch of 3 subrequests is sent
- **THEN** it is refused and none of its subrequests runs.

### Requirement: Bulk daily allowances enforced

Creating a Bulk query job when the 24 hours before now already hold the tenant's maximum of query jobs, or an ingest job when that window's batch count has reached its maximum, SHALL be refused with `403` `REQUEST_LIMIT_EXCEEDED`. Jobs already accepted SHALL finish. The maxima SHALL be tenant settings, defaulting to the values `/limits` reports today, and `/limits` SHALL report the same maxima. A failed usage query SHALL answer `503 SERVER_UNAVAILABLE`.

#### Scenario: Third query job over a maximum of 2

- **WHEN** a tenant with a query-job maximum of 2 creates three query jobs
- **THEN** the third is refused, and `/limits` shows `DailyBulkV2QueryJobs` with `Max` 2 and `Remaining` 0; 24 hours and one second later a new job is accepted.

### Requirement: Oldest layouts upgrade to the fresh schema

Each database layout the code still accepts as a legacy baseline, built with plain SQL and holding two tenants with rows, SHALL after all migrations have the same schema fingerprint as a fresh install: tables with their row-level-security flags, columns without their position, constraints, indexes, policies, grants, functions, triggers, sequences, enum types and the applied migrations. Allowed differences SHALL be listed in the test with a reason each, and an entry that matches nothing SHALL fail the test. The rows put in before the upgrade SHALL still exist.

#### Scenario: A dropped index is named

- **WHEN** an index is dropped from the upgraded database before the comparison
- **THEN** the test fails and names that index.

### Requirement: A baseline tenant equals a new tenant

A tenant created on the legacy baseline SHALL, after all migrations, equal a newly provisioned tenant for every catalog object: global and object describe, layouts, built-in list views, object and field grants per profile, sharing defaults, record types and settings, apart from ids, tenant ids, timestamps and generated physical names. Its records SHALL be readable by SOQL and writable through the handler.

#### Scenario: Old tenant works after the upgrade

- **WHEN** the baseline tenant's administrator queries its seeded account and contact and creates, updates and deletes a record
- **THEN** every call succeeds.

# Plan 88 — SOAP login, describe and queries

Issue: [#184](https://github.com/occupysaas/salescompel/issues/184)

## Track and dependencies

- **Track:** L — SOAP and Data Loader
- **Size:** Full (needs its own design first)
- **Needs:** none open
- **Roadmap:** §5 item 7 ([#91](https://github.com/occupysaas/salescompel/issues/91)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Older integrations, Data Loader and many ETL tools still log in and read through the partner SOAP API. SalesCompel's partner endpoint serves only `undelete`, `emptyRecycleBin`, `getDeleted` and `getUpdated` with an OAuth token as the session (D30-28), so these clients can't even log in.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `login` with a username, password and security token, returning a session id and server URL that every SalesCompel API accepts, and `logout`.
- `getUserInfo`, `getServerTimestamp`, `describeGlobal`, `describeSObject`, `describeSObjects` and `describeLayout`, from the same catalog as REST describe.
- `query`, `queryAll`, `queryMore` and `retrieve`, on the SOQL engine with its query locators.
- The partner WSDL served for download, generated from what SalesCompel implements.
- `CallOptions`, `QueryOptions` and `SessionHeader` handling, and the API usage count on SOAP calls.

## Out of scope

- Writes (Plan 89).
- The enterprise WSDL and endpoint (Plan 90).
- SAML and delegated authentication.

## Code areas

Likely to touch:

- `internal/platform` (`http_soap_*.go`), `internal/mdapi` (SOAP envelope parsing)
- `internal/soql`, `internal/policy`
- `api/candidate-openapi.yaml` (where a REST twin exists)
- `docs/compat/plan-88-soap-login-describe-query.md`

## Risks

- Password login reaches the login throttles and the OAuth-only tenant setting from Plan 48: the design must say which tenants allow it and how lockout works.
- SOAP captures need a usable session id (G30-01, G47-02): plan Task 1 around that.

## Decisions needed

- Whether a SOAP session id is an access token or its own kind of session, and how long it lives.
- How the WSDL is produced and kept in step with the catalog.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Parse and write envelopes, headers and faults without a database, as parallel table tests.
- One tenant serves the describe and query cases. Lower the batch size through a seam to test `queryMore`, instead of creating thousands of records.
- Add one client journey to acceptance. Header variations stay in Go.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-88-soap-login-describe-query-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-88-soap-login-describe-query.md`
5. OpenSpec change: `openspec/changes/plan-88-soap-login-describe-query/`
6. Branch on your fork: `plan-88-soap-login-describe-query`. The pull request says `Closes #<issue>`.

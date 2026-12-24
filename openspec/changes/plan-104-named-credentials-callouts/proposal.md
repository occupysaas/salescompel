# Change: plan-104-named-credentials-callouts

## Why

Named Credentials are stored and do nothing (`integration-not-run`). A legacy credential's `<password>` is kept as raw metadata, so it sits in the database in plain text, in retrieve and export zips, and comes back on every retrieve. Flows, External Services (Plan 105) and Apex callouts (Plan 119) need one safe way to call an outside endpoint.

## What Changes

- **Credentials as metadata.** Named Credentials (current and legacy) and External Credentials deploy, retrieve and delete through the Metadata API from their own tables, and are managed in Setup. Unsupported parts are refused on deploy. Remote Site Settings deploy and retrieve, stored but not enforced.
- **Secrets.** Sealed with AES-256-GCM under an operator key (`SALESCOMPEL_CREDENTIAL_KEYS`), reached only through the identity login, never retrieved, returned, logged or shown again. A rotation command re-seals them. Legacy passwords stored before this change are converted once.
- **Access.** A user's callout uses a named principal only when the principal's permission set is assigned to them or an `externalCredentialPrincipalAccesses` entry of one of their permission sets or their profile grants it.
- **Callout runtime.** One package builds the request from a credential, adds headers and authorization (Basic, legacy password, OAuth client credentials), and calls out under an address rule (public unicast only, plus `SALESCOMPEL_CALLOUT_ALLOW`), without redirects or proxies, within timeouts and size, count and concurrency limits.
- **Formulas.** `$Credential`, a Blob type, BLOB and BASE64ENCODE for credential header formulas only, evaluated in Go.

The [compatibility record](../../../docs/compat/plan-104-named-credentials-callouts.md) holds the sources, decisions D104-01…40 and gaps G104-01…22, and says which are documented and which assumed. The [design](../../../docs/superpowers/specs/2026-12-24-plan-104-named-credentials-callouts-design.md) and the [implementation plan](../../../docs/superpowers/plans/2026-12-24-plan-104-named-credentials-callouts.md) hold the details. Decided on 2026-12-24: secrets in the database under an operator key, public addresses plus an allowlist, and the credential kinds listed in D104-16. The flow HTTP Callout action waits for the maintainer's answer on #200.

## Capabilities

### New Capabilities

- `named-credentials` stores Named and External Credentials, their secrets and principal access, and moves them through the Metadata API and Setup.
- `callouts` sends an HTTP request through a Named Credential under the address rule and the limits.

## Impact

- **Storage:** a migration with seven `sc_setup` tables; `credential_secrets` is granted to the identity login only.
- **Metadata:** appliers for `ExternalCredential` and `NamedCredential`, generated retrieve, principal access entries in permission sets and profiles, dry-run codes `credential-part-unsupported` and `credential-secrets-needed`.
- **Code:** new packages `internal/credkeys`, `internal/credentials`, `internal/callout`; changes in `internal/formula`, `internal/metadeploy`, `internal/dryrun`, `internal/platform`.
- **API:** Setup endpoints under `candidate/`.
- **Operators:** `SALESCOMPEL_CREDENTIAL_KEYS` or `SALESCOMPEL_CREDENTIAL_KEYS_FILE`, `SALESCOMPEL_CALLOUT_ALLOW`, `salescompel admin rotate-credential-keys`.
- **Also:** a Setup page with two tabs, five locales, client coverage, the deployment and compatibility pages.

Out of scope:
- Per-user principals and `UserExternalCredential`; protocols AwsSv4, Jwt, JwtExchange and browser OAuth flows; `parameterGroup`.
- Client, signing and custom CA certificates; `PrivateEndpoint`; External Auth Identity Providers.
- Connect REST `named-credentials` resources; HASH, HMAC, SIGN and their relatives.
- External Service registrations (Plan 105); Apex callouts and Remote Site Setting enforcement (Plan 119); outgoing proxies; a Setup editor for Remote Site Settings.

# Plan 104 — Named and External Credentials and HTTP callouts: design

Status: draft, 2026-12-24. Issue [#200](https://github.com/occupysaas/salescompel/issues/200).
The flow action part ("Flow HTTP Callout" below) waits for the maintainer's
answer on #200; everything else here does not depend on it.

## Why

Named Credentials are stored and do nothing (`integration-not-run`). Flows,
External Services (Plan 105) and Apex callouts (Plan 119) need one safe way to
call an outside endpoint: an address an admin set, credentials the server
keeps secret, and limits that stop a slow or hostile endpoint from hurting the
server.

A Named Credential deployed today is kept as raw metadata
(`metadeploy/stored.go`) and retrieved byte for byte (`generate.go`), so a
legacy `<password>` in a deployed bundle sits in the database in plain text,
in retrieve and export zips, and comes back on every retrieve. This plan ends
that.

## Goals

- Named Credentials (current and legacy) and External Credentials deploy,
  retrieve and delete through the Metadata API, and are managed in Setup.
  Remote Site Settings deploy and retrieve.
- Secrets are stored encrypted and are never retrieved, returned, logged or
  shown again.
- A user's callout uses a principal only when the user has access to it.
- One callout runtime with timeouts, size, count and concurrency limits, and
  an address rule that keeps callouts off the server's own network.
- The flow HTTP Callout action calls out through it, after commit (subject to
  the answer on #200).

## Not in this plan

Per-user principals and `UserExternalCredential`; protocols AwsSv4, Jwt,
JwtExchange and browser OAuth flows; `parameterGroup` (dynamic scopes);
client, signing and custom CA certificates; `PrivateEndpoint` and Outbound
Network Connections; External Auth Identity Providers; the Connect REST
`named-credentials` resources; the formula functions HASH, HMAC, SIGN and
their relatives; OpenAPI-based External Service registrations (Plan 105);
Apex callouts and what Remote Site Settings allow there (Plan 119); outgoing
proxies; a Setup editor for Remote Site Settings. Each is a gap in the record,
refused on deploy where a bundle can carry it.

## Sources

Public Salesforce documentation, read 2026-12-24 (the pages showed API 69.0):
Metadata API `NamedCredential`, `ExternalCredential`, `RemoteSiteSetting`;
Help "Named Credentials", "External Credentials", "Enable External Credential
Principals", "Named credential formula functions", "Custom headers",
"Considerations"; Apex Developer Guide "Callout limits and timeouts"; Help,
release notes and Trailhead on Flow Builder's HTTP Callout. The record lists
the URLs. No trial org is authorized, so Task 1 marks each claim `documented`
or `assumed` and lists what an observation should check. Below, *(assumed)*
marks a choice the documentation does not settle; everything else unmarked
is documented.

## Approaches

Secrets (decided by the Director, 2026-12-24):

| | Trade-off |
| --- | --- |
| **A. AES-256-GCM in the database, key in the server's environment** (chosen) | Admins enter secrets in Setup; a database copy alone reveals nothing. The operator must keep the key. |
| B. Setup stores the name of an environment variable | No crypto, but admins can't set secrets, which the brief asks for. |
| C. `pgcrypto` | The key travels in SQL text and can reach database logs. |

Addresses (decided by the Director, 2026-12-24):

| | Trade-off |
| --- | --- |
| **A. Public addresses only, plus an operator allowlist** (chosen) | Matches Salesforce, whose callouts reach the public internet. Private hosts need the operator. |
| B. Nothing until the operator lists hosts | Safest, but nothing works out of the box. |
| C. Everything | Any admin could reach the server's internal network. |

Credential kinds (decided by the Director, 2026-12-24): the current model
with named principals and protocols `NoAuthentication`, `Basic`, `Custom` and
`Oauth` with client credentials; legacy Named Credentials with principal type
`Anonymous` or `NamedUser` and protocol `NoAuthentication` or `Password`.

## Metadata

**NamedCredential** (`namedCredentials/*.namedCredential`).
`namedCredentialType` `SecuredEndpoint` or `Legacy`; any other is refused.
Fields kept: `label`, `description`, `calloutStatus` (default `Enabled`),
`generateAuthorizationHeader` (default true), `allowMergeFieldsInHeader` and
`allowMergeFieldsInBody` (default false).
Parameters of a `SecuredEndpoint`: `Url` (one, required, a path but no
query), `Authentication` (one, naming an External Credential),
`HttpHeader` (name, formula value, `sequenceNumber`), and
`AllowedManagedPackageNamespaces` and `ManagedByNamespace` (stored and
retrieved, no effect: there are no managed packages). `ClientCertificate`
and `OutboundNetworkConnection` are refused.
A `Legacy` credential keeps `endpoint`, `principalType`, `protocol` and
`username`, and accepts `password` on deploy (encrypted on the way in, see
Secrets). Other protocols, `PerUser`, and the `oauth*`, `jwt*`, `aws*` and
certificate fields are refused. A legacy `http://` endpoint is stored; a
callout to it fails unless the operator allowlists the host.

**ExternalCredential** (`externalCredentials/*.externalCredential`).
`authenticationProtocol` `NoAuthentication`, `Basic`, `Custom` or `Oauth`;
others refused. Parameters:
- `NamedPrincipal`: name, `sequenceNumber` (lower first when a user has
  several), and `principal`, a permission set whose users may use it. It is
  kept as a permission set name and resolved when access is checked, so a
  deploy never fails on it and the deploy order has no cycle. A name that
  matches no permission set grants nothing; deleting or renaming the
  permission set has the same effect *(assumed)*.
- `AuthHeader`: name, formula value, `sequenceNumber` (`Custom` only).
- `AuthParameter`: a non-secret setting of the credential, such as a region.
- `AuthProtocolVariant`: `ClientCredentialsClientSecret` or
  `ClientCredentialsClientSecretBasic` (`Oauth` only, required) *(assumed:
  the values come from the ConnectApi credential input, not from the
  Metadata API page)*.
- `AuthProviderUrl`: the token endpoint (`Oauth` only, required) *(assumed)*.
- `AdditionalRefreshStatusCode`: statuses that, besides 401, make the
  runtime fetch a new token.
`PerUserPrincipal`, `parameterGroup` and the other types are refused.

**RemoteSiteSetting** (`remoteSiteSettings/*.remoteSite`): `url`, `isActive`,
`disableProtocolSecurity`, `description`. Callouts through a Named Credential
don't need one, and every callout in this plan goes through a Named
Credential. So they stay on the existing stored-bytes path, are deployed and
retrieved, reported stored but not enforced, and have no table or Setup
editor. A Remote Site Setting never opens an
address that the address rule refuses, and `disableProtocolSecurity` never
turns off certificate checks.

**Principal access.** A user may use a principal when the principal's
`principal` permission set is assigned to the user, or when one of the
user's permission sets or the profile has an `externalCredentialPrincipalAccesses`
entry (`enabled`, `externalCredentialPrincipal` written
`<ExternalCredential>-<Principal>`) for it. The element and value names are
*(assumed)* until Task 1 confirms them: Help shows the label "External
Credential Principal Access" and entries named `ExternalCredential -
PrincipalName`. The entries get a merge identity in `mdapi/tree.go`, a live
source with a scope rule in `generate_permissions.go` (in scope when the
External Credential is), and delete handling. Entries deployed before this
plan, kept in permission set remainders, are moved into the access table by
the conversion below, so they are enforced and a revoked one can't return
from the remainder.

**Deploy order.** ExternalCredential ranks before NamedCredential, and both
before PermissionSet and Profile (`metadeploy/engine.go`), so a bundle that
holds all of them deploys in one go.

**Each type has its own tables and appliers**, modelled on `AssignmentRules`.
Secrets are taken out of the parsed tree before anything is stored: the
component bytes, the remainder, the digest and the job's messages never hold
them. These types are therefore kept out of the generic remainder line in
`validate.go`, and write their own stripped remainder. Retrieve is generated
from the tables merged with that remainder, as permissions are
(`generate.go`), so Setup edits show up and no secret can. Export uses the
same path.

**Redeploy** *(assumed, all four)*.
- A deploy without `<password>` (a retrieve sent back) keeps the stored
  secret.
- A principal that a redeploy drops loses its secrets and its access rows.
- A change of `authenticationProtocol` clears the principals' secrets, and
  the deploy result says so.
- Deleting an External Credential that a Named Credential still names is
  refused *(assumed)*. Deleting one also deletes its principals, their
  secrets and their access rows.

**Dry run** (`dryrun/rules.go`). `NamedCredential` leaves
`integration-not-run`, and `ExternalCredential` (today `type-not-reviewed`)
joins it in a rule that names the refused parts above. `RemoteSiteSetting`
becomes stored but not enforced.

**Rows stored before this plan.** The metadata worker converts them once
when it starts, before it claims jobs (it runs as the owner; `serve` can't
write these tables). For each organization, in one transaction:
- parse stored NamedCredential and ExternalCredential components and
  permission set entries into the new tables, and write the stripped
  remainder that retrieve merges, so nothing outside the model is lost;
- encrypt a legacy `password` and remove it from the stored bytes;
- clear the zip of every finished retrieve job with a file of these types
  (found by its folder, its suffix or its root element, at any path) that
  is not in the form a retrieve since this plan writes (without secret
  elements, and with URLs without a user name, password, query or
  fragment), so zips retrieved since stay (deploy zips are already cleared
  when a job ends).

A component that is refused, or names an External Credential that isn't
there, is kept with its secret elements emptied and its URLs without a
user name, password, query or fragment, and named in the warning. One
that emptying would let a later run convert into something else (refused
only for an emptied value, or with a URL value changed) is dropped and
named instead. A component that can't be read is dropped and named. A component whose
conversion meets a data error is rolled back and kept the same way; a
permission set or profile whose entries meet one stays as it is; both are
named. Any other error fails the organization's run and empties nothing.
A stored access entry is dropped and named when its External Credential
is not in the table (also when it is still a stored component, refused or
failed), the principal is missing, or its permission set or profile is
missing; each entry applied is named as well. A tenant whose conversion
fails is logged and converted at the next start; the worker still starts.

`salescompel import`, which deploys in its own process, runs the same
conversion first, for its own organization, and stops when it fails. The
conversion is idempotent. Without a key it still fills
the tables, leaves each password in the stored bytes, logs one warning per
organization naming the credential (never the value), and the credential
can't be used until a key is set and the conversion runs again. Retrieve and
export strip `password` from stored bytes in any case *(assumed: the
documentation doesn't say whether a retrieve returns it)*. Until an
organization is converted, Setup refuses to create, change or delete a
credential whose name a stored component already uses (D104-50).

## Secrets

Secrets are: a legacy credential's password; a `Basic` principal's username
and password; a `Custom` principal's authentication parameters; an `Oauth`
principal's client ID and client secret. Per the documentation they are not
metadata. They are entered in Setup, apart from a legacy `password`, which
a deploy may also carry.

- **Key.** `SALESCOMPEL_CREDENTIAL_KEYS` (or `SALESCOMPEL_CREDENTIAL_KEYS_FILE`,
  naming a file that holds the same value) lists one or more keys,
  `<id>:<base64>`, comma-separated. The first key encrypts; all decrypt.
  Ids are 1–32 of `[A-Za-z0-9_-]` and unique, and each key decodes, as
  standard base64, to exactly 32 bytes. Anything else stops start-up with a
  message that names the variable, never the value. `serve` (with its
  scheduler workers), the metadata worker, `salescompel import` and the
  rotation command read it. Unset means no
  secrets: saving or deploying one is refused with a message that names the
  variable, and a callout that needs one fails.
- **Encryption.** AES-256-GCM with a fresh random 12-byte nonce per write,
  and the key id stored beside the ciphertext. The additional data binds the
  organization id, the row id of the owning credential or principal, and
  the parameter name. A rename keeps it valid; a ciphertext copied to
  another row, or to a credential created later under the same name, fails
  to open.
- **Rotation.** `salescompel admin rotate-credential-keys` re-encrypts every
  secret with the first key, in batches, and updates a row only if it
  hasn't changed since it was read. It reports counts per key id. The
  deployment guide gives the order: give every process the new list,
  restart them, rotate, check that no row uses the old id, then drop the old
  key. It also says to back the key up, and that backups from before this
  plan may hold legacy passwords in plain text.
- **Never shown.** No API response, retrieve, export, describe, SOQL,
  history row, deploy message, error or log line carries a secret. Setup
  shows "Set" or "Not set" and lets an admin replace or clear a value.
  Secrets are kept in a table that is no sObject. A decrypted value lives
  only for the call that needs it.
- **Who.** Viewing and editing credentials needs ModifyAllData, as the other
  Setup pages do. "Customize Application", "Manage Named Credentials" and
  "View Setup and Configuration" are not system permissions here yet (gap).
  Salesforce also asks the calling user for an object permission on
  `UserExternalCredential` (gap: no such object here).

## Callout runtime

A new package, `internal/callout`. It takes the organization, the running
user, a credential name, method, path, query, headers, body and a timeout.

1. **URL.** `callout:<Name>` followed by nothing, or by text that starts
   with `/` or `?`. The credential's URL is parsed, and only its path and
   query are extended; the scheme, host and port of the final URL must equal
   the credential's. Merge fields in the path are not evaluated. A missing
   credential, or one with `calloutStatus` `Disabled`, fails the callout.
2. **Principal.** For a `SecuredEndpoint`, the `NamedPrincipal` with the
   lowest `sequenceNumber` that the user has access to. None: the callout
   fails with a message naming the External Credential (Salesforce's text is
   not documented; gap).
3. **Headers.** Named Credential headers come before External Credential
   headers and override headers of the same name. Formulas run in
   `internal/formula`, which gains a `$Credential` global, a Blob value type and
   the functions BLOB and BASE64ENCODE; a header formula with another function the engine
   lacks is refused on deploy. `$Credential.<ExternalCredential>.<Name>` is
   the principal's authentication parameter of that name, else the External
   Credential's `AuthParameter`; Setup refuses a principal parameter whose
   name an `AuthParameter` already uses *(assumed)*. In a legacy credential,
   `{!$Credential.Username}` and `{!$Credential.Password}` are plain
   substitutions, HTML-encoded in a body. Caller-supplied headers and body
   may use them only when `allowMergeFieldsInHeader` or
   `allowMergeFieldsInBody` is set.
   Refused in any header, from a formula or a caller: a name or value with
   CR, LF or NUL, and the names `Host`, `Content-Length`,
   `Transfer-Encoding`, `Connection`, `TE`, `Upgrade` and `Proxy-*`.
4. **Authorization.** With `generateAuthorizationHeader` on, the runtime sets
   `Authorization` and refuses another one *(assumed)*:
   - `Basic`, and legacy `Password` *(assumed)*, send `Authorization: Basic`.
   - `Oauth` fetches a token with the client-credentials grant from
     `AuthProviderUrl`, with the secret in the body or as Basic, per the
     variant. The token request uses the same guarded client as callouts
     (address rule, no redirects, no proxy), reads at most 1 MiB, counts
     toward the timeout, and never echoes the response in an error.
     Tokens are cached by organization, credential row id, principal row id
     and a revision that changes with any edit, and are dropped on edit or
     delete. A 401, or an `AdditionalRefreshStatusCode`, fetches a new token
     once and repeats the request *(assumed: the refresh is documented,
     the repeat is not)*; the repeat counts toward the limits, and
     a non-idempotent request is sent twice.
5. **Network.** A fresh transport with no proxy, never
   `http.DefaultTransport` (which reads proxy variables). The dialer's
   `Control` function checks the address actually dialed, so neither DNS
   changes nor dialing several addresses can slip past. Allowed: an address
   that, after unmapping IPv4-in-IPv6 forms, is global unicast and not in
   the IANA special-purpose registries. That refuses loopback, private,
   link-local (which holds cloud metadata services), shared, unspecified,
   reserved, multicast, documentation and benchmarking ranges, and the
   6to4, Teredo, NAT64 and IPv4-compatible forms. Azure's virtual host
   address 168.63.129.16 is refused as well, though it is in no registry
   (D104-45). Ports 80, 443 and
   1024–65535 only *(assumed: the documented Remote Site Setting rule)*;
   since port 80 is plain HTTP there, it opens nothing unless the host is
   allowlisted. `https` only, TLS 1.2 or later *(assumed)*, system roots,
   certificate checks always on.
   `SALESCOMPEL_CALLOUT_ALLOW` lists host names (matched exactly, lower-cased,
   without a trailing dot) or CIDR ranges that the operator opens; `http` is
   allowed to them. A host name opens only public addresses and the private
   ranges 10/8, 172.16/12, 192.168/16, 100.64/10 and fc00::/7; any other
   special-purpose address needs an IP or CIDR entry (D104-47), and so do
   the metadata services 100.100.100.200, fd00:ec2::/32 and fd20:ce::254
   inside those ranges (D104-48, D104-49).
6. **Redirects** are not followed; a 3xx comes back as the response
   *(assumed: nothing documented; following one could carry the
   credential's headers to another host)*.
7. **Limits.** Timeout 10 s by default, 1 ms to 120 s per callout, 120 s in
   total; at most 100 callouts; request and response at most 12 MB. These
   are the documented Apex limits, applied per callout unit *(assumed: the
   unit is defined with the flow part)*; 12 MB is the asynchronous limit,
   since callouts run after commit. The timeout is one deadline over DNS,
   connect, TLS, headers and body. Response headers are capped at 64 KiB.
   The size limit counts decoded bytes. A larger response fails; it is never
   cut short. At most 20 callouts run at once per organization in each
   server process *(assumed; the documentation lists 20 concurrent
   callouts to external domains for Developer Edition)*. The caller passes
   in the budget (count and total time) that its callouts share, so the
   flow part, and later Plan 119, choose the unit.
8. **Errors** name the credential, the method and the status, never the
   query string, a header or a body.

The resolver, the address policy, the dialer, the clock, the timeouts and
the trusted roots are injected separately, so tests use TLS listeners on
127.0.0.1 without loosening the policy that the refusal tests check. No seam
can be set from the environment in production, and a test shows that the
production client ignores `HTTP_PROXY` and `HTTPS_PROXY`.

## Flow HTTP Callout

Flow Builder's "Create HTTP Callout" first creates an External Service
registration (one operation, request and response types from sample JSON),
and the flow calls it as an invocable action (Trailhead "Quick Start: Create
HTTP Callouts with Flow Builder"; Help "flow_http_callout_configure"). Plan
105 owns registrations, so #200 asks the maintainer whether Plan 104 stores
and runs only that one-operation form, or leaves the flow action to Plan 105.
What is known either way:

- A callout can't run while a record saves. Release notes (256) add a
  warning for a callout action on the immediate path, and the call fails
  when it runs; the asynchronous path runs after commit.
- A status of 300 or more is an error, handled on the fault path with
  `$Flow.FaultMessage`.
- Today the asynchronous path runs a chunk of interviews inside one records
  transaction (`flow/schedule/paths.go`). A callout must not hold that
  transaction open, so the flow part needs a design that suspends the
  interview, commits, calls out and resumes. The running user for the
  principal check, screen and autolaunched flows, and the limit unit are
  settled there.

This section is completed after the answer, before the plan's flow tasks.

## Setup

- **Named Credentials**, with tabs for Named Credentials and External
  Credentials: list, detail, and create, edit and delete in modals
  (`docs/ui-ux.md`). An External Credential's detail lists its principals;
  "Edit authentication parameters" opens a modal of write-only inputs.
- Endpoints under `candidate/`, listed in `api/candidate-openapi.yaml` with
  `x-source` pointing at the record. Strings in every locale catalog.

## Data

New `sc_setup` tables for Named Credentials with their headers, External
Credentials with their parameters and principals, principal access per
permission set or profile, and secrets (organization,
owner row, parameter name, key id, nonce, ciphertext, who changed it and
when). Deletes cascade to secrets and access rows. Each table has row-level
security, a tenant-isolation test, and an entry in the privilege matrix
(`platform/runtime_privileges.go`) and its migration test.

**Secrets table and roles.** The records role gets no grant on the secrets
table, so the matrix's rule "No record connection may read secrets" holds as
written. Like the OAuth app secrets, the table is reached only through the
identity connection (`salescompel_identity`, `AUTH_DATABASE_URL`):
- The table is `sc_setup.credential_secrets` (name left to the builder) with
  the standard `tenant_isolation` policy, enabled and forced. One composite
  foreign key per owner kind, `(tenant_id, credential_id)` for a legacy
  credential and `(tenant_id, principal_id)` for a principal, exactly one of
  them set, each `ON DELETE CASCADE`, so a secret can't exist without its owner in the same
  organization, and a records-role delete of the owner removes it.
- Identity code reaches it only through a new tenant-scoped transaction
  helper that sets `salescompel.tenant_id`, and every query also filters on
  `tenant_id`.
- `runtimeTablesSafe` gets one new branch: the identity group may SELECT,
  INSERT, UPDATE and DELETE this table and no other `sc_setup` table beyond
  today's `users` columns, with row-level security required; the records
  group gets nothing on it. This change to a safety-critical file gets a
  `risk-reviewer` pass.
- Processes: `serve` already holds an identity pool, for Setup and for
  callouts made in it. The scheduler worker (`OpenSchedulerWorker`, called
  from `serve`), where asynchronous flow paths run, today opens only
  `DATABASE_URL`; it is also given `AUTH_DATABASE_URL`, opens it through
  `checkedPool`, applies the logins-must-differ check that today lives only
  in `OpenRuntime` (shared, not copied), and refuses to run callouts
  without it. A test shows it refuses one login for both pools. The
  metadata worker, `salescompel import` and the rotation command run as the
  owner and write the table directly, one organization at a time in
  tenant-scoped transactions (as `Engine.scoped` does), since forced
  row-level security hides other organizations' rows. The rotation's count
  per key id covers every organization.
- A Setup save runs in two transactions (D104-46): the credential in the
  records transaction, which takes the credential lock, checks the owner and
  bumps the credential's revision, and the secret in an identity
  transaction run from inside it, where the foreign key re-checks that the
  owner row exists in the same organization. The identity transaction
  commits first, the records transaction last. If the secret write fails,
  both roll back and the secret stays as it was, "Not set" for a new one; no
  orphan can arise. A clear for a protocol change runs the same way, so a
  callout between the two commits sees the old protocol without secrets and
  sends none (a protocol that generates authorization fails). The token cache needs no drop: its key holds the revision and the
  `(id, changed_at)` of the secret rows read (D104-03), so the next callout
  of any process fetches a new token.
- Tests: the isolation test runs on the identity login; a records-role
  delete removes the secret while the records role still can't select it.

Setup writes bump `sc_setup.revisions`. One forward-only migration, numbered at merge, with an
upgrade test that also runs the worker's conversion.

## Security review

| Threat | Control | Test |
| --- | --- | --- |
| A callout reaches the server's own network (SSRF) | Check in the dialer on each dialed address; global unicast only; no redirects; no proxies; ports and scheme limited; exact allowlist | Table tests over each range and mapped form; a resolver whose answer changes between lookups; a refused local listener; proxy variables ignored |
| The token request is used for SSRF | Same guarded client, size cap, no redirects | A token URL on a private address is refused |
| The path moves the call to another host | URL parsed, only path and query extended, host checked | `@`, `//`, `..` and encoded forms |
| A secret leaks | Stripped before storing; retrieve generated from tables; never in API, SOQL, describe, history, messages, errors, logs; old zips cleared | A known secret searched for in components, remainders, jobs, retrieve, export, every endpoint and captured logs |
| A secret is read from a database copy | AES-256-GCM, key only in the environment or a file | A dump of the table holds no plaintext; a wrong key fails |
| A ciphertext is moved | Additional data binds organization, row id and name | Swapped rows and a recreated name fail to open |
| Rotation loses a new secret | Update only if unchanged | A Setup write during rotation survives |
| Another organization's credential or token is used | Row-level security; caches keyed by organization and row ids | Isolation tests; two organizations with the same names |
| A user without access uses a principal | Access checked per callout | Users with and without each kind of grant |
| Header injection | CR, LF, NUL and framing headers refused | Formula output with CRLF; a `Host` header |
| A slow or large endpoint holds the server | One deadline; size, header, count and concurrency limits; no transaction held (pending the flow design) | Injected clock; a listener that trickles; a compressed oversized body |
| A key is lost | Several keys for decryption; rotation order in the guide | Rotation test; malformed key lists |

The final diff gets a `risk-reviewer` pass; the record lists what was checked.

## Tests

- No database, with `t.Parallel()`: address rules, URL building, header
  order, override and refusals, formulas with `$Credential`, legacy merge
  fields, token caching, limits, redaction, key parsing, encryption round
  trip, wrong key, swapped rows.
- Database, few requests on one tenant: deploy and retrieve of each type
  with secrets absent everywhere, refused parts, redeploy rules, deploy
  order, principal access through each kind of grant, Setup endpoints,
  conversion, rotation, isolation and upgrade.
- TLS listeners for every protocol; the token endpoint is a listener. No
  test waits for a real timeout.
- Acceptance: deploy and retrieve with an unmodified client in the existing
  metadata steps; one callout journey once the flow part is settled.

## Risks

- **The address rule is the main protection.** It runs on the dialed
  address, so it holds against DNS tricks; the allowlist is the operator's
  only way around it.
- **Losing the key loses the secrets.** Admins enter them again; the guide
  says to back the key up.
- **Names in permission set metadata are assumed** until an observation.
- **The flow part may move to Plan 105**, and needs a suspend-and-resume
  design either way. The runtime does not depend on it.

## Left to the builder

Package layout, table and column names, Setup wording and layout, the margin
before a token expires, the rotation batch size, and the exact messages,
within the rules above.

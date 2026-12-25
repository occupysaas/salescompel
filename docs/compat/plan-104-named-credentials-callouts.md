# Plan 104 — Named and External Credentials and HTTP callouts: sources and decisions

Status: 2026-12-25, Tasks 1 to 16 of
[Plan 104](../superpowers/plans/2026-12-24-plan-104-named-credentials-callouts.md)
are built on branch `plan-104-named-credentials-callouts`, which is not
merged. The flow HTTP Callout action is not built: it waits for the
maintainer's answer on #200 (D104-40, G104-15). The
[spec](../superpowers/specs/2026-12-24-plan-104-named-credentials-callouts-design.md)
holds the design and the plan holds the tasks. This record holds the sources,
the marks, the decisions D104-01 to D104-46 and the gaps G104-01 to G104-24.
Issue [#200](https://github.com/occupysaas/salescompel/issues/200).

Builds on [Plan 35](plan-35-metadata-subset.md) (metadata subset), Plan 33
(permission sets), Plan 26 (identity login), Plans 60 and 64 (formula engine)
and Plan 76 (a table-backed metadata type).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized
no Salesforce org for this plan, so nothing here is observed. No Salesforce
implementation, CLI, plugin or library source was read.

- `documented`: read in the official document named.
- `assumed`: a SalesCompel choice, or our own reading where the documents
  are silent. Its reason is given.

## How the sources were read

All on 2026-12-24. Every page was opened in a headless browser and its
visible text was saved and searched for the subjects of this plan. The
Metadata API pages showed "Spring '27 (v69.0), release preview".

- **Metadata API, Apex and object reference pages** on
  `developer.salesforce.com`: read in full where they cover this plan.
- **Help pages and release notes** on `help.salesforce.com`: read in the
  browser. The release notes URL with `release=266` served the Winter '27
  (264) page, so Spring '27 notes could not be read (G104-21).
- **Trailhead**: the two units of the HTTP callout project, for the flow
  part only.
- One Trailblazer Community thread gave a possible error text for a missing
  principal. It is not an official document and is the basis of nothing
  here.

## Sources

| Ref | Source | What it says, in our words | Mark |
|---|---|---|---|
| S1 | Metadata API, [NamedCredential](https://developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_namedcredential.htm) | Files `namedCredentials/*.namedCredential`, since API 33.0; the user needs View Setup and Configuration. Fields: `label` (required), `description`, `namedCredentialType` (56.0: `Legacy`, `PrivateEndpoint`, `SecuredEndpoint`, `Standard` internal), `namedCredentialParameters` (56.0), `allowMergeFieldsInBody` and `allowMergeFieldsInHeader` (41.0, default false), `generateAuthorizationHeader` (41.0, default true), `calloutStatus` (59.0, `Enabled` or `Disabled`). Legacy-only fields, deprecated in 56.0: `endpoint`, `principalType` (`Anonymous`, `NamedUser`, `PerUser`), `protocol` (`AwsSv4`, `Jwt`, `JwtExchange`, `NoAuthentication`, `Oauth`, `Password`), `username`, `password`, and the `auth*`, `aws*`, `jwt*`, `oauth*`, `certificate` and `outboundNetworkConnection` fields. Parameter types: `Url`, `Authentication` (names an External Credential), `ClientCertificate`, `HttpHeader` (name, formula value, `sequenceNumber`), `AllowedManagedPackageNamespaces`, `OutboundNetworkConnection`, `ManagedByNamespace`, plus internal ones. Stored credentials are encrypted with org-specific keys. The page doesn't say which legacy fields a retrieve returns. | documented |
| S2 | Metadata API, [ExternalCredential](https://developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_externalcredential.htm) | Files `externalCredentials/*.externalCredential`, since API 56.0. Fields: `label` (required), `description`, `authenticationProtocol` (required: `AwsSv4`, `Basic`, `Custom`, `Oauth`; `Jwt`, `JwtExchange`, `NoAuthentication` and `Password` marked reserved), `externalCredentialParameters`. Parameter fields: `parameterName`, `parameterType` (both required), `parameterValue`, `parameterGroup`, `principal` (a permission set, for principals), `sequenceNumber` (principal priority, lower first, named principals only), `authProvider`, `externalAuthIdentityProvider`, `certificate`, `description`. Parameter types: `NamedPrincipal`, `PerUserPrincipal`, `AuthParameter`, `AuthHeader` (name, formula value, ordered), `AuthProvider`, `AuthProviderUrl`, `AuthProviderUrlQueryParameter`, `AuthProtocolVariant`, `AwsStsPrincipal`, `ExternalAuthIdentityProvider`, `JwtBodyClaim`, `JwtHeaderClaim`, `SigningCertificate`, `AdditionalRefreshStatusCode`, plus internal ones. | documented |
| S3 | Metadata API, [RemoteSiteSetting](https://developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_remotesitesetting.htm) | Files `remoteSiteSettings/*.remoteSite`, since API 19.0. Fields `url`, `isActive`, `disableProtocolSecurity` (all required), `description`. | documented |
| S4 | Metadata API, [PermissionSet](https://developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_permissionset.htm) | `externalCredentialPrincipalAccesses` (API 59.0), a list of `PermissionSetExternalCredentialPrincipalAccess`: `enabled` (boolean, required) and `externalCredentialPrincipal` (string, required), the External Credential and principal names joined by a dash, for example `myExternalCredential-myPrincipal`; a packaged one carries the namespace prefix with two underscores. Users assigned the permission set can call out through a Named Credential that names that External Credential. | documented |
| S5 | Metadata API, [Profile](https://developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_profile.htm) | The field list read has no External Credential principal access entry. | documented |
| S6 | Help, [Create or edit a Named Credential](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_create_edit_named_credential.htm), [Parts of a Named Credential](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_parts_of_nc.htm), [Named and External Credentials](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_named_creds_and_ext_creds.htm) | The URL starts with `https://`, may hold a path and holds no query string. A name has letters, digits and underscores, starts with a letter, has no trailing or double underscore and is unique. Generate Authorization Header is on by default; Allow Formulas in HTTP Header and in HTTP Body are off. Enabled for Callouts is on by default. Viewing needs View Setup and Configuration; editing needs Manage Named Credentials or Customize Application. `{!$Credential.<ExternalCredential>.<Parameter>}` can be used in custom header formulas and in Apex headers and bodies. | documented |
| S7 | Help, [Create or edit an External Credential](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_create_edit_external_credential.htm), [Authentication protocols](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_auth_protocols.htm), [Configuration status](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_understand_configuration_status.htm) | Two identity types: a named principal (one credential for all users) and per user. Per user is offered for Basic, JWT, OAuth browser flow and JWT bearer; AwsSv4, Custom and No Authentication are named principal only. No Authentication and JWT are usable protocols. | documented |
| S8 | Help, [Enable External Credential Principals](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_enable_ext_cred_principal.htm) | A permission set grants a principal under External Credential Principal Access; a profile under Enabled External Credential Principal Access. Entries are listed as `<External Credential> - <principal name>`. Needs Manage Profiles and Permission Sets. | documented |
| S9 | Help, [User External Credentials](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_user_external_credentials.htm), [its permissions](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_user_external_credentials_permissions.htm); [glossary](https://developer.salesforce.com/docs/platform/named-credentials/references/named-credentials-reference/nc-glossary.html) | `UserExternalCredential` holds encrypted tokens, can't be read through SOQL, Apex or the API, and the calling user needs an object permission on it that depends on the protocol. Most standard profiles and permission sets already grant it. | documented |
| S10 | Help, [Custom headers](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_create_custom_headers.htm), [header examples](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_cred_custom_headers.htm) | Named Credential headers come before External Credential headers and override headers of the same name; within one source they are ordered by sequence number and may repeat. Named principal formulas can't use `$User`. Turn Generate Authorization Header off when you set your own. | documented |
| S11 | Help, [Named credential formula functions](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_named_creds_formula_functions.htm) | BASE64ENCODE, BASE64DECODE, BLOB, HASH (SHA-256), HEX, HMAC, SIGN, SIGN_WITH_CERTIFICATE. Example: `{!'Basic ' & BASE64ENCODE(BLOB($Credential.X.Username & ':' & $Credential.X.Password))}`. | documented |
| S12 | Help, [Considerations](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_considerations.htm) | Principal secrets (client ID and secret, password, API key) are not metadata, are not in the Setup Audit Trail and are not copied to sandboxes. | documented |
| S13 | Help, [Troubleshoot](https://help.salesforce.com/s/articleView?type=5&id=xcloud.nc_troubleshoot.htm) | Without access to a principal callouts can fail. No error text is given. | documented |
| S14 | Help, [Legacy Named Credentials](https://help.salesforce.com/s/articleView?type=5&id=xcloud.named_credentials_legacy_about.htm) | Legacy credentials are deprecated and will be discontinued in a future release; no date is given. | documented |
| S15 | Apex, [Named credentials as callout endpoints](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_callouts_named_credentials.htm), [merge fields](https://developer.salesforce.com/docs/platform/apex-dev/references/apex-dev/apex-callouts-named-credentials-merge-fields.html), [custom headers and bodies](https://developer.salesforce.com/docs/platform/apex-dev/references/apex-dev/apex-callouts-named-credentials-custom-headers-bodies.html) | The endpoint is `callout:<Name>`, optionally followed by a path and a query. Legacy merge fields: `{!$Credential.Username}`, `Password`, `OAuthToken`, `AuthorizationMethod`, `AuthorizationHeaderValue`, `OAuthConsumerKey`; HTMLENCODE applies in bodies only. | documented |
| S16 | Apex, [Callout limits and timeouts](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_callouts_timeouts.htm), [Execution governors and limits](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_gov_limits.htm), [HttpRequest](https://developer.salesforce.com/docs/atlas.en-us.apexref.meta/apexref/apex_classes_restful_http_httprequest.htm) | 100 callouts per transaction. Default timeout 10 s; per callout 1 ms to 120 s; 120 s in total per transaction. Request or response at most 6 MB synchronous, 12 MB asynchronous. No callout after pending DML in the same transaction. Developer Edition: at most 20 concurrent callouts to endpoints outside the org's domain. Redirects are not mentioned. | documented |
| S17 | Apex, [Remote site settings](https://developer.salesforce.com/docs/platform/apex-dev/references/apex-dev/apex-callouts-remote-site-settings.html); Help, [Remote site settings](https://help.salesforce.com/s/articleView?id=platform.security_remote_sites.htm&type=5), [Configure remote settings](https://help.salesforce.com/s/articleView?id=platform.configuring_remoteproxy.htm&type=5) | A remote site is needed for an Apex callout to a raw URL, not for one through a Named Credential. Port 80 accepts only HTTP, 443 only HTTPS, 1024 to 65535 either. | documented |
| S18 | Apex, [ConnectApi.CredentialInput](https://developer.salesforce.com/docs/atlas.en-us.apexref.meta/apexref/apex_connectapi_input_credential.htm) | Protocol variants include `ClientCredentialsClientSecret` (secret in the body) and `ClientCredentialsClientSecretBasic` (in the header), besides JWT, AWS and `NoAuthentication` variants. Credentials are a map of names to values, each encrypted. | documented |
| S19 | Object reference, [SetupEntityAccess](https://developer.salesforce.com/docs/atlas.en-us.object_reference.meta/object_reference/sforce_api_objects_setupentityaccess.htm) | `SetupEntityType` `ExternalCredentialParameter` (API 58.0) is a principal grant on a permission set. | documented |
| S20 | Help, [HTTP Callout in Flow Builder](https://help.salesforce.com/s/articleView?id=platform.flow_http_callout.htm&type=5), [configure](https://help.salesforce.com/s/articleView?type=5&id=platform.flow_http_callout_configure.htm), [considerations](https://help.salesforce.com/s/articleView?type=5&id=platform.flow_http_callout_considerations.htm), [manage](https://help.salesforce.com/s/articleView?type=5&id=platform.flow_http_callout_manage.htm); Trailhead, [Quick Start: Create HTTP Callouts with Flow Builder](https://trailhead.salesforce.com/content/learn/projects/quick-start-create-http-callouts-with-flow-builder/build-the-http-callout-flow) | Create HTTP Callout makes an External Service registration with one operation, typed from sample JSON, and an invocable action. Needs Customize Application and an existing Named and External Credential. A status of 300 or more is an error for the fault path. | documented |
| S21 | Help, [Record-triggered flow considerations](https://help.salesforce.com/s/articleView?type=5&id=sf.flow_considerations_trigger_record.htm); release notes 256, [asynchronous path](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_automate_flow_builder_add_an_asynchronous_path_in_record_triggered_flows.htm&release=256); Apex, [invocable actions with callouts](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_forcecom_flow_invocable_action_callout.htm) | A callout can't run while a record saves; the asynchronous path runs after commit, and release 256 warns about a callout action on the immediate path. | documented |

## Release notes

The roadmap dates from 2026-11-04 and the plan from 2026-12-24. Named
credential notes read for releases 246 to 264 (API 59.0 to 68.0):

| Release | Page | Change | Effect here |
|---|---|---|---|
| 246 (Winter '24) | [rn_security_named_credentials](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_security_named_credentials.htm&release=246) | OAuth client credentials and JWT protocols, No Authentication, the Manage Named Credentials permission | D104-16; G104-02, G104-14 |
| 248 | [basic auth](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_security_named_credentials_basic_auth.htm&release=248) | Basic protocol | D104-16 |
| 250 | [rn_security_named_credentials](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_security_named_credentials.htm&release=250) | Custom CA certificates | G104-04 |
| 254 | [external auth identity provider](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_security_named_credentials_external_auth_identity_provider.htm&release=254) | External Auth Identity Providers, PKCE, custom token parameters | G104-06 |
| 258 | [client credentials through an identity provider](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_security_named_credentials_xidp_client_creds.htm&release=258) | Client credentials through an External Auth Identity Provider | G104-06 |
| 260 (Spring '26, API 66.0) | [rn_security_named_credentials](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_security_named_credentials.htm&release=260) | Apex can update and delete named and external credentials; changing a URL from a managed package turns Enabled for Callouts off until an admin turns it on | G104-07; no Apex here |
| 262 (Summer '26, API 67.0) | [rn_security_named_credentials](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_security_named_credentials.htm&release=262), [cross-org adapter](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_sf_connect_xorg_named_credentials.htm&release=262) | An External Auth Identity Provider's callback URL uses My Domain; the cross-org adapter can use named credentials | none (G104-06) |
| 264 (Winter '27, API 68.0) | [rn_security_named_credentials](https://help.salesforce.com/s/articleView?type=5&id=release-notes.rn_security_named_credentials.htm&release=264) | Custom CA certificates for servers signed by a private CA | G104-04 |
| 266 (Spring '27, API 69.0) | the same page with `release=266` | Served the Winter '27 page; not readable yet | G104-21 |

None of these changes a decision of the spec. No change to callout limits,
Remote Site Settings or principal access was found.

## Decisions

The Director decided three on 2026-12-24: how secrets are stored (D104-14),
which addresses a callout may reach (D104-15) and which credential kinds are
built (D104-16), and on 2026-12-25 one more address the rule refuses
(D104-45). D104-01 to D104-13 are the plan's; D104-14 to D104-40
restate the spec.

| ID | Decision | Mark | Source or reason |
|---|---|---|---|
| D104-01 | Packages: `internal/credkeys` (keys, sealing), `internal/credentials` (model, tables, secrets, access, conversion, rotation), `internal/callout` (runtime). `internal/platform` only wires endpoints and pools. | assumed | Our design |
| D104-02 | Seven `sc_setup` tables: `named_credentials`, `named_credential_headers`, `external_credentials`, `external_credential_parameters`, `external_credential_principals`, `external_credential_principal_access`, `credential_secrets` (exactly one owner, composite foreign keys, cascade). Columns in the plan. An External Credential parameter name is unique per credential and type, in any case. The legacy principal type and protocol are limited by CHECKs to the values of D104-16. | assumed | Our design; fields from S1, S2 |
| D104-03 | Each credential row has a `revision`, bumped by every change to it, its parameters, principals or secrets; the token cache key includes it and the secret rows read. Setup and deploy also bump `sc_setup.revisions`. | assumed | A changed secret must never reuse a token |
| D104-04 | Additional data of a secret: a version tag, tenant, owner kind, owner row id and the name with A-Z lower-cased (ASCII only, as the unique indexes on `lower(name COLLATE "C")`). | assumed | Binds a ciphertext to its row (D104-14) |
| D104-05 | Keys come from `SALESCOMPEL_CREDENTIAL_KEYS` or `SALESCOMPEL_CREDENTIAL_KEYS_FILE` (not both), `<id>:<base64>` comma-separated, first one encrypts; ids 1 to 32 of `[A-Za-z0-9_-]`, unique; keys exactly 32 bytes. Read once by `serve`, `metadata`, `import load` and the rotation command; a malformed list, also a set but blank variable, stops the command, and no message holds the value. Without a key every seal and open fails with a message naming the variable. Validation never needs the key; only the apply step seals. | assumed | Our design; D104-14 |
| D104-06 | `SALESCOMPEL_CALLOUT_ALLOW` lists the operator's hosts and CIDR ranges; a bad entry stops `serve`. Limits are constants; a 21st running callout in a tenant fails at once with `limit`. | assumed | D104-15, D104-36 |
| D104-07 | One identity transaction helper sets the tenant and is the only way identity code reaches `credential_secrets`; it refuses to run without the identity pool. | assumed | The records login never reads secrets |
| D104-08 | Principal access entries merge by `externalCredentialPrincipal`. `enabled` true writes an access row, false deletes it. An entry naming an External Credential that exists but a principal that doesn't fails its component; one naming an absent External Credential is dropped with a warning and a dry-run item. Deployed entries are never kept in the remainder; retrieve generates them from the table. Stored entries are converted (D104-30). At conversion an entry is dropped with the warning when its External Credential is not in the table (also when it is still a stored component, refused or failed), the principal is missing, or its permission set or profile is missing; each entry applied is named in the same log line. | element and value form documented (S4); the rest assumed | S4; a refused or per-user credential from a real org must not block a permission set |
| D104-09 | A refused part fails its component with text that names the element; a refused component writes nothing. | assumed | Our design |
| D104-10 | Runtime errors carry the credential, method, status and one of `address`, `timeout`, `size`, `limit`, `access`, `config`, `token`, `transport`; never a query, header, body, refused address or token response. | assumed | D104-37 |
| D104-11 | Dry run: a refused part gives `credential-part-unsupported` (Unsupported, Blocker), while a file invalid in any case (a required field missing, a value out of range, a duplicate) stays `metadata-refused`; an accepted credential whose secrets must be entered in Setup gives `credential-secrets-needed` (Supported, Warning); `RemoteSiteSetting` gives `config-stored` (StoredNotEnforced, Warning). | assumed | Secrets are not metadata (S12), so a deployed org needs them entered again |
| D104-12 | Header formulas run in a pure-Go evaluator that knows text literals, `&`, `$Credential` merge fields, BLOB and BASE64ENCODE; anything else is refused. BLOB and BASE64ENCODE exist only there. A header value is text with `{!…}` merge formulas; text without `{!` is literal. | the functions and the form documented (S11, S6); the subset and the literal reading assumed | A decrypted value must never be a SQL bind parameter; G104-08 |
| D104-13 | A protocol change in Setup clears the principals' secrets, as a deploy does, after a confirmation. Removing a principal that has secrets in Setup asks the same confirmation (`confirmProtocolChange`), because its secrets go with it. | assumed | D104-23 |
| D104-14 | Secrets are sealed with AES-256-GCM in the database under an operator key, with a fresh 12-byte nonce per write and the key id stored beside them. | **Director, 2026-12-24**; encryption at rest documented (S1) | Approach A of the spec; a database copy alone reveals nothing |
| D104-15 | A callout reaches only addresses that, after unmapping IPv4-in-IPv6 forms, are global unicast and outside the IANA special-purpose registries, checked on each address actually dialed; the operator's allowlist opens others. | **Director, 2026-12-24**; assumed | Approach A of the spec; keeps callouts off the server's own network |
| D104-16 | Built: the current model with named principals and protocols `NoAuthentication`, `Basic`, `Custom` and `Oauth` with client credentials; legacy credentials with principal type `Anonymous` or `NamedUser` and protocol `NoAuthentication` or `Password`. Everything else is refused on deploy. | **Director, 2026-12-24**; the values documented (S1, S2, S7) | S2 marks `NoAuthentication` reserved while S7 and release 246 treat it as usable; we accept it (G104-22) |
| D104-17 | Kept Named Credential fields and their defaults: `label`, `description`, `calloutStatus` (`Enabled`), `generateAuthorizationHeader` (true), `allowMergeFieldsInHeader` and `allowMergeFieldsInBody` (false). | documented | S1, S6 |
| D104-18 | A `SecuredEndpoint` has one `Url` (required, a path, no query), one `Authentication`, `HttpHeader`s, and `AllowedManagedPackageNamespaces` and `ManagedByNamespace` stored without effect. `ClientCertificate` and `OutboundNetworkConnection` are refused. | the URL rule documented (S6); one of each and the namespaces assumed | S1, S6; there are no managed packages (G104-17) |
| D104-19 | A `Legacy` credential keeps `endpoint`, `principalType`, `protocol` and `username`, and accepts `password` on deploy, sealed on the way in. An `http://` endpoint is stored; a callout to it fails unless the host is allowlisted. | the fields documented (S1); the rest assumed | S1; D104-15 |
| D104-20 | External Credential parameters: `NamedPrincipal` with `sequenceNumber` and `principal` kept as a permission set name and resolved when access is checked; `AuthHeader` for `Custom` only; `AuthParameter`; `AuthProtocolVariant` (`ClientCredentialsClientSecret` or `ClientCredentialsClientSecretBasic`, required for `Oauth`); `AuthProviderUrl` as the token endpoint (required for `Oauth`); `AdditionalRefreshStatusCode`. Others refused. | the types documented (S2); the variant values documented for ConnectApi (S18), assumed for metadata; late resolution, `AuthHeader` for `Custom` only and the token endpoint assumed | No deploy fails on a permission set and the order has no cycle |
| D104-21 | A user may use a principal when its `principal` permission set is assigned to them, or when one of their permission sets or their profile has an enabled access entry for it. A name that matches no permission set grants nothing. | the permission set entry documented (S4, S8); the profile grant documented in Help (S8) but not in Profile metadata (S5); the rest assumed | G104-19 |
| D104-22 | Deploy order: ExternalCredential, then NamedCredential, then PermissionSet and Profile. | assumed | One bundle can hold all of them |
| D104-23 | Redeploy: without `<password>` the stored secret stays; a principal that is dropped loses its secrets and access rows; a protocol change clears the principals' secrets and the result says so. | assumed | Secrets are not metadata (S12), so a retrieve sent back carries none |
| D104-24 | Deleting an External Credential that a Named Credential names is refused; deleting one also deletes its principals, their secrets and access rows. | assumed | Our design |
| D104-25 | Retrieve and export are generated from the tables merged with a stripped remainder, and strip `password` from stored bytes in any case; so does the dry run from the files it keeps. Stored bytes also lose every element and attribute whose name holds `token` or `secret` in any ASCII case (such as the legacy OAuth token and AWS secret fields; a legacy `awsAccessKey`, a key id, is kept), and a deploy refuses such a name in an element it would keep (D104-43). A stored file that can't be read fails the retrieve without quoting it. | assumed | S1 doesn't say whether a retrieve returns it |
| D104-26 | No secret in a component, remainder, digest, job result or message, retrieve or export zip, API answer, describe, SOQL, history, log line or error. The zip of a queued or running deploy holds what the admin sent until the job ends. Setup shows "Set" or "Not set". | not shown to anyone documented (S12, S9); the list assumed | Our design |
| D104-27 | Viewing and editing credentials needs ModifyAllData. | assumed; **differs** from S6 | No such system permissions here yet (G104-14) |
| D104-28 | `salescompel admin rotate-credential-keys` re-seals every secret with the first key in batches of 100, one tenant-scoped transaction each, updates a row only if its owner, name, key id, nonce and ciphertext are unchanged since read, and keeps `changed_at` (the value is the same, so a token cached under it stays valid). It prints the counts per key id over every tenant and fails while any secret is left under another key (unreadable, or written meanwhile with an old key). | assumed | Our design |
| D104-29 | A Setup save writes the credential in the records transaction, then the secret in an identity transaction; a failed secret write leaves "Not set". | assumed | D104-07 |
| D104-30 | Rows stored before this plan are converted once per tenant by the metadata worker and by `import`, under an advisory lock: tables filled, a legacy password sealed and removed from the stored bytes, stored principal access entries moved into the table. A finished retrieve zip is cleared when a file of these types in it (found by its folder, its suffix or its root element, at any path) is not in the form a retrieve since this plan writes, so zips retrieved since stay. A component that is refused or names a missing External Credential is kept with its secret elements emptied and its URLs without a user name, password, query or fragment, and named in the warning; one that emptying would let a later run convert into something else (refused only for an emptied value, or with a URL value changed) is dropped and named instead; one that can't be read is dropped. A component is kept so only when it is refused or meets a data error; any other error fails the tenant's run and empties nothing. A tenant whose conversion fails in the metadata worker is logged and converted at the next start; the worker still starts. Without a key the password stays and the credential can't be used. | assumed | Ends plain-text passwords in the database |
| D104-31 | The callout URL is `callout:<Name>` followed by nothing, or by text starting with `/` or `?`. Only the path and query of the credential's URL are extended; scheme, host and port must stay. Merge fields in the path are not evaluated. A missing or `Disabled` credential fails the callout. | the form and Enabled for Callouts documented (S15, S6); the host check and path rules assumed | Keeps the call on the credential's host |
| D104-32 | Of the principals the user may use, the one with the lowest `sequenceNumber`. None: the callout fails naming the External Credential. | the order documented (S2); the message assumed | G104-13 |
| D104-33 | Named Credential headers come before External Credential headers and override those of the same name. `$Credential.<ExternalCredential>.<Name>` reads the principal's parameter, else the credential's `AuthParameter`; Setup refuses a principal parameter whose name an `AuthParameter` uses. Legacy `{!$Credential.Username}` and `{!$Credential.Password}` are substitutions, HTML-encoded in a body. Caller headers and body may use them only with the matching flag. Refused in any header: CR, LF, NUL, and `Host`, `Content-Length`, `Transfer-Encoding`, `Connection`, `TE`, `Upgrade`, `Proxy-*`. | order, override, merge fields, flags and encoding documented (S10, S15, S6); the name clash and the refusals assumed | Header injection |
| D104-34 | With `generateAuthorizationHeader` on the runtime sets `Authorization` and refuses another one. `Basic` and legacy `Password` send Basic. `Oauth` fetches a client-credentials token from `AuthProviderUrl` through the same guarded client (1 MiB cap, no echo), caches it per tenant, credential, principal and revision, and on 401 or an `AdditionalRefreshStatusCode` fetches a new one once and repeats the request. | the flag documented (S1, S10); the rest assumed | S10 says to turn the flag off when setting your own header; the repeat of the request is not documented |
| D104-35 | A fresh transport, no proxy; ports 80, 443 and 1024 to 65535; `https` only with TLS 1.2 or later and system roots, certificate checks always on; `http` only to allowlisted hosts. | ports documented for remote sites (S17); applying them here, TLS and the scheme rule assumed | D104-15 |
| D104-36 | Limits: timeout 10 s default, 1 ms to 120 s per callout, 120 s in total, 100 callouts, 12 MB request and decoded response, 64 KiB of response headers, 20 running per tenant per process. A larger response fails. The caller passes the budget its callouts share. | the Apex numbers documented (S16); 12 MB because callouts run after commit, the unit, the header cap and 20 per tenant assumed | S16 gives 20 concurrent for Developer Edition only |
| D104-37 | Errors name the credential, method and status, never the query, a header or a body. | assumed | A secret or personal data must not reach logs |
| D104-38 | Redirects are not followed; a 3xx is returned as the response. | assumed | Nothing documented (S16); following one could carry the credential's headers to another host |
| D104-39 | Remote Site Settings stay on the stored-bytes path: deployed and retrieved, stored but not enforced, no table or editor. They never open an address the address rule refuses, and `disableProtocolSecurity` never turns certificate checks off. | fields and that named credential callouts don't need one documented (S3, S17); the rest assumed | Every callout here goes through a Named Credential |
| D104-40 | The flow HTTP Callout action is not designed yet; it waits for the maintainer's answer on #200 (comment 8045017128). | assumed | S20: it is an External Service registration, which Plan 105 owns |
| D104-41 | A header value is at most 64 KiB, and so is every value its formulas make on the way (a nested BASE64ENCODE grows by a third each time); a longer one fails without showing any part of it. One header value has at most 4,000 formula nodes, as field formulas. A `}` inside a quoted string or a comment does not close a `{!…}` formula. `$Credential` names match in any ASCII case. A Blob can only be passed to BASE64ENCODE: `&` and the result of a header formula take text. | assumed | Nothing documented (S10, S11); a header formula must not exhaust memory |
| D104-42 | Metadata defaults where a file is silent: no `namedCredentialType` reads as `Legacy` (the field came in 56.0); a legacy credential without `protocol` has `NoAuthentication`, and without `principalType` is `NamedUser` with `Password`, else `Anonymous`; `Anonymous` with `Password` is refused, and so is a `password` without protocol `Password`. A principal without `sequenceNumber` ranks 1; a header without one takes its place among the headers of its kind (`HttpHeader` or `AuthHeader`) in the file. A parameter's `description` is accepted and not kept. | assumed | S1 (56.0 field); our design |
| D104-43 | Metadata refusals beyond the documented values: a `SecuredEndpoint` needs one `Authentication`; header names are HTTP tokens (RFC 9110) of at most 255 characters; a top-level Named Credential element whose name starts with `auth`, `oauth`, `jwt` or `aws` in any ASCII case is refused, documented or not (S1 lists these families as legacy authentication fields); `AuthProviderUrl` is `https` only; an element kept in the remainder may not be a known or refused element in another spelling, nor carry `password`, `token` or `secret` in any case, at any depth or in an attribute; a formula syntax error in a header is reported by position only; other header formula refusals may name an identifier or function the formula uses, never a string literal. | assumed | The remainder is stored and retrieved as it is; the token request carries the client secret |
| D104-44 | A retrieve writes the elements in name order. A `SecuredEndpoint`'s `Url` and `Authentication` parameters are named `Url` and `ExternalCredential`, and a namespace parameter after its type: the names a deploy sent are not kept. A legacy credential is written with `namedCredentialType` `Legacy` and its `principalType` and `protocol`, also where the deploy left them to their defaults. A parameter's `description` is not returned (D104-42). The list of either type gives no dates. | the parameter names as in the documented examples (S6) assumed; the rest our design | The tables keep the model, not the file |
| D104-45 | A callout also refuses Azure's virtual host address 168.63.129.16, which is in no IANA special-purpose registry but answers only inside Azure for the virtual machine itself (WireServer: the VM agent's goal state, extension settings and certificates). The operator's allowlist can still open it. A refusal of it is reported like the others, as a "special-purpose address". | **Director, 2026-12-25**; assumed | Extends D104-15; keeps callouts off a cloud host channel, as link-local refuses the metadata services |
| D104-46 | A Setup secret write or clear runs its identity transaction from inside the open records transaction, which holds the credential lock and checked the owner; the identity transaction commits first. Every path that changes an owner's kind or deletes an owner (Setup, deploy, conversion) takes that lock. If the records commit fails after the identity commit, the set or clear has taken effect and Setup answers 500. | assumed | The identity login may touch `credential_secrets` only, so it cannot check the owner; replaces the spec's "after that has committed" order, and a clear then fails closed |

## Gaps

| ID | Gap |
|---|---|
| G104-01 | No per-user principals (`PerUserPrincipal`, legacy `PerUser`) and no `UserExternalCredential` object, so the object permission Salesforce asks of the calling user (S9) isn't checked. |
| G104-02 | Protocols `AwsSv4`, `Jwt`, `JwtExchange`, the OAuth browser flow and the legacy `Oauth` protocol are refused on deploy. |
| G104-03 | No `parameterGroup` (dynamic scopes). |
| G104-04 | No client, signing or custom CA certificates (`ClientCertificate`, `SigningCertificate`, releases 250 and 264); certificates are checked against the system roots. |
| G104-05 | No `PrivateEndpoint` credentials and no Outbound Network Connections. |
| G104-06 | No External Auth Identity Providers, `AuthProvider`, `AuthProviderUrlQueryParameter`, PKCE or custom token parameters (releases 254, 258, 262). |
| G104-07 | No Connect REST `named-credentials` resources and no Apex or ConnectApi methods that create, change or delete credentials (release 260). |
| G104-08 | Header formulas know only BLOB and BASE64ENCODE: no BASE64DECODE, HASH, HEX, HMAC, SIGN or SIGN_WITH_CERTIFICATE, and no other formula function. |
| G104-09 | No OpenAPI-based External Service registrations (Plan 105). |
| G104-10 | No Apex callouts, and Remote Site Settings allow or refuse nothing (Plan 119). |
| G104-11 | No outgoing proxy. |
| G104-12 | No Setup editor for Remote Site Settings. |
| G104-13 | Salesforce's error text for a missing principal isn't documented (S13); ours names the External Credential. |
| G104-14 | The system permissions Customize Application, Manage Named Credentials and View Setup and Configuration don't exist here; ModifyAllData is asked instead (D104-27). |
| G104-15 | The flow HTTP Callout action and the callout unit (which callouts share one budget) wait for #200 (D104-40). |
| G104-16 | Legacy merge fields other than `Username` and `Password` (`OAuthToken`, `AuthorizationMethod`, `AuthorizationHeaderValue`, `OAuthConsumerKey`) are not supported. |
| G104-17 | `AllowedManagedPackageNamespaces` and `ManagedByNamespace` are stored without effect, and a namespace prefix in `externalCredentialPrincipal` (S4) is not understood: there are no managed packages. |
| G104-18 | Nothing observed: no authorized org. |
| G104-19 | Profile metadata lists no principal access entry (S5), while Help shows the grant on profiles (S8). Profiles accept the same `externalCredentialPrincipalAccesses` entries as permission sets (assumed). |
| G104-20 | The 6 MB synchronous size limit isn't applied: callouts here run after commit, so 12 MB holds throughout. |
| G104-21 | The Spring '27 (266) release notes could not be read; the URL served Winter '27. |
| G104-22 | S2 marks `NoAuthentication` as reserved for External Credentials while S7 and release 246 treat it as usable; it is accepted here. |
| G104-23 | A finished retrieve zip that holds a credential with `://` text that is not one URL, or a URL with a query, in any value (a description that cites a link, for example) counts as holding a secret, so the next metadata worker start or `import load` clears it, as it does a zip from before this plan. The check errs toward clearing. |
| G104-24 | A deploy that moves a Named Credential off an External Credential and deletes that External Credential in `destructiveChangesPre` fails with `DELETE_FAILED`: the delete runs before the Named Credential is saved. Deploy the move first, then the delete. |

## What an observation should check

With an authorized org, these would turn an `assumed` into `observed`:

- Which legacy Named Credential fields a retrieve returns, `password` above
  all (D104-25).
- Whether a Profile accepts and returns `externalCredentialPrincipalAccesses`
  (G104-19), and the exact form of `externalCredentialPrincipal` with
  characters such as a dash in a name (D104-08).
- The error of a callout whose user may use no principal (G104-13).
- Whether a callout follows a 3xx, and with which headers (D104-38).
- The `AuthProtocolVariant` values and the `AuthProviderUrl` parameter as a
  retrieve shows them for an `Oauth` External Credential (D104-20).
- Whether `NoAuthentication` deploys as an External Credential protocol
  (G104-22).
- The four redeploy rules and the delete of a referenced External Credential
  (D104-23, D104-24).
- A caller's own `Authorization` header with Generate Authorization Header
  on (D104-34), and whether a request is repeated after a 401.
- Ports and the `http` scheme for a Named Credential URL (D104-35).
- A `principal` naming a permission set that doesn't exist (D104-20).

## Changes met while building

- **Differs from S10:** headers of one source may repeat there; here a Named Credential's `HttpHeader` names and an External Credential's `AuthHeader` names are unique in any ASCII case (the tables' keys), and a repeat is refused on deploy (Task 6).
- **Field formulas and BASE64ENCODE** (Task 5, D104-12): the plan expected a field formula with `BASE64ENCODE` to fail with the unsupported-function error. The shared function table is unchanged, so it keeps today's unknown-function refusal.
- **How `{!…}` is split** (Task 5, D104-12, D104-41): the plan named the existing `mergeToken`, which ends at the first `}` even inside a string. Header values and the legacy fields use a new scan that skips quoted strings and comments instead.
- **The key ring for `import load`** (Task 7, D104-05): it reaches the deploy through the store, not through the load options the plan named.
- **Principal access names** (Task 9, D104-08, D104-21): the function is `UserPrincipal`, since a `Principal` type already exists, and its tests sit in `internal/metadeploy` beside the deploy fixture. The merge identity and the deploy side came with Task 7, and access rows go with their permission set through the table's cascade, so `tree.go`, `profiles.go` and `destructive_setup.go` did not change.
- **Which credentials need secrets in the dry run** (Task 8, D104-11): `Basic` and `Oauth` always, `Custom` when it has a principal (the plan said "with principal parameters"), and a legacy `Password` credential deployed without `<password>`.
- **Callout limits in bytes** (Task 12, D104-36): the request and response limit is 12 MiB (12 × 1024 × 1024 bytes). Also added there: a caller's `Accept-Encoding` header is removed, so the limit applies to the decoded body; a `Range` header is refused; the request's `Host` is taken from the URL; and a user name or password in the URL is refused (`config`).
- **Azure's host address** (after Task 12, D104-45, extends D104-15): the address rule also refuses 168.63.129.16, in its IPv4 and IPv4-mapped forms. It is kept in its own list beside the IANA blocks. The allowlist can still open it.
- **The callout's records read** (Task 13): the plan said `s.within`. The source reads the credential in its own read-only, repeatable-read transaction scoped to the tenant, because `s.within` needs a resolved user and loads the catalog, which this read doesn't use. A credential that is not `Enabled` opens no secret.
- **Setup secret writes** (Task 14, D104-46, which makes D104-29's order precise and replaces the spec's): the identity transaction runs from inside the open records transaction, which holds the credential lock and checked the owner, and commits first. A protocol change clears the secrets the same way, so a callout between the two commits sends no secret.
- **URL secrets in stored bytes** (after Task 16, D104-25, D104-30, D104-43): retrieve and the dry run now also remove a URL's user name, password, query and fragment from stored components, remainders and the dry run's kept files; text with `://` that is not one URL becomes empty. A deploy refuses an element text or attribute value it would keep in the remainder, at any depth, that holds a URL with a user name, a query or a fragment, or `://` text that is not one URL; the message names the element or attribute only. A stored row from before this plan that the new rule refuses is kept blanked while it stays refused, else dropped and named in the conversion warning (for example one with an `xsi:schemaLocation` pair).
- **Parse errors in credential files** (final review, D104-26): the XML decoder's error text can quote the file (a raw `&` in a password reads `invalid character entity &…`), and it went into the deploy message, the job result and the dry run. A file that is or may be a Named or External Credential (by its type, its path, or bytes that name either type in any case, also an email template's meta file) now gets the fixed problem "Error parsing file: the file is not well-formed XML" with its line and column; other types keep the decoder's text. Tests: `TestSplitCredentialParseErrorHidesContent` (`internal/mdapi`), `TestDryRunEmailTemplateMetaCredentialHidden` (`internal/dryrun`).

## Tests

These tests use synthetic data and a synthetic marker secret; a check
reports only whether the marker was found. Nothing here was observed on an
org.

The plan's "Security analysis and Review Focus", item by item. Where the
plan named a test that was later renamed or covered under another name, the
row gives the name in the code.

| Item | Threat | Tests |
| --- | --- | --- |
| 1 | SSRF through the target | `TestAddressPolicy`, `TestPortRule`, `TestDialerChecksDialedAddress`, `TestPortsAndSchemes`, `TestAllowlistExact`, `TestNoRedirects`, `TestProxyIgnored`, `TestTLSRefusals` (`internal/callout`) |
| 2 | SSRF through the token endpoint | `TestTokenURLPrivateRefused`, `TestTokenResponseCapped` (`internal/callout`) |
| 3 | Moving the call to another host | `TestCalloutURL`, `TestParseCalloutURL` (`internal/callout`) |
| 4 | A secret leaks | `TestSecretNeverStored`, `TestCredentialRetrieve` (a stored component from before this plan, for the plan's `TestRetrieveStripsStoredPassword`), `TestCredentialCheck`, `TestCredentialURLSecrets`, `TestConvertKeptURLSecrets` (`internal/metadeploy`); `TestRedacted`, `TestKeptURLRefused`, `TestSecretNamesRefused` (`internal/credentials`); `TestErrorText` (`internal/callout`, for the plan's `TestErrorsHideSecrets`); the Setup endpoint tests of `http_credentials_test.go` and `http_credentials_secrets_test.go` check at their end that no answer holds their marker (`internal/platform`) |
| 5 | A database copy | `TestSecretStore` (`internal/credentials`: the ciphertext doesn't hold the marker, for the plan's `TestSecretsTableHoldsNoPlaintext`), `TestWrongKeyFails` (`internal/credkeys`) |
| 6 | A moved ciphertext | `TestSealBindsOwner`, `TestAdditionalData` (`internal/credkeys`) |
| 7 | Rotation loses a write | `TestRotateKeepsConcurrentWrite`, `TestRotateKeys` (`internal/credentials`) |
| 8 | Another organization's credential or token | `TestCredentialIsolation`, `TestCalloutSource` (`internal/platform`); `TestTokenCacheKeyedByTenant` (`internal/callout`) |
| 9 | A user without access | `TestPrincipalAccess`, `TestCredentialProfileAccess` (`internal/metadeploy`) |
| 10 | Header injection | `TestHeaderRefusals` (`internal/callout`), `TestFormulaHeaderRefusals`, `TestCredentialOutsideHeaders` (`internal/formula`) |
| 11 | A slow or large endpoint | `TestCalloutDeadline`, `TestResponseTooLarge`, `TestRequestTooLarge`, `TestHeaderTooLarge`, `TestHTTP2Limits`, `TestCountAndTotalBudget`, `TestBudgetReservesTimeout`, `TestConcurrencyPerTenant` (`internal/callout`); `TestFormulaHeaderTooLarge` (`internal/formula`) |
| 12 | Privileges | `TestCredentialSecretPrivileges`, `TestIdentityWithinScopes` (`internal/platform`); `TestSecretOwnerCheck` (`internal/migration`) |
| 13 | A revoked secret keeps working | `TestTokenCacheAfterSecretChange` (`internal/platform`, the seam between the Setup save's two commits); `TestTokenCacheAfterSecretRowChange` (`internal/callout`) |
| 14 | Two converters | `TestConvertCredentialsConcurrent` (`internal/metadeploy`) |

Four Go tests were renamed so that test names are unique across packages:
`TestFormulaHeaderRefusals` and `TestFormulaHeaderTooLarge` in
`internal/formula`, `TestTokenCacheAfterSecretRowChange` in
`internal/callout`, and `TestConvertCredentialsConcurrent` in
`internal/metadeploy`.

Other coverage:

| Area | Tests |
| --- | --- |
| Tables | `TestCredentialsUpgrade`, `TestCredentialCascades` (`internal/migration`) |
| Keys | `TestParseKeys`, `TestFromEnv`, `TestSealRoundTrip`, `TestFreshNonce`, `TestOpenOldKey`, `TestNoKey`, `TestRingAccessorsAndFormat` (`internal/credkeys`) |
| Commands | `TestCommandsRefuseMalformedCredentialKeys`, `TestServeBadCredentialSettingsFail`, `TestRotateKeysCommand`, `TestRotateReportOutput` (`cmd/salescompel`); `TestRotateNoKey` (`internal/credentials`) |
| Parse and deploy | `TestParseNamedCredential`, `TestParseLegacy`, `TestParseExternalCredential`, `TestParseRefusals`, `TestRefusalKind` (`internal/credentials`); `TestCredentialRanks`, `TestCredentialDeploy`, `TestCredentialDeleteWithRedeploy`, `TestCredentialLockTaken` (`internal/metadeploy`); `TestCredentialItems` (`internal/dryrun`) |
| Conversion | `TestConvertStoredCredentials`, `TestConvertWithoutKey`, `TestConvertOneTenant`, `TestConvertCaseNamesWithoutKey`, `TestConvertFailureRolledBack`, `TestConvertOtherErrorFailsRun`, `TestConvertAccessDroppedWithStoredExternal`, `TestConvertDropsUnkeepableRefused`, `TestConvertFailedRowWithURLDropped`, `TestConvertRefusedDropFailsClosed` (`internal/metadeploy`); `TestBlankSecrets`, `TestBlankSecretsURL`, `TestHoldsSecret`, `TestURLNotOneURL` (`internal/credentials`); `TestMetadataWorkerConvertsFirst`, `TestLoadConvertsStoredCredentials` (`internal/platform`) |
| Callout requests | `TestHeaderOrderAndOverride`, `TestHeadersOnTheWire`, `TestBasicAndLegacyPassword`, `TestCustomCredentialValues`, `TestBodyMergeFields`, `TestCallerHeaderMergeFields`, `TestOauthVariants`, `TestTokenRefresh`, `TestTokenExpiry`, `TestOauthTokenFailures`, `TestTokenCountsTowardBudget`, `TestCalloutCredentialState`, `TestSendConfig`, `TestNewClientEnv` (`internal/callout`) |
| Setup endpoints | `TestCredentialSetupCRUD`, `TestCredentialSetupSecrets`, `TestCredentialSetupSecretWriteFails`, `TestCredentialSetupNeedsModifyAll`, `TestCredentialSetupCustomParameterClash`, `TestCredentialSetupProtocolChange`, `TestCredentialSetupNames`, `TestCredentialSetupOpenAPI` (`internal/platform`) |
| Setup page | `web/test/credentials-setup.test.ts`, `web/test/credentials-api.test.ts` |
| JSforce | acceptance steps `credentials/deploy`, `credentials/retrieve` and `credentials/dry-run` (`compat/clients/node/src/candidate-credentials-steps.ts`; unit tests in `compat/clients/node/test/candidate-credentials-steps.test.ts`) |
| simple-salesforce | acceptance step `credentials/python-hidden`, through `probe.py --credentials-hidden`: no SOQL, describe or global describe entry for either type, and no marker |
| Browser | `web/test/named-credentials.spec.ts`, `named credentials journey en_US` and `named credentials journey iw`: an External Credential with a principal, its password set, shown as Set with an empty input |

The flow HTTP Callout action has no tests: it is not built (G104-15).

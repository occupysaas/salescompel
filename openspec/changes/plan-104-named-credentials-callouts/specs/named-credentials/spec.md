# Spec: named-credentials

## ADDED Requirements

### Requirement: Deploy, retrieve and delete credentials

`NamedCredential` and `ExternalCredential` components SHALL be stored in their own tables, one row per credential with its parameters, headers and principals.

- **Kinds.** A `NamedCredential` SHALL be `SecuredEndpoint` or `Legacy`. An `ExternalCredential` SHALL use `NoAuthentication`, `Basic`, `Custom` or `Oauth`. A legacy credential SHALL use principal type `Anonymous` or `NamedUser` and protocol `NoAuthentication` or `Password`.
- **Refusals.** Any other type, protocol or parameter type, a per-user principal, a certificate, an `oauth*`, `jwt*` or `aws*` field, a `Url` with a query or more than one `Url`, an `Oauth` credential without a protocol variant or token URL, an `AuthHeader` outside `Custom`, and a header formula the header evaluator refuses SHALL fail the component with text that names the element. A refused component SHALL write nothing.
- **Defaults.** `calloutStatus` SHALL default to `Enabled`, `generateAuthorizationHeader` to true, `allowMergeFieldsInHeader` and `allowMergeFieldsInBody` to false.
- **Order.** External Credentials SHALL be applied before Named Credentials, and both before permission sets and profiles.
- **Retrieve.** A retrieve and an export SHALL be generated from the tables merged with the stored remainder of unknown elements, so Setup edits show and no secret can.
- **Redeploy.** A deploy without `<password>` SHALL keep the stored secret. A principal that a redeploy drops SHALL lose its secrets and access rows. A change of `authenticationProtocol` SHALL clear the principals' secrets and the deploy result SHALL say so.
- **Delete.** Deleting an External Credential that a Named Credential names SHALL be refused. Deleting one SHALL delete its principals, their secrets and their access rows.
- **Remote Site Settings.** `RemoteSiteSetting` SHALL be deployed and retrieved as stored metadata and reported as stored but not enforced.
- **Dry run.** A refused part SHALL be reported as `credential-part-unsupported`; an accepted credential whose secrets must be entered in Setup as `credential-secrets-needed`.

#### Scenario: retrieve after deploy

- **WHEN** an admin deploys a legacy Named Credential with `<password>` and then retrieves it
- **THEN** the retrieved file holds every other deployed field and no `password` element.

#### Scenario: refused protocol

- **WHEN** a bundle holds an External Credential with `authenticationProtocol` `AwsSv4`
- **THEN** that component fails with a problem naming the protocol, and no credential row is written.

### Requirement: Keep secrets sealed

A legacy credential's password and a principal's authentication parameters SHALL be secrets.

- **Storage.** Secrets SHALL be stored only in `sc_setup.credential_secrets`, sealed with AES-256-GCM under the first operator key, with a fresh nonce and the key id. The additional data SHALL bind the tenant, the owner kind and row id, and the lower-cased parameter name.
- **Keys.** `SALESCOMPEL_CREDENTIAL_KEYS` or `SALESCOMPEL_CREDENTIAL_KEYS_FILE` SHALL list the keys. Both set, or a malformed list, SHALL stop the command with a message that names the variable and never the value. Without a key, saving or deploying a secret SHALL be refused with a message that names the variable.
- **Never shown.** No component, remainder, digest, job result or message, retrieve or export zip, API answer, describe, SOQL, history row, log line or error SHALL hold a secret. Setup SHALL show only whether a secret is set.
- **Roles.** The records login SHALL have no grant on `credential_secrets`. The identity login SHALL reach it only through a tenant-scoped transaction, with row-level security forced.
- **Rotation.** `salescompel admin rotate-credential-keys` SHALL re-seal every secret with the first key and SHALL NOT overwrite a secret changed since it was read.
- **Conversion.** Credentials stored before this change SHALL be moved into the tables once per tenant, and a stored legacy password SHALL be sealed and removed from the stored bytes.

#### Scenario: a moved ciphertext

- **WHEN** a sealed row is copied to another credential, another tenant, or a credential created later under the same name
- **THEN** it fails to open.

#### Scenario: a database copy

- **WHEN** someone reads `credential_secrets` without the operator key
- **THEN** no secret's plaintext is in it.

### Requirement: Grant principals

A user SHALL be able to use a named principal only when its `principal` permission set is assigned to the user, or when one of the user's permission sets or the profile has an enabled `externalCredentialPrincipalAccesses` entry for it.

- **Entries.** An entry SHALL name `<ExternalCredential>-<Principal>`. `enabled` false SHALL remove the grant. An entry for a principal that doesn't exist on an existing External Credential SHALL fail its component; one for an absent External Credential SHALL be dropped with a warning.
- **Names.** A `principal` naming no permission set SHALL grant nothing.
- **Order.** Of the principals a user may use, the lowest `sequenceNumber` SHALL be chosen.

#### Scenario: revoked access

- **WHEN** a permission set's entry for a principal is redeployed with `enabled` false
- **THEN** a user who had access only through it can no longer call out with that principal, and a retrieve shows no enabled entry.

### Requirement: Manage credentials in Setup

Setup SHALL list, show, create, edit and delete Named and External Credentials, and SHALL let an admin set, replace or clear a secret without seeing it. Each of these SHALL need Modify All Data.

#### Scenario: secret write fails

- **WHEN** the credential is saved and the following secret write fails
- **THEN** the credential stays with that secret not set and Setup reports the error.

# Plan 124 — Sign in with an OpenID Connect provider: design

Status: approved by the maintainer, 2026-12-23. Closes gap
[G36-14](../../compat/plan-36-application-shell.md). The number 124 is the
next free one.

## Why

People who already sign in through a company provider shouldn't need another
password for SalesCompel. The first use is zeroauthy, for
`sales.authrizer.com`, before `0.1.0`. Any provider that follows the standard
should work the same way.

## Goals

- An operator links one organization to a provider with one command.
- The sign-in page offers it as a button, next to the password form.
- A person gets in only as a user who already exists in that organization.
- A provider that is down or set up wrongly never stops password sign-in.

## Not in this plan

SAML, creating users on first sign-in, turning passwords off, sign-in started
from the provider's side, signing out of the provider, a Setup page for
providers, SCIM, and any MFA, password reset or social sign-in of our own (the
provider does those).

## Approaches

| | Trade-off |
| --- | --- |
| **A. Per organization, by the server operator** (chosen by the maintainer, 2026-12-23) | Secrets stay in the server's environment. Organization admins can't change it themselves. |
| B. One provider for the whole server | Least work, but serves one organization and would be replaced later. |
| C. Admins do it on a Setup page | Needs encrypted secrets, and protection against pointing the server at internal addresses. It can be added on top of A. |

Also decided by the maintainer: for zeroauthy, people are matched by verified
email address.

## Setting it up

```sh
salescompel auth-provider set --tenant acme --name authrizer \
  --label Authrizer --issuer https://sales-auth.authrizer.com/ \
  --client-id salescompel --match email
salescompel auth-provider check --tenant acme --name authrizer
salescompel auth-provider list|disable|enable|remove
```

- The command uses the operator URL, like `oauth-app`. It prints the callback
  URL to register at the provider and the name of the secret's variable.
- **The secret** is read by `serve` from `SALESCOMPEL_AUTH_SECRET_<NAME>`
  (name in capitals, `-` as `_`). It is never stored, printed or logged.
  Names are therefore unique on the server.
- **`--match`** is `sub` (default) or `email`.
- `check` reads the provider's discovery document and keys, and says what is
  wrong. It can't test the secret.
- If the variable is missing, `serve` logs it and leaves the button out. It
  still starts: one organization's mistake must not stop the others.

## Federation ID

The User object gets Salesforce's standard `FederationIdentifier` field: text,
up to 512 characters, optional, unique within the organization. Someone who
may manage users can edit it in the app and over the API. `import load` keeps
it for the users it creates. `salescompel user set-federation-id` sets it for
the first administrator.

Uniqueness ignores case, so an email address can't belong to two users. How
Salesforce treats case is to be observed on the trial org first; a difference
is recorded as a gap.

## Signing in

1. The page shows a button for each active provider. An OAuth app that belongs
   to one organization shows only that organization's. The page already lists
   what the app may do, so the button also gives consent.
2. The button posts the pending request. The server stores a state, a nonce
   and a PKCE verifier with it, and sends the browser to the provider. A
   second cookie ties the answer to this browser. It is `Lax`, because the
   existing `Strict` one isn't sent when the provider sends the browser back.
3. The provider returns to `/services/authcallback/<name>`. The server claims
   the pending request once, swaps the code for an ID token, and checks it.
4. It finds the user and issues SalesCompel's own one-time code, as after a
   password. Everything after that is unchanged: tokens, sessions, expiry.

**What is checked.** Signature by a key from the provider, with RS256, PS256
or ES256 only (never `none` or HS256); issuer, audience and authorized party;
expiry; the nonce. For `--match email`, `email_verified` must be `true`.
Emails are compared without case, `sub` exactly.

**Who gets in.** The user must be in the provider's organization, have that
Federation ID and be active. A provider can never sign anyone in to another
organization. A password lockout doesn't block this way in, and signing in
this way doesn't clear one.

**When it fails.** The page says that the sign-in didn't work and to ask an
administrator. It doesn't say whether the user exists. The log gives the
reason and the provider's name, never the address, token or code.

## Calls to the provider

HTTPS only (plain HTTP on loopback, for tests), no redirects, a time limit and
a size limit. Discovery and keys are cached, and keys are fetched again when a
token names an unknown one. They are first read when somebody needs them, so
`serve` starts while the provider is down.

Token checks use `github.com/coreos/go-oidc` with `golang.org/x/oauth2`, not
our own code: mistakes here let people in. These are the first dependencies
beyond PostgreSQL and `golang.org/x`, so their licences and their own
dependencies are checked before they are added.

## Data

One migration (number at merge time):

- `public.auth_providers`: name, tenant, label, issuer, client ID, match rule,
  active. `salescompel_identity` may read it and nothing else may.
- `sc_setup.users.federation_identifier`, with its unique index. The identity
  login may read what it needs to find a user.
- `public.oauth_requests` gets the provider, state, nonce and verifier. Rows
  still end after ten minutes.

A rehearsal tenant's cleanup covers the new table through its key to
`tenants`.

## zeroauthy

A pull request in `authrizer-website`, merged by Claude as agreed:

- `seed.template.yaml`: a tenant `salescompel` on `sales-auth.${SITE_DOMAIN}`
  with email codes, and a client `salescompel` whose only callback is
  `https://sales.${SITE_DOMAIN}/services/authcallback/authrizer`.
- `.do/auth.yaml`: that domain, and the secret `SALESCOMPEL_CLIENT_SECRET`.

Anyone can get an account in that tenant by proving an email address. That is
harmless: without a matching user they can't enter SalesCompel.

**From the maintainer, before the merge:** the secret in the repository's
settings, because the sign-in server doesn't start without it, and a DNS record
for `sales-auth`.

## Tests

- **Token checks and matching**, against a made-up provider in the test
  process: each check above has a case that fails only because of it. Also a
  replayed answer, another browser's cookie, a provider error, a changed key,
  a provider that is down, and a user of another organization.
- **Password sign-in** still works while the provider is down or unset.
- **End to end in CI:** the browser signs in through a seeded zeroauthy
  container, pinned by digest.
- **On the live server:** once with a Mailinator address and made-up data.

No test checks elapsed time.

## Risks

- **A wrong match lets in the wrong person.** So the match is exact, inside
  one organization, and against a verified claim.
- **Email addresses get reused.** Someone who receives a former colleague's
  address could sign in as them. The guide says to deactivate users who leave,
  and recommends `sub` where it is known in advance.
- **Signing out** ends only the SalesCompel session. On a shared computer the
  provider may sign the last person in again. Recorded as a gap.

## Left to the builder

Package layout, exact wording, the order of buttons, cache times, and how the
CI job starts zeroauthy.
